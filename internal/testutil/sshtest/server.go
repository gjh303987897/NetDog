// Package sshtest provides real loopback SSH servers for integration tests.
// Forwarding is restricted to an explicit map; no external commands are run.
package sshtest

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
)

type Server struct {
	Host           domain.Host
	Forwarded      chan string
	Active         atomic.Int32
	Accepted       atomic.Int32
	RejectNew      atomic.Bool
	StallPTY       atomic.Bool
	KeepAlives     atomic.Int32
	KeepAliveDelay atomic.Int64
	Key            ssh.PublicKey
	Disconnect     func()
	files          sftp.Handlers
	exec           func(context.Context, string) (string, uint32)
	terminal       func(command string, channel ssh.Channel) uint32
}

// Start accepts a distinct username/password and only the given forwarding
// destinations. Unknown destinations are rejected, including public addresses.
func Start(t testing.TB, id string, routes map[string]string) *Server {
	return StartWithExec(t, id, routes, nil)
}

// StartWithExec supplies deterministic command replies without launching any
// external command. The handler is installed before the server starts.
func StartWithExec(t testing.TB, id string, routes map[string]string, execute func(context.Context, string) (string, uint32)) *Server {
	return start(t, id, routes, execute, nil, sftp.InMemHandler())
}

// StartWithTerminal supplies separate handlers for command probes and interactive PTYs.
func StartWithTerminal(t testing.TB, id string, execute func(context.Context, string) (string, uint32), terminal func(string, ssh.Channel) uint32) *Server {
	return start(t, id, nil, execute, terminal, sftp.InMemHandler())
}

// StartWithSFTP runs a loopback server with custom SFTP handlers.
func StartWithSFTP(t testing.TB, id string, files sftp.Handlers) *Server {
	return start(t, id, nil, nil, nil, files)
}

func start(t testing.TB, id string, routes map[string]string, execute func(context.Context, string) (string, uint32), terminal func(string, ssh.Channel) uint32, files sftp.Handlers) *Server {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Host: domain.NormalizeHost(domain.Host{
			ID: id, Label: id, Hostname: "127.0.0.1",
			Port:     listener.Addr().(*net.TCPAddr).Port,
			Username: id + "-user", Password: id + "-password",
		}),
		Forwarded: make(chan string, 32), Key: signer.PublicKey(), files: files,
		exec: execute, terminal: terminal,
	}
	config := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		if c.User() != id+"-user" || string(password) != id+"-password" {
			return nil, fmt.Errorf("authentication failed")
		}
		return nil, nil
	}}
	config.AddHostKey(signer)
	ctx, cancel := context.WithCancel(context.Background())
	var connections sync.Map
	s.Disconnect = func() {
		connections.Range(func(key, _ any) bool {
			_ = key.(net.Conn).Close()
			return true
		})
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			raw, err := listener.Accept()
			if err != nil {
				return
			}
			s.Accepted.Add(1)
			if s.RejectNew.Load() {
				_ = raw.Close()
				continue
			}
			connections.Store(raw, true)
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer raw.Close()
				defer connections.Delete(raw)
				s.Active.Add(1)
				defer s.Active.Add(-1)
				stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
				defer stop()
				conn, channels, requests, err := ssh.NewServerConn(raw, config)
				if err != nil {
					return
				}
				defer conn.Close()
				go s.serveRequests(ctx, requests)
				for ch := range channels {
					wg.Add(1)
					go func() {
						defer wg.Done()
						s.serveChannel(ctx, ch, routes)
					}()
				}
			}()
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = listener.Close()
		s.Disconnect()
		wg.Wait()
	})
	return s
}

func (s *Server) serveRequests(ctx context.Context, requests <-chan *ssh.Request) {
	for req := range requests {
		if req.Type == "keepalive@openssh.com" {
			s.KeepAlives.Add(1)
			if delay := time.Duration(s.KeepAliveDelay.Load()); delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}
		_ = req.Reply(false, nil)
	}
}

func (s *Server) serveChannel(ctx context.Context, ch ssh.NewChannel, routes map[string]string) {
	switch ch.ChannelType() {
	case "direct-tcpip":
		var request struct {
			Host       string
			Port       uint32
			Origin     string
			OriginPort uint32
		}
		if err := ssh.Unmarshal(ch.ExtraData(), &request); err != nil {
			_ = ch.Reject(ssh.ConnectionFailed, "bad payload")
			return
		}
		address := net.JoinHostPort(request.Host, fmt.Sprint(request.Port))
		destination, ok := routes[address]
		if !ok {
			_ = ch.Reject(ssh.Prohibited, "forwarding denied")
			return
		}
		remote, err := (&net.Dialer{}).DialContext(ctx, "tcp", destination)
		if err != nil {
			_ = ch.Reject(ssh.ConnectionFailed, "destination unavailable")
			return
		}
		defer remote.Close()
		channel, requests, err := ch.Accept()
		if err != nil {
			return
		}
		defer channel.Close()
		s.Forwarded <- address
		go ssh.DiscardRequests(requests)
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(remote, channel)
			_ = remote.Close()
			close(done)
		}()
		_, _ = io.Copy(channel, remote)
		_ = channel.Close()
		_ = remote.Close()
		<-done
	case "session":
		channel, requests, err := ch.Accept()
		if err != nil {
			return
		}
		defer channel.Close()
		interactive := false
		for req := range requests {
			switch req.Type {
			case "pty-req":
				interactive = true
				if s.StallPTY.Load() {
					for range requests {
					}
					return
				}
				_ = req.Reply(true, nil)
			case "window-change":
				_ = req.Reply(true, nil)
			case "shell":
				_ = req.Reply(true, nil)
				if s.terminal != nil {
					serveTerminal(channel, requests, s.terminal, "")
				} else {
					go ssh.DiscardRequests(requests)
					_, _ = io.Copy(channel, channel)
				}
				return
			case "exec":
				var payload struct{ Command string }
				if ssh.Unmarshal(req.Payload, &payload) != nil {
					_ = req.Reply(false, nil)
					continue
				}
				_ = req.Reply(true, nil)
				if interactive && s.terminal != nil {
					serveTerminal(channel, requests, s.terminal, payload.Command)
					return
				}
				output, code := "exec:"+s.Host.ID+"\n", uint32(0)
				if s.exec != nil {
					output, code = s.exec(ctx, payload.Command)
				}
				_, _ = io.WriteString(channel, output)
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{code}))
				return
			case "subsystem":
				var payload struct{ Name string }
				if ssh.Unmarshal(req.Payload, &payload) != nil || payload.Name != "sftp" {
					_ = req.Reply(false, nil)
					continue
				}
				_ = req.Reply(true, nil)
				server := sftp.NewRequestServer(channel, s.files)
				defer server.Close()
				_ = server.Serve()
				return
			default:
				_ = req.Reply(false, nil)
			}
		}
	default:
		_ = ch.Reject(ssh.UnknownChannelType, "unsupported")
	}
}

func serveTerminal(channel ssh.Channel, requests <-chan *ssh.Request, terminal func(string, ssh.Channel) uint32, command string) {
	go ssh.DiscardRequests(requests)
	code := terminal(command, channel)
	_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{code}))
}
