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

	"netcatty/internal/domain"
)

const connectTimeout = 15 * time.Second

// HostKeyApprover asks whether an unknown host key is trusted.
type HostKeyApprover func(hostname, keyType, fingerprint string) bool

// Conn is an SSH PTY session used by plugins/terminal.
type Conn struct {
	client  *ssh.Client
	session *ssh.Session
	stdin   io.WriteCloser
	stdout  io.Reader
	once    sync.Once
}

// Dial opens an SSH connection and requests a PTY shell.
func Dial(ctx context.Context, host domain.Host, knownHostsPath string, verify bool) (*Conn, error) {
	return DialWithApproval(ctx, host, knownHostsPath, verify, nil)
}

// DialWithApproval opens a PTY shell and asks approve about unknown host keys.
func DialWithApproval(ctx context.Context, host domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover) (*Conn, error) {
	client, err := DialClientWithApproval(ctx, host, knownHostsPath, verify, approve)
	if err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("open session: %w", err)
	}
	if err := session.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		session.Close()
		client.Close()
		return nil, fmt.Errorf("request pty: %w", err)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, err
	}
	if err := session.Shell(); err != nil {
		session.Close()
		client.Close()
		return nil, fmt.Errorf("start shell: %w", err)
	}
	return &Conn{client: client, session: session, stdin: stdin, stdout: stdout}, nil
}

// DialClient opens an authenticated SSH client without a PTY.
func DialClient(ctx context.Context, host domain.Host, knownHostsPath string, verify bool) (*ssh.Client, error) {
	return DialClientWithApproval(ctx, host, knownHostsPath, verify, nil)
}

// DialClientWithApproval opens an authenticated client and asks approve
// about unknown host keys.
func DialClientWithApproval(ctx context.Context, host domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover) (*ssh.Client, error) {
	if host.Hostname == "" {
		return nil, errors.New("hostname is required")
	}
	auth, err := authMethods(host)
	if err != nil {
		return nil, err
	}
	hostKey, err := hostKeyCallback(knownHostsPath, verify, approve)
	if err != nil {
		return nil, err
	}
	config := &ssh.ClientConfig{
		User:            host.Username,
		Auth:            auth,
		HostKeyCallback: hostKey,
		Timeout:         connectTimeout,
	}
	address := net.JoinHostPort(host.Hostname, fmt.Sprint(host.Port))
	dialer := net.Dialer{Timeout: connectTimeout}
	raw, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", address, err)
	}
	clientConn, channels, requests, err := ssh.NewClientConn(raw, address, config)
	if err != nil {
		raw.Close()
		return nil, fmt.Errorf("ssh handshake: %w", err)
	}
	client := ssh.NewClient(clientConn, channels, requests)
	return client, nil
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
		_ = c.stdin.Close()
		_ = c.session.Close()
		err = c.client.Close()
	})
	return err
}

func authMethods(host domain.Host) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if host.Password != "" {
		methods = append(methods, ssh.Password(host.Password))
	}
	if host.PrivateKey != "" {
		var signer ssh.Signer
		var err error
		if host.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(host.PrivateKey), []byte(host.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(host.PrivateKey))
		}
		if err != nil {
			return nil, fmt.Errorf("private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if socket := os.Getenv("SSH_AUTH_SOCK"); socket != "" {
		if conn, err := net.Dial("unix", socket); err == nil {
			client := agent.NewClient(conn)
			methods = append(methods, ssh.PublicKeysCallback(client.Signers))
		}
	}
	if len(methods) == 0 {
		return nil, errors.New("host has no password, private key or SSH agent")
	}
	return methods, nil
}

func hostKeyCallback(path string, verify bool, approve HostKeyApprover) (ssh.HostKeyCallback, error) {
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
		if !approve(hostname, key.Type(), ssh.FingerprintSHA256(key)) {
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
