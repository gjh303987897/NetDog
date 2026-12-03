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
		a.T("Hop %d of %d: %s", 2, 2, host.Label),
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
	if _, found := tester.Find(a.T("Retry SSH")); !found {
		t.Fatal("failed connection should offer a retry button")
	}
	tester.Key(0, ui.KeyEnter)
	waitSSHState(t, a, func() bool {
		tab, _ := a.session(id)
		return tab.Status == domain.SessionConnected && a.terminals[id] != nil
	})
	tester.Frame()
	tester.Advance(200 * time.Millisecond)
	if _, found := tester.Find(a.T("Show logs")); found {
		t.Fatal("connection card is still present after attaching the terminal")
	}
	if !tester.Focused(a.T("Terminal")) {
		t.Fatal("the attached terminal did not take keyboard focus")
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

func TestSSHConnectionCardStagesAndLogMotion(t *testing.T) {
	a := New()
	a.Settings.Language = domain.LanguageEnglish
	tab := domain.Session{ID: "test", Status: domain.SessionConnecting}
	hop := domain.Host{Label: "Gateway", Hostname: "gateway.test", Port: 2222}
	target := domain.Host{Label: "Server", Hostname: "server.test", Port: 22}
	progress := &sshConnectionProgress{}
	progress.record(sshTransport.TerminalProgress{Stage: sshTransport.TerminalConnecting, Hop: 1}, hop)
	a.sshSessions[tab.ID] = &sshSession{
		dial: &sshDial{}, route: []domain.Host{hop, target}, connection: progress,
	}
	theme, colors := a.appearance(false)
	view := func(c *ui.Context) {
		c.SetTheme(theme)
		a.sshConnectionView(c, tab, colors, false)
	}
	tt := ui.NewTester(view, 820, 510)
	if !tt.HasText("Hop 1 of 2: Gateway") || !tt.HasText("SSH gateway.test:2222") {
		t.Fatal("connection card did not name the current jump host and port")
	}
	first := func() float64 {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleProgress, "TCP connection")
		if !ok {
			t.Fatal("first progress bar is missing")
		}
		return info.Now
	}
	second := func() float64 {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleProgress, "SSH authentication")
		if !ok {
			t.Fatal("second progress bar is missing")
		}
		return info.Now
	}
	start := first()
	tt.Advance(210 * time.Millisecond)
	if first() <= start || second() != 0 {
		t.Fatal("waiting for SSH should advance the first bar on its own")
	}
	progress.record(sshTransport.TerminalProgress{Stage: sshTransport.TerminalOpeningShell, Hop: 2}, target)
	tt.Frame()
	if !tt.HasText("Hop 2 of 2: Server") || !tt.HasText("SSH server.test:22") || first() != 100 || second() != 0 {
		t.Fatal("the active target and first bar should update before the second fills")
	}
	tt.Advance(300 * time.Millisecond)
	if second() != 0 {
		t.Fatal("the second bar started before its delay elapsed")
	}
	tt.Advance(40 * time.Millisecond)
	if value := second(); value <= 0 || value >= 100 {
		t.Fatalf("the second bar should advance without claiming a completed connection: %.2f", value)
	}

	card := func() ui.Rect {
		t.Helper()
		r, ok := tt.Find("SSH connection progress")
		if !ok {
			t.Fatal("connection card is missing")
		}
		return r
	}
	closed := card()
	if err := tt.Click("Show logs"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(80 * time.Millisecond)
	opening := card()
	tt.Advance(200 * time.Millisecond)
	open := card()
	if opening.H <= closed.H || opening.H >= open.H {
		t.Fatalf("log panel did not expand between its closed and open sizes: %v / %v / %v", closed, opening, open)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if err := tt.Click("Hide logs"); err != nil {
		t.Fatal(err)
	}
	if card() != closed {
		t.Fatal("log panel did not collapse immediately with Reduce Motion")
	}
}
