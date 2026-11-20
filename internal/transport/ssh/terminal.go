package ssh

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"netcatty/internal/domain"
)

const tmuxProbeCommand = "tmux -V"

// ValidTmuxSessionName accepts current names and old names saved by Netcatty.
func ValidTmuxSessionName(name string) bool {
	if token, ok := strings.CutPrefix(name, "netdog-"); ok {
		if len(token) != 8 {
			return false
		}
		for _, c := range token {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
		return true
	}
	token, ok := strings.CutPrefix(name, "netcatty-")
	if !ok || len(token) != 26 {
		return false
	}
	for _, c := range token {
		if !(c >= 'A' && c <= 'Z' || c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}

// probeTmux runs on the authenticated target without consuming its PTY.
// The dial's context also bounds this request and closes a stalled connection.
func probeTmux(client *ssh.Client) (missing bool, err error) {
	session, err := client.NewSession()
	if err != nil {
		return false, err
	}
	defer session.Close()
	// Run a version check so the probe does not depend on POSIX shell builtins.
	err = session.Run(tmuxProbeCommand)
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitStatus() {
		case 1, 127, 9009: // Command unavailable in PowerShell, POSIX shells or cmd.exe.
			return true, nil
		}
	}
	return false, err
}

// KillTmuxSession uses the original SSH route. A separate connection lets the
// cleanup stop on a timeout without closing an otherwise usable terminal.
func KillTmuxSession(ctx context.Context, route []domain.Host, knownHosts string, verify bool, name string) error {
	if !ValidTmuxSessionName(name) {
		return errors.New("invalid tmux session name")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := DialClientRouteWithApproval(ctx, route, knownHosts, verify, nil)
	if err != nil {
		return err
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stop()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	var stderr tmuxDiagnostic
	session.Stderr = &stderr
	err = session.Run("tmux kill-session -t =" + name)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if tmuxSessionMissing(err, string(stderr), name) {
		return nil
	}
	return err
}

func tmuxSessionMissing(err error, stderr, name string) bool {
	var exit *ssh.ExitError
	if !errors.As(err, &exit) || exit.ExitStatus() != 1 {
		return false
	}
	detail := strings.TrimSpace(stderr)
	return detail == "can't find session: "+name || detail == "can't find session: ="+name ||
		strings.HasPrefix(detail, "no server running on ") ||
		(strings.HasPrefix(detail, "error connecting to ") && strings.HasSuffix(detail, " (No such file or directory)"))
}

type tmuxDiagnostic []byte

func (d *tmuxDiagnostic) Write(p []byte) (int, error) {
	*d = append(*d, p[:min(len(p), 32*1024-len(*d))]...)
	return len(p), nil
}

// RetryableTerminalDialError distinguishes temporary transport errors from
// rejected credentials, host keys and channel requests.
func RetryableTerminalDialError(err error) bool {
	var network *net.OpError
	var channel *ssh.OpenChannelError
	return errors.As(err, &network) || errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &channel) && channel.Reason == ssh.ConnectionFailed)
}

// KeepAlive detects connections that silently stop delivering packets. A
// negative reply still proves the server received and answered the request.
func (c *Conn) KeepAlive(interval, timeout time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if err := c.probe(timeout); err != nil {
				_ = c.Close()
				return
			}
		}
	}
}

func (c *Conn) probe(timeout time.Duration) error {
	timer := time.AfterFunc(timeout, func() { _ = c.Close() })
	_, _, err := c.client.SendRequest("keepalive@openssh.com", true, nil)
	if !timer.Stop() && err == nil {
		return context.DeadlineExceeded
	}
	return err
}

// TerminalEnd is called after the PTY's output has been drained. An explicit
// exit status always wins, even if the server closes the TCP connection too.
func (c *Conn) TerminalEnd() (code int, hasCode, lost bool) {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case err := <-c.exit:
		if err == nil {
			return 0, true, false
		}
		var exit *ssh.ExitError
		if errors.As(err, &exit) {
			return exit.ExitStatus(), true, false
		}
	case <-timer.C:
	case <-c.done:
	}
	return 0, false, c.probe(5*time.Second) != nil
}
