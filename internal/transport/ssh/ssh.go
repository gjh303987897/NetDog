package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"netdog/internal/domain"
)

const connectTimeout = 15 * time.Second

// HostKeyChallenge identifies the unknown key presented by one SSH hop.
type HostKeyChallenge struct {
	Address, KeyType, Fingerprint string
}

var ErrHostKeyRejected = errors.New("SSH host key verification canceled.")

// HostKeyApprover returns nil only when the user explicitly trusts the key.
type HostKeyApprover func(context.Context, HostKeyChallenge) error

// Conn is an SSH PTY session used by plugins/terminal.
type Conn struct {
	client          *ssh.Client
	hops            []*ssh.Client
	session         *ssh.Session
	stdin           io.WriteCloser
	stdout          io.Reader
	once            sync.Once
	route           []domain.Host
	done            chan struct{}
	exit            chan error
	tmuxUnavailable bool
}

// Dial opens an SSH connection and requests a PTY shell.
func Dial(ctx context.Context, host domain.Host, knownHostsPath string, verify bool) (*Conn, error) {
	return DialWithApproval(ctx, host, knownHostsPath, verify, nil)
}

// DialWithApproval opens a PTY shell and asks approve about unknown host keys.
func DialWithApproval(ctx context.Context, host domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover) (*Conn, error) {
	return DialRouteWithApproval(ctx, []domain.Host{host}, knownHostsPath, verify, approve)
}

// DialRouteWithApproval opens a terminal through a resolved SSH route.
func DialRouteWithApproval(ctx context.Context, route []domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover) (*Conn, error) {
	return DialTerminal(ctx, route, knownHostsPath, verify, approve, TerminalOptions{})
}

type TerminalOptions struct {
	TmuxName       string
	TmuxAttachOnly bool
	Cols, Rows     int
	// OnProgress reports connection stages synchronously in dial order.
	OnProgress func(TerminalProgress)
}

type TerminalStage uint8

const (
	TerminalConnecting TerminalStage = iota
	TerminalHandshaking
	TerminalAuthenticated
	TerminalOpeningShell
)

// TerminalProgress describes the current hop (counting from one) and the
// deadline governing its current operation. It contains no credentials.
type TerminalProgress struct {
	Stage    TerminalStage
	Hop      int
	Deadline time.Time
}

func reportTerminalProgress(ctx context.Context, report func(TerminalProgress), hop int, stage TerminalStage) {
	if report != nil {
		deadline, _ := ctx.Deadline()
		report(TerminalProgress{Stage: stage, Hop: hop, Deadline: deadline})
	}
}

// DialTerminal opens a PTY shell or starts a named tmux session on the final
// SSH target. The context bounds the handshake and every PTY setup request.
func DialTerminal(ctx context.Context, route []domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover, options TerminalOptions) (*Conn, error) {
	if options.TmuxName != "" && !ValidTmuxSessionName(options.TmuxName) {
		return nil, errors.New("invalid tmux session name")
	}
	hops, err := dialClientRoute(ctx, route, knownHostsPath, verify, approve, approve != nil, options.OnProgress)
	if err != nil {
		return nil, err
	}
	client := hops[len(hops)-1]
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = client.Close()
		close(stopped)
	})
	reportTerminalProgress(ctx, options.OnProgress, len(route), TerminalOpeningShell)
	var conn *Conn
	tmuxUnavailable := false
	if options.TmuxName != "" {
		tmuxUnavailable, err = probeTmux(client)
		if tmuxUnavailable {
			options.TmuxName = ""
			if options.TmuxAttachOnly {
				err = errors.New("tmux is unavailable on the remote host")
			}
		}
	}
	if err == nil {
		conn, err = openTerminal(client, route, options)
	}
	if !stop() {
		<-stopped
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	conn.tmuxUnavailable = tmuxUnavailable
	conn.hops = hops
	return conn, nil
}

// TmuxUnavailable reports a successful fallback to a regular PTY shell.
func (c *Conn) TmuxUnavailable() bool { return c.tmuxUnavailable }

func openTerminal(client *ssh.Client, route []domain.Host, options TerminalOptions) (*Conn, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("open session: %w", err)
	}
	cols, rows := options.Cols, options.Rows
	if cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	if err := session.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		return nil, fmt.Errorf("request pty: %w", err)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if options.TmuxName != "" {
		// The validated, app-generated name is a single literal shell token.
		// Point shell errors at the PTY, including a missing tmux executable.
		command := "exec tmux new-session -A -s " + options.TmuxName
		if options.TmuxAttachOnly {
			command = "exec tmux attach-session -t =" + options.TmuxName
		}
		err = session.Start(command + " 2>&1")
	} else {
		err = session.Shell()
	}
	if err != nil {
		return nil, fmt.Errorf("start terminal: %w", err)
	}
	conn := &Conn{client: client, session: session, stdin: stdin, stdout: stdout,
		route: append([]domain.Host(nil), route...), done: make(chan struct{}), exit: make(chan error, 1)}
	go func() { conn.exit <- session.Wait() }()
	return conn, nil
}

// Route is the route actually used by this session. Auxiliary file connections
// must not silently retarget when the saved host is edited after connecting.
func (c *Conn) Route() []domain.Host { return append([]domain.Host(nil), c.route...) }

// DialClient opens an authenticated SSH client without a PTY.
func DialClient(ctx context.Context, host domain.Host, knownHostsPath string, verify bool) (*ssh.Client, error) {
	return DialClientWithApproval(ctx, host, knownHostsPath, verify, nil)
}

// DialClientWithApproval opens an authenticated client and asks approve
// about unknown host keys.
func DialClientWithApproval(ctx context.Context, host domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover) (*ssh.Client, error) {
	return DialClientRouteWithApproval(ctx, []domain.Host{host}, knownHostsPath, verify, approve)
}

// Read reads remote terminal output.
func (c *Conn) Read(p []byte) (int, error) {
	return c.stdout.Read(p)
}

// Write sends terminal input to the remote shell.
func (c *Conn) Write(p []byte) (int, error) {
	return c.stdin.Write(p)
}

// Resize changes the remote PTY size.
func (c *Conn) Resize(cols, rows int) error {
	return c.session.WindowChange(rows, cols)
}

// Exec runs a command over the same SSH transport.
func (c *Conn) Exec(ctx context.Context, command string) ([]byte, error) {
	session, err := c.client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = session.Signal(ssh.SIGKILL)
			_ = session.Close()
		case <-done:
		}
	}()
	output, err := session.Output(command)
	close(done)
	if ctx.Err() != nil {
		return output, ctx.Err()
	}
	return output, err
}

// Close ends the shell and transport once.
func (c *Conn) Close() error {
	var err error
	c.once.Do(func() {
		close(c.done)
		err = c.client.Close()
	})
	return err
}

func authMethods(ctx context.Context, host domain.Host, interactive bool) ([]ssh.AuthMethod, func(), error) {
	var methods []ssh.AuthMethod
	release := func() {}
	if host.Password != "" {
		methods = append(methods, ssh.Password(host.Password))
	}
	if host.SSHSigner != nil || host.PrivateKey != "" {
		var signer ssh.Signer
		var err error
		if host.SSHSigner != nil {
			signer, err = host.SSHSigner(ctx, interactive)
		} else {
			signer, _, err = domain.ParseSSHPrivateKey(host.PrivateKey, host.Passphrase)
		}
		if err != nil {
			return nil, release, fmt.Errorf("private key: %w", err)
		}
		if signer != nil {
			methods = append(methods, ssh.PublicKeys(signer))
		}
	}
	if socket := os.Getenv("SSH_AUTH_SOCK"); socket != "" {
		if conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket); err == nil {
			client := agent.NewClient(conn)
			methods = append(methods, ssh.PublicKeysCallback(client.Signers))
			stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
			release = func() {
				stop()
				_ = conn.Close()
			}
		}
	}
	if len(methods) == 0 {
		return nil, release, errors.New("host has no password, private key or SSH agent")
	}
	return methods, release, nil
}

var knownHostsWriteMu sync.Mutex

func hostKeyCallback(ctx context.Context, path string, verify bool, approve HostKeyApprover) (ssh.HostKeyCallback, error) {
	if !verify {
		return ssh.InsecureIgnoreHostKey(), nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("known hosts: %w", err)
	}
	_ = file.Close()
	verifyFile := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		callback, err := knownhosts.New(path)
		if err != nil {
			return fmt.Errorf("known hosts: %w", err)
		}
		return callback(hostname, remote, key)
	}
	if _, err := knownhosts.New(path); err != nil {
		return nil, fmt.Errorf("known hosts: %w", err)
	}
	if approve == nil {
		return verifyFile, nil
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := verifyFile(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) || len(keyErr.Want) > 0 {
			return err
		}
		if err := approve(ctx, HostKeyChallenge{Address: hostname, KeyType: key.Type(), Fingerprint: ssh.FingerprintSHA256(key)}); err != nil {
			return err
		}
		knownHostsWriteMu.Lock()
		defer knownHostsWriteMu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		// Another connection may have recorded a key while this one was waiting.
		err = verifyFile(hostname, remote, key)
		if err == nil || !errors.As(err, &keyErr) || len(keyErr.Want) > 0 {
			return err
		}
		line := hostname + " " + string(ssh.MarshalAuthorizedKey(key))
		file, openErr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if openErr != nil {
			return err
		}
		if _, writeErr := file.WriteString(line); writeErr != nil {
			_ = file.Close()
			return err
		}
		if closeErr := file.Close(); closeErr != nil {
			return err
		}
		return verifyFile(hostname, remote, key)
	}, nil
}
