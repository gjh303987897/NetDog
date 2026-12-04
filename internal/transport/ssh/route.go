package ssh

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
)

// DialClientRouteWithApproval opens an SSH route from outermost jump to target.
// Each hop authenticates and verifies its own host key. Closing the returned
// client (or losing its transport) releases all jump connections.
func DialClientRouteWithApproval(ctx context.Context, route []domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover) (*ssh.Client, error) {
	clients, err := dialClientRoute(ctx, route, knownHostsPath, verify, approve, approve != nil, nil)
	if err != nil {
		return nil, err
	}
	return clients[len(clients)-1], nil
}

func dialClientRoute(ctx context.Context, route []domain.Host, knownHostsPath string, verify bool, approve HostKeyApprover, interactive bool, report func(TerminalProgress)) ([]*ssh.Client, error) {
	if len(route) == 0 {
		return nil, errors.New("SSH route is empty")
	}
	resolved, err := domain.SSHRoute(route[len(route)-1], route)
	if err != nil {
		return nil, err
	}
	if len(resolved) != len(route) {
		return nil, errors.New("invalid SSH route")
	}
	for i := range route {
		if resolved[i].ID != route[i].ID {
			return nil, errors.New("invalid SSH route order")
		}
	}

	var client *ssh.Client
	clients := make([]*ssh.Client, 0, len(resolved))
	for i, host := range resolved {
		next, err := dialHop(ctx, host, client, knownHostsPath, verify, approve, interactive, i+1, report)
		if err != nil {
			if client != nil {
				_ = client.Close()
			}
			return nil, fmt.Errorf("SSH %s: %w", host.Address(), err)
		}
		client = next
		clients = append(clients, client)
	}
	return clients, nil
}

func dialHop(ctx context.Context, host domain.Host, parent *ssh.Client, knownHostsPath string, verify bool, approve HostKeyApprover, interactive bool, hop int, report func(TerminalProgress)) (*ssh.Client, error) {
	if host.Hostname == "" {
		return nil, errors.New("hostname is required")
	}
	if host.Port < 1 || host.Port > 65535 {
		return nil, errors.New("SSH port must be between 1 and 65535")
	}
	reportTerminalProgress(ctx, report, hop, TerminalConnecting)
	auth, releaseAuth, err := authMethods(ctx, host, interactive)
	if err != nil {
		return nil, err
	}
	defer releaseAuth()
	dialCtx, finishDial := context.WithTimeout(ctx, connectTimeout)
	address := net.JoinHostPort(host.Hostname, fmt.Sprint(host.Port))
	var raw net.Conn
	if parent == nil {
		raw, err = (&net.Dialer{}).DialContext(dialCtx, "tcp", address)
	} else {
		raw, err = parent.DialContext(dialCtx, "tcp", address)
		if err == nil {
			raw = &jumpConn{Conn: raw, parent: parent}
		}
	}
	finishDial()
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", address, err)
	}
	// Closing the transport bounds handshakes even through a jump channel,
	// which does not support deadlines. The outer context still bounds trust.
	handshake, cancelHandshake := context.WithCancelCause(ctx)
	defer cancelHandshake(nil)
	watchdog := time.AfterFunc(connectTimeout, func() { cancelHandshake(context.DeadlineExceeded) })
	defer watchdog.Stop()
	networkProgress := func() {
		if report != nil {
			deadline := time.Now().Add(connectTimeout)
			if overall, ok := ctx.Deadline(); ok && overall.Before(deadline) {
				deadline = overall
			}
			report(TerminalProgress{Stage: TerminalHandshaking, Hop: hop, Deadline: deadline})
		}
	}
	if approve != nil {
		requestApproval := approve
		approve = func(wait context.Context, key HostKeyChallenge) error {
			if !watchdog.Stop() {
				return context.DeadlineExceeded
			}
			if err := requestApproval(wait, key); err != nil {
				return err
			}
			watchdog.Reset(connectTimeout)
			networkProgress()
			return nil
		}
	}
	hostKey, err := hostKeyCallback(handshake, knownHostsPath, verify, approve)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	config := &ssh.ClientConfig{User: host.Username, Auth: auth, HostKeyCallback: hostKey}
	stopped := make(chan struct{})
	stop := context.AfterFunc(handshake, func() {
		_ = raw.Close()
		close(stopped)
	})
	networkProgress()
	conn, channels, requests, err := ssh.NewClientConn(raw, address, config)
	watchdog.Stop()
	if !stop() {
		<-stopped
	}
	if cause := context.Cause(handshake); cause != nil {
		_ = raw.Close()
		return nil, cause
	}
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("ssh handshake: %w", err)
	}
	client := ssh.NewClient(conn, channels, requests)
	if parent != nil {
		go func() {
			_ = client.Wait()
			_ = parent.Close()
		}()
	}
	reportTerminalProgress(ctx, report, hop, TerminalAuthenticated)
	return client, nil
}

// jumpConn transfers ownership of the parent transport to its child. Separate
// target connections own separate routes and can be closed independently.
type jumpConn struct {
	net.Conn
	parent *ssh.Client
	once   sync.Once
	err    error
}

func (c *jumpConn) Close() error {
	c.once.Do(func() {
		_ = c.parent.Close()
		c.err = c.Conn.Close()
	})
	return c.err
}
