package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/testutil/sshtest"
	sshTransport "netdog/internal/transport/ssh"
)

func TestSSHHostTrustInlineForJumpAndTarget(t *testing.T) {
	target := sshtest.Start(t, "Target", nil)
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "target.internal", 22, "gateway"
	jump := sshtest.Start(t, "gateway", map[string]string{sshEndpoint(host): sshEndpoint(target.Host)})
	a := New()
	defer a.CloseAll()
	a.Settings.VerifyHostKeys = true
	a.Settings.TerminalTelemetry.Disabled = true
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")
	a.SetKnownHostsPath(knownHosts)
	a.Hosts = []domain.Host{jump.Host, host}
	a.OpenHost(host)
	id := a.Active

	for hop, key := range []ssh.PublicKey{jump.Key, target.Key} {
		addresses := []string{sshEndpoint(jump.Host), sshEndpoint(host)}
		address := addresses[hop]
		fingerprint := ssh.FingerprintSHA256(key)
		waitSSHState(t, a, func() bool {
			request := a.hostTrustForSession(id)
			return request != nil && request.Address == address
		})
		tester := ui.NewTesterWith(a.View, 1100, 700, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if !tester.HasText(a.T("Trust the key for %s?", address)) || !tester.HasText(fingerprint) ||
			!tester.HasText(a.T("Hop %d of %d: %s", hop+1, 2, a.Hosts[hop].Label)) {
			t.Fatal("connection card did not show this hop and its fingerprint")
		}
		if !a.inlineHostTrust || tester.HasText(a.T("Verifying host and authenticating…")) {
			t.Fatal("host approval did not take place inside the connection card")
		}
		if err := tester.Click(a.T("Copy fingerprint")); err != nil || tester.Clipboard() != fingerprint {
			t.Fatalf("could not copy fingerprint: %v", err)
		}
		if err := tester.Click(a.T("Trust and connect")); err != nil {
			t.Fatal(err)
		}
	}
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil && len(a.hostTrustQueue) == 0 })
	data, err := os.ReadFile(knownHosts)
	if err != nil || len(strings.Fields(string(data))) != 6 {
		t.Fatalf("expected one trust record per hop, got %q: %v", data, err)
	}
}

func TestSSHHostTrustCancelOnMobile(t *testing.T) {
	server := sshtest.Start(t, "Mobile Server", nil)
	a := New()
	defer a.CloseAll()
	a.MobileWindowOptions("ios")
	a.Settings.VerifyHostKeys = true
	a.Settings.Language = domain.LanguageChinese
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")
	a.SetKnownHostsPath(knownHosts)
	a.OpenHost(server.Host)
	id := a.Active
	waitSSHState(t, a, func() bool { return a.hostTrustForSession(id) != nil })
	tester := ui.NewTesterWith(a.View, 320, 560, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tester.SetInsets(40, 0, 24, 0)
	if !tester.HasText("信任并连接") || !tester.HasText(ssh.FingerprintSHA256(server.Key)) || !a.inlineHostTrust {
		t.Fatal("mobile connection card did not offer host approval")
	}
	if err := tester.Click("取消"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool {
		tab, _ := a.session(id)
		return tab.Error == sshTransport.ErrHostKeyRejected.Error() && len(a.hostTrustQueue) == 0 && server.Active.Load() == 0
	})
	data, err := os.ReadFile(knownHosts)
	if err != nil || len(data) != 0 {
		t.Fatalf("canceling saved a host key: %q, %v", data, err)
	}
}

func TestSSHHostTrustDialogDismissesWhenOperationCancels(t *testing.T) {
	a := New()
	defer a.CloseAll()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- a.approveHostKey(ctx, sshTransport.HostKeyChallenge{
			Address: "gateway:22", KeyType: "ssh-ed25519", Fingerprint: "SHA256:example",
		})
	}()
	waitSSHState(t, a, func() bool { return len(a.hostTrustQueue) == 1 })
	tester := ui.NewTesterWith(a.View, 920, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if _, ok := tester.AccessByRole(ui.RoleDialog, a.T("Unknown host key")); !ok || !tester.HasText("SHA256:example") {
		t.Fatal("tunneled operation did not show an in-app SSH confirmation")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("approval returned %v after cancelation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("approval waited after its context was canceled")
	}
	tester.Frame()
	if tester.HasText("SHA256:example") || len(a.hostTrustQueue) != 0 {
		t.Fatal("canceled approval stayed on screen")
	}
}
