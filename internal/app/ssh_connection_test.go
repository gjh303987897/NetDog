package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/testutil/sshtest"
	sshTransport "netdog/internal/transport/ssh"
)

func TestSSHConnectionCardShowsJumpProgressAndRetries(t *testing.T) {
	target := sshtest.Start(t, "Build Server", nil)
	target.StallPTY.Store(true)
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "build.internal", 22, "gateway"
	jump := sshtest.Start(t, "gateway", map[string]string{sshEndpoint(host): sshEndpoint(target.Host)})
	a := New()
	defer a.CloseAll()
	a.Settings.VerifyHostKeys = false
	a.Hosts = []domain.Host{jump.Host, host}
	a.OpenHost(host)
	id := a.Active

	var deadline time.Time
	waitSSHState(t, a, func() bool {
		p := a.sshSessions[id].connection
		deadline = p.Deadline
		return p.Stage == sshTransport.TerminalOpeningShell
	})
	tester := ui.NewTester(a.View, 1100, 700)
	for _, text := range []string{
		"SSH " + sshEndpoint(host),
		a.T("Opening the remote terminal…"),
		a.T("Hop %d of %d · %s", 2, 2, sshEndpoint(host)),
	} {
		if !tester.HasText(text) {
			t.Fatalf("connection card did not show %q", text)
		}
	}
	initial := int(math.Ceil(deadline.Sub(tester.Now()).Seconds()))
	tester.Advance(time.Second)
	if !tester.HasText(a.T("Times out in %d s", initial-1)) {
		t.Fatal("the countdown did not advance")
	}

	authenticated := a.T("SSH authentication succeeded on %s.", sshEndpoint(jump.Host))
	if tester.HasText(authenticated) {
		t.Fatal("connection logs should start collapsed")
	}
	if err := tester.Click(a.T("Show logs")); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText(authenticated) || !tester.HasText(a.T("TCP connected to %s.", sshEndpoint(host))) {
		t.Fatal("connection log is missing the real jump or target events")
	}
	if err := tester.Click(a.T("Hide logs")); err != nil {
		t.Fatal(err)
	}
	if tester.HasText(authenticated) {
		t.Fatal("connection log did not collapse")
	}

	target.Disconnect()
	waitSSHState(t, a, func() bool {
		tab, _ := a.session(id)
		return tab.Status == domain.SessionClosed && tab.Error != ""
	})
	target.StallPTY.Store(false)
	tester = ui.NewTester(a.View, 1100, 700)
	if !tester.HasText(a.T("Connection failed")) {
		t.Fatal("connection failure did not stay in the card")
	}
	if err := tester.Click(a.T("Retry SSH")); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool {
		tab, _ := a.session(id)
		return tab.Status == domain.SessionConnected && a.terminals[id] != nil
	})
	tester = ui.NewTester(a.View, 1100, 700)
	if _, found := tester.Find(a.T("Show logs")); found {
		t.Fatal("connection card is still present after attaching the terminal")
	}
}

func TestSSHConnectionCardClosesPendingMobileSession(t *testing.T) {
	server := sshtest.Start(t, "Mobile Server", nil)
	server.StallPTY.Store(true)
	a := New()
	defer a.CloseAll()
	a.MobileWindowOptions("ios")
	a.Settings.VerifyHostKeys = false
	a.Settings.Language = domain.LanguageChinese
	a.ApplyLanguage()
	a.OpenHost(server.Host)
	id := a.Active
	waitSSHState(t, a, func() bool {
		return a.sshSessions[id].connection.Stage == sshTransport.TerminalOpeningShell
	})
	tester := ui.NewTester(a.View, 320, 560)
	if err := tester.Click("显示日志"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool {
		_, exists := a.session(id)
		return !exists && a.sshSessions[id] == nil && server.Active.Load() == 0
	})
}
