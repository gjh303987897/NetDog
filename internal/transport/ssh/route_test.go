package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/testutil/sshtest"
)

func waitRouteClosed(t *testing.T, servers ...*sshtest.Server) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		closed := true
		for _, server := range servers {
			closed = closed && server.Active.Load() == 0
		}
		if closed {
			return
		}
		select {
		case <-deadline:
			t.Fatal("jump connections were not released")
		case <-tick.C:
		}
	}
}

func TestSSHJumpRoutesAuthenticateAndVerifyEveryHop(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run(strings.Repeat("jump", count), func(t *testing.T) {
			targetServer := sshtest.Start(t, "device", nil)
			target := targetServer.Host
			// This address cannot be resolved locally. Only the jump server
			// knows how to reach it, proving destination dialing is remote.
			target.Hostname, target.Port = "device.internal", 22
			innerServer := sshtest.Start(t, "inner", map[string]string{
				"device.internal:22": net.JoinHostPort(targetServer.Host.Hostname, stringPort(targetServer.Host.Port)),
			})
			inner := innerServer.Host
			route := []domain.Host{inner, target}
			servers := []*sshtest.Server{innerServer, targetServer}
			if count == 2 {
				outerServer := sshtest.Start(t, "outer", map[string]string{
					"inner.internal:22": net.JoinHostPort(inner.Hostname, stringPort(inner.Port)),
				})
				inner.Hostname, inner.Port, inner.JumpHostID = "inner.internal", 22, "outer"
				route = []domain.Host{outerServer.Host, inner, target}
				servers = append(servers, outerServer)
			}
			route[len(route)-1].JumpHostID = "inner"
			known := filepath.Join(t.TempDir(), "known_hosts")
			var approved []string
			approve := func(_ context.Context, key HostKeyChallenge) error {
				approved = append(approved, key.Address)
				if key.KeyType != ssh.KeyAlgoED25519 || !strings.HasPrefix(key.Fingerprint, "SHA256:") {
					return ErrHostKeyRejected
				}
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for range 2 {
				conn, err := DialRouteWithApproval(ctx, route, known, true, approve)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := conn.Write([]byte("hello through jumps")); err != nil {
					t.Fatal(err)
				}
				data := make([]byte, len("hello through jumps"))
				if _, err := io.ReadFull(conn, data); err != nil || string(data) != "hello through jumps" {
					t.Fatalf("terminal echo=%q err=%v", data, err)
				}
				output, err := conn.Exec(ctx, "test")
				if err != nil || string(output) != "exec:device\n" {
					t.Fatalf("exec output=%q err=%v", output, err)
				}
				_ = conn.Close()
				waitRouteClosed(t, servers...)
			}
			if len(approved) != len(route) {
				t.Fatalf("host keys were not independently verified and reused: %v", approved)
			}
			for i, hop := range route {
				if approved[i] != net.JoinHostPort(hop.Hostname, stringPort(hop.Port)) {
					t.Fatalf("wrong host key identity: %v", approved)
				}
			}

			// A changed target key must be refused, even when the user would
			// approve an unknown key. It must also release all parent hops.
			raw, err := os.ReadFile(known)
			if err != nil {
				t.Fatal(err)
			}
			replaced := strings.Replace(string(raw),
				strings.TrimSpace(string(ssh.MarshalAuthorizedKey(targetServer.Key))),
				strings.TrimSpace(string(ssh.MarshalAuthorizedKey(innerServer.Key))), 1)
			if err := os.WriteFile(known, []byte(replaced), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := DialClientRouteWithApproval(ctx, route, known, true, approve); err == nil {
				t.Fatal("changed target host key accepted")
			}
			if len(approved) != len(route) {
				t.Fatal("changed key was treated as an unknown key")
			}
			waitRouteClosed(t, servers...)
		})
	}
}

func stringPort(port int) string { return fmt.Sprint(port) }

func TestJumpRouteFailuresNeverFallBackToDirect(t *testing.T) {
	target := sshtest.Start(t, "device", nil)
	jump := sshtest.Start(t, "jump", nil) // Forwarding deliberately prohibited.
	host := target.Host
	host.JumpHostID = jump.Host.ID
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	known := filepath.Join(t.TempDir(), "known_hosts")
	if _, err := DialClientWithApproval(ctx, host, known, false, nil); !errors.Is(err, domain.ErrJumpHostMissing) {
		t.Fatalf("unresolved jump host did not fail closed: %v", err)
	}
	route := []domain.Host{jump.Host, host}
	if _, err := DialClientRouteWithApproval(ctx, route, known, false, nil); err == nil {
		t.Fatal("prohibited forwarding fell back to direct connection")
	}
	waitRouteClosed(t, jump, target)
}

func TestJumpRouteAuthenticationFailureReleasesParents(t *testing.T) {
	target := sshtest.Start(t, "device", nil)
	address := net.JoinHostPort(target.Host.Hostname, stringPort(target.Host.Port))
	jump := sshtest.Start(t, "jump", map[string]string{address: address})
	host := target.Host
	host.JumpHostID, host.Password = jump.Host.ID, "wrong-password"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := DialClientRouteWithApproval(ctx, []domain.Host{jump.Host, host}, "", false, nil); err == nil {
		t.Fatal("wrong target credential accepted")
	}
	waitRouteClosed(t, jump, target)
}

func TestJumpRouteCancellationInterruptsHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	address := listener.Addr().String()
	jump := sshtest.Start(t, "jump", map[string]string{"stalled.internal:22": address})
	host := domain.Host{ID: "stalled", Hostname: "stalled.internal", Port: 22, Username: "user", Password: "password", JumpHostID: jump.Host.ID}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = DialClientRouteWithApproval(ctx, []domain.Host{jump.Host, host}, "", false, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stalled handshake did not respect context: %v", err)
	}
	select {
	case conn := <-accepted:
		defer conn.Close()
	case <-time.After(time.Second):
		t.Fatal("test did not reach the stalled handshake")
	}
	waitRouteClosed(t, jump)
}

func TestTargetDisconnectReleasesJump(t *testing.T) {
	target := sshtest.Start(t, "device", nil)
	address := net.JoinHostPort(target.Host.Hostname, stringPort(target.Host.Port))
	jump := sshtest.Start(t, "jump", map[string]string{address: address})
	host := target.Host
	host.JumpHostID = jump.Host.ID
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := DialClientRouteWithApproval(ctx, []domain.Host{jump.Host, host}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	target.Disconnect()
	waitRouteClosed(t, jump, target)
}
