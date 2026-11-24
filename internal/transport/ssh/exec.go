package ssh

import (
	"context"
	"fmt"
	"sync"

	"golang.org/x/crypto/ssh"
)

type commandOutput struct {
	mu       sync.Mutex
	data     []byte
	limit    int
	exceeded bool
}

func (b *commandOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := min(len(p), b.limit-len(b.data))
	b.data = append(b.data, p[:n]...)
	b.exceeded = b.exceeded || n < len(p)
	return len(p), nil
}

// ExecLimited opens an independent exec channel on the final target's existing
// transport, including its jump route. It returns stdout on success and
// prefers stderr on command failure. Canceling never closes the PTY/client.
func (c *Conn) ExecLimited(ctx context.Context, command string, limit int) ([]byte, error) {
	return ExecClientLimited(ctx, c.client, command, limit)
}

// ExecClientLimited also supports authenticated SSH connections without a PTY.
func ExecClientLimited(ctx context.Context, client *ssh.Client, command string, limit int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 4<<20 {
		return nil, fmt.Errorf("invalid command output limit")
	}
	type opened struct {
		session *ssh.Session
		err     error
	}
	ready := make(chan opened)
	go func() {
		s, err := client.NewSession()
		select {
		case ready <- opened{s, err}:
		case <-ctx.Done():
			if s != nil {
				_ = s.Close()
			}
		}
	}()
	var session *ssh.Session
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-ready:
		if result.err != nil {
			return nil, result.err
		}
		session = result.session
	}
	defer session.Close()
	output := &commandOutput{limit: limit}
	diagnostic := &commandOutput{limit: min(limit, 4<<10)}
	session.Stdout, session.Stderr = output, diagnostic
	done := make(chan error, 1)
	go func() { done <- session.Run(command) }()
	select {
	case <-ctx.Done():
		_ = session.Close()
		// Run may still be leaving its I/O copy; don't inspect its buffer.
		return nil, ctx.Err()
	case err := <-done:
		output.mu.Lock()
		defer output.mu.Unlock()
		if output.exceeded {
			return output.data, fmt.Errorf("command output exceeded %d bytes", limit)
		}
		if err != nil {
			diagnostic.mu.Lock()
			defer diagnostic.mu.Unlock()
			if len(diagnostic.data) != 0 {
				return diagnostic.data, err
			}
		}
		return output.data, err
	}
}
