package ssh

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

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
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	hostKey, err := hostKeyCallback(knownHostsPath, verify, approve)
	if err != nil {
		return nil, err
	}
	config := &ssh.ClientConfig{
		User: host.Username, Auth: auth, HostKeyCallback: hostKey,
		Timeout: connectTimeout,
	}
	address := net.JoinHostPort(host.Hostname, fmt.Sprint(host.Port))
	var raw net.Conn
	if parent == nil {
		raw, err = (&net.Dialer{Timeout: connectTimeout}).DialContext(ctx, "tcp", address)
	} else {
		raw, err = parent.DialContext(ctx, "tcp", address)
		if err == nil {
			raw = &jumpConn{Conn: raw, parent: parent}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", address, err)
	}
	// SSH channels do not implement deadlines. Closing the transport on context
	// cancellation also bounds handshakes through a stalled jump connection.
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = raw.Close()
		close(stopped)
	})
	reportTerminalProgress(ctx, report, hop, TerminalHandshaking)
	conn, channels, requests, err := ssh.NewClientConn(raw, address, config)
	if !stop() {
		<-stopped
	}
	if ctx.Err() != nil {
		_ = raw.Close()
		return nil, ctx.Err()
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
