package app

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh/knownhosts"

	"netcatty/internal/domain"
	"netcatty/internal/mobileterm"
	"netcatty/internal/testutil/sshtest"
)

func TestMobileSSHWorkspace(t *testing.T) {
	a := newTestApp()
	a.MobileWindowOptions()
	a.Settings.Language = domain.LanguageEnglish
	tt := ui.NewTester(a.View, 360, 760)
	if !tt.HasText("Edge Gateway") || tt.HasText("Local Terminal") {
		t.Fatal("mobile host list should show SSH targets only")
	}
	if err := tt.Click("Add host"); err != nil {
		t.Fatal(err)
	}
	if !a.hostEditor || a.hostDraft.Protocol != domain.ProtocolSSH || tt.HasText("Protocol") {
		t.Fatal("mobile editor should start with an SSH host and hide the desktop protocol selector")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	a.Sessions = []domain.Session{
		{ID: "a", Title: "First session", Status: domain.SessionConnecting},
		{ID: "b", Title: "Second session", Status: domain.SessionConnecting},
	}
	a.Active = "a"
	if err := tt.Click("Sessions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close session"); err != nil {
		t.Fatal(err)
	}
	if a.Active != "b" || len(a.Sessions) != 1 {
		t.Fatalf("closing the active session did not select the remaining one: %+v", a.Sessions)
	}
}

func TestMobileTerminalThroughJumpHost(t *testing.T) {
	targetServer := sshtest.Start(t, "target", nil)
	target := targetServer.Host
	target.Hostname, target.Port, target.JumpHostID = "target.internal", 22, "jump"
	address := func(host domain.Host) string { return net.JoinHostPort(host.Hostname, strconv.Itoa(host.Port)) }
	jump := sshtest.Start(t, "jump", map[string]string{address(target): address(targetServer.Host)})
	known := filepath.Join(t.TempDir(), "known_hosts")
	lines := knownhosts.Line([]string{address(jump.Host)}, jump.Key) + "\n" + knownhosts.Line([]string{address(target)}, targetServer.Key) + "\n"
	if err := os.WriteFile(known, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	a := New()
	a.MobileWindowOptions()
	a.SetKnownHostsPath(known)
	a.Settings.Language = domain.LanguageEnglish
	a.Settings.VerifyHostKeys = true
	a.Hosts = []domain.Host{jump.Host, target}
	defer a.CloseAll()
	tt := ui.NewTester(a.View, 360, 760)
	if err := tt.Click(target.Label); err != nil {
		t.Fatal(err)
	}
	var term *mobileterm.Session
	wait := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ready() {
			if time.Now().After(deadline) {
				t.Fatal("mobile terminal did not reach the expected state")
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait(func() bool {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
		if m := a.mobile.terminals[a.Active]; m != nil {
			term = m.session
		}
		return term != nil
	})
	tt.Frame()
	if err := tt.Click("Terminal input"); err != nil {
		t.Fatal(err)
	}
	tt.Type("mobile-echo")
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	wait(func() bool {
		frame := term.Frame(0)
		var output strings.Builder
		for _, line := range frame.Lines {
			for _, run := range line {
				output.WriteString(run.Text)
			}
		}
		return strings.Contains(output.String(), "mobile-echo")
	})
	select {
	case forwarded := <-jump.Forwarded:
		if forwarded != address(target) {
			t.Fatalf("forwarded to %q", forwarded)
		}
	default:
		t.Fatal("terminal did not use the jump host")
	}
}
