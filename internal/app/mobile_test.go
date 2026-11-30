package app

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh/knownhosts"

	"netdog/internal/domain"
	"netdog/internal/mobileterm"
	"netdog/internal/testutil/sshtest"
)

func TestMobileSSHWorkspace(t *testing.T) {
	a := newTestApp()
	a.MobileWindowOptions("android")
	a.Settings.Language = domain.LanguageEnglish
	tt := ui.NewTester(a.View, 360, 760)
	if err := tt.Click("Hosts"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Edge Gateway") || tt.HasText("Local Terminal") {
		t.Fatal("mobile host list should show SSH targets only")
	}
	if tt.HasText("Storage") {
		t.Fatal("mobile host list contains the removed storage workspace")
	}
	if err := tt.Click("Add host"); err != nil {
		t.Fatal(err)
	}
	if !a.hostEditor || a.hostDraft.Protocol != domain.ProtocolSSH || !tt.HasText("Protocol") {
		t.Fatal("mobile editor should default to SSH and allow switching to a remote desktop")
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
	a.MobileWindowOptions("android")
	a.SetKnownHostsPath(known)
	a.Settings.Language = domain.LanguageEnglish
	a.Settings.VerifyHostKeys = true
	a.Hosts = []domain.Host{jump.Host, target}
	defer a.CloseAll()
	tt := ui.NewTester(a.View, 360, 760)
	if err := tt.Click("Hosts"); err != nil {
		t.Fatal(err)
	}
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
	waitSSHState(t, a, func() bool {
		return len(a.recent.history) == 1 && a.recent.history[0] == hostConnectionRef(target)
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

func TestAppleMobileWorkspaceAdaptsAndKeepsTerminalFocus(t *testing.T) {
	a := newTestApp()
	a.MobileWindowOptions("ios")
	a.Settings.Language = domain.LanguageEnglish
	a.Sessions = []domain.Session{{ID: "one", Title: "First", Status: domain.SessionConnected}}
	a.Active, a.pendingTerminalFocus = "one", "one"
	a.mobile.page = mobileSessions
	client, remote := net.Pipe()
	defer remote.Close()
	terminal := &mobileTerminal{session: mobileterm.New(mobileTestPTY{client}, 100, nil, nil)}
	defer terminal.session.Close()
	a.mobile.terminals["one"] = terminal

	tt := ui.NewTester(a.View, 1024, 768)
	tt.SetInsets(24, 0, 20, 0)
	wide, ok := tt.Find("SSH terminal")
	if !ok || !tt.HasText("Search hosts") || wide.X < 260 || !tt.Focused("SSH terminal") {
		t.Fatalf("wide layout should place a focused terminal beside the host list, terminal bounds %+v", wide)
	}
	// A portrait iPad window may still be wide, while a narrow iPad window
	// must use the same layout as an iPhone even in landscape.
	tt.SetSize(768, 1024)
	if !tt.HasText("Search hosts") {
		t.Fatal("portrait iPad should retain its sidebar at 768 points")
	}
	tt.SetInsets(24, 20, 20, 20)
	compact, ok := tt.Find("SSH terminal")
	if !ok || tt.HasText("Search hosts") || compact.X != 20 || !tt.Focused("SSH terminal") {
		t.Fatalf("safe area should trigger compact layout and preserve terminal focus, terminal bounds %+v", compact)
	}
	tt.SetSize(390, 844)
	tt.SetInsets(59, 0, 350, 0)
	if !tt.HasText("Sessions") || !tt.Focused("SSH terminal") || a.mobile.terminals["one"] != terminal {
		t.Fatal("phone layout should keep the same foreground terminal when the software keyboard is open")
	}
}

func TestAppleMobileKeyboardSendsInputAndSwitchesSessions(t *testing.T) {
	a := newTestApp()
	a.MobileWindowOptions("ios")
	a.Settings.Language = domain.LanguageEnglish
	a.Sessions = []domain.Session{
		{ID: "one", Title: "First", Status: domain.SessionConnected},
		{ID: "two", Title: "Second", Status: domain.SessionConnecting},
	}
	a.Active, a.pendingTerminalFocus = "one", "one"
	a.mobile.page = mobileSessions
	client, remote := net.Pipe()
	defer remote.Close()
	term := mobileterm.New(mobileTestPTY{client}, 100, nil, nil)
	defer term.Close()
	a.mobile.terminals["one"] = &mobileTerminal{session: term}
	if err := remote.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.View, 1024, 768)
	tt.TypeKey(0, ui.KeyA, "a")
	tt.TypeKey(0, ui.KeySpace, " ")
	tt.Compose("中", 1)
	tt.Type("中文")
	tt.Key(ui.Ctrl, ui.KeyC)
	tt.Key(0, ui.KeyUp)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyBackspace)
	tt.SetClipboard("paste\ntext")
	tt.Key(ui.Super, ui.KeyV)
	tt.Key(0, ui.KeyEnter)
	want := "a 中文\x03\x1b[A\x1b[Z\x1b\x7fpaste\rtext\r"
	buf := make([]byte, len(want))
	if n, err := io.ReadFull(remote, buf); err != nil || string(buf) != want {
		t.Fatalf("input = %q (%v), want %q", buf[:n], err, want)
	}

	tt.Key(ui.Super, ui.Key2)
	if a.Active != "two" {
		t.Fatal("Command+2 did not select the second session")
	}
	tt.Key(ui.Super|ui.Shift, ui.KeyW)
	if a.Active != "one" || len(a.Sessions) != 1 || !tt.Focused("SSH terminal") {
		t.Fatal("closing a session with the keyboard did not focus the remaining terminal")
	}
}

type mobileTestPTY struct{ net.Conn }

func (mobileTestPTY) Resize(int, int) error { return nil }

// The tester exercises the MyGo controls over the bridge. UIKit rendering
// of the passive surfaces is checked separately on Apple devices.
func TestAppleMobileGlassNavigation(t *testing.T) {
	a := newTestApp()
	a.MobileWindowOptions("ios")
	a.Settings.Language = domain.LanguageEnglish
	navigation, addHost := &testMobileGlassSurface{handle: 1}, &testMobileGlassSurface{handle: 2}
	a.mobile.glass = &mobileGlass{
		navigation: mobileGlassSurface{view: navigation},
		addHost:    mobileGlassSurface{view: addHost},
	}
	defer a.CloseAll()
	tt := ui.NewTester(a.View, 390, 844)
	tt.SetInsets(59, 0, 34, 0)
	phoneNav, ok := tt.Find("Sessions")
	if !ok || phoneNav.Y < 730 || phoneNav.Y+phoneNav.H > 810 || navigation.configured == 0 || !tt.HasText("Saved VNC connections") {
		t.Fatalf("expected glass navigation and Services on iPhone startup, nav %+v", phoneNav)
	}
	if err := tt.Click("Hosts"); err != nil || addHost.configured == 0 {
		t.Fatalf("glass navigation did not open Hosts: %v", err)
	}
	if err := tt.Click("Add host"); err != nil || !a.hostEditor {
		t.Fatalf("glass backdrop intercepted Add host: %v", err)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.SetSize(1024, 768)
	padNav, ok := tt.Find("Sessions")
	if !ok || padNav.X+padNav.W > 264 || padNav.Y > 180 {
		t.Fatalf("expected iPad navigation near the top of the sidebar, got %+v", padNav)
	}
	if err := tt.Click("Settings"); err != nil || a.mobile.page != mobileSettings {
		t.Fatalf("glass backdrop intercepted sidebar navigation: %v", err)
	}
	if err := tt.Click("Sessions"); err != nil {
		t.Fatal(err)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true})
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if a.mobile.page != mobileSettings || !tt.HasText("Liquid Glass") || tt.FramePending() {
		t.Fatal("Settings must remain available with both visual effects reduced")
	}
	if err := tt.Click("Use Liquid Glass"); err != nil || a.Settings.UIStyle != domain.UIStyleClassic {
		t.Fatalf("could not switch to the classic navigation: %v", err)
	}
	classicNav, ok := tt.Find("Sessions")
	if !ok || classicNav.Y < 600 {
		t.Fatalf("classic style should restore the sidebar footer, got %+v", classicNav)
	}
}

type testMobileGlassSurface struct {
	handle     uintptr
	configured int
}

func (s *testMobileGlassSurface) NativeView() uintptr { return s.handle }
func (s *testMobileGlassSurface) Configure(int, int)  { s.configured++ }
func (s *testMobileGlassSurface) Close() error        { return nil }

const composePSFixture = "dev$ docker compose ps -a\r\n" +
	"NAME          IMAGE   COMMAND           SERVICE   CREATED         STATUS                     PORTS\r\n" +
	"demo-web-1    nginx   \"nginx -g run\"    web       4 seconds ago   Up 2 seconds (unhealthy)   0.0.0.0:8080->80/tcp\r\n" +
	"dev$ "

func assertComposeOutput(t *testing.T, tt *ui.Tester, original ui.Rect) {
	t.Helper()
	formatted, shown := tt.Find("Formatted terminal output")
	if !shown || formatted != original {
		t.Fatalf("the Compose result did not replace the terminal viewport: original=%+v formatted=%+v", original, formatted)
	}
	for _, text := range []string{"docker compose ps -a", "web", "demo-web-1", "nginx", "Unhealthy · Up 2 seconds (unhealthy)", "Ports: 0.0.0.0:8080->80/tcp"} {
		if !tt.HasText(text) {
			t.Fatalf("missing Compose result text %q", text)
		}
	}
}

func TestMobileComposePSUsesTheSSHViewport(t *testing.T) {
	for _, platform := range []string{"android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := newTestApp()
			t.Cleanup(a.CloseAll)
			a.MobileWindowOptions(platform)
			a.Settings.Language = domain.LanguageEnglish
			a.Sessions = []domain.Session{{ID: "one", Title: "SSH test", Status: domain.SessionConnected}}
			a.Active = "one"
			a.showMobilePage(mobileSessions)
			client, remote := net.Pipe()
			defer remote.Close()
			a.attachMobileStream("one", mobileTestPTY{client}, func(error) {})
			terminal := a.mobile.terminals["one"]
			tt := ui.NewTester(a.View, 420, 840)
			original, ok := tt.Find("SSH terminal")
			if !ok {
				t.Fatal("original SSH terminal is missing")
			}
			if _, err := io.WriteString(remote, composePSFixture); err != nil {
				t.Fatal(err)
			}
			waitTerminalExtension(t, a, func() bool { return a.extension("one").lens != nil })
			tt.Frame()
			assertComposeOutput(t, tt, original)
			keyPlatform := platform
			if platform == "ios" {
				keyPlatform = "darwin"
			}
			binding := domain.DefaultShortcuts(keyPlatform)[domain.ShortcutTerminalOutput]
			pressShortcut(tt, binding)
			if tt.HasText("Unhealthy ·") || !strings.Contains(string(terminal.session.History()), "Up 2 seconds (unhealthy)") {
				t.Fatal("the shortcut did not restore the complete terminal output")
			}
			pressShortcut(tt, binding)
			assertComposeOutput(t, tt, original)
			if err := tt.Click("Esc"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if tt.HasText("Unhealthy ·") || a.mobile.terminals["one"] != terminal {
				t.Fatal("terminal input did not return to the same SSH session")
			}
			if err := remote.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var input [1]byte
			if _, err := io.ReadFull(remote, input[:]); err != nil || input[0] != '\x1b' {
				t.Fatalf("SSH peer received %q, want Escape (%v)", input, err)
			}

			if _, err := io.WriteString(remote, "df -lh\r\nFilesystem Size Used Avail Use% Mounted on\r\n/dev/vda1 20G 19G 1G 95% /\r\ndev$ "); err != nil {
				t.Fatal(err)
			}
			waitTerminalExtension(t, a, func() bool {
				view := a.extension("one").lens
				return view != nil && view.Filesystems != nil
			})
			tt.Frame()
			bar, shown := tt.Find("Disk space usage")
			if !shown || bar.W < 100 || bar.X < original.X || bar.X+bar.W > original.X+original.W ||
				!tt.HasText("Available: 1G") || !tt.HasText("Used: 19G") {
				t.Fatalf("filesystem capacity should fit in the mobile terminal: bar=%+v terminal=%+v", bar, original)
			}
		})
	}
}

const commandReportFixture = "dev$ grep -rnC1 timeout logs/\r\n" +
	"logs/app log-6-before\r\nlogs/app log:7:request timeout\r\ndev$ "

func assertGrepReport(t *testing.T, tt *ui.Tester, original ui.Rect) {
	t.Helper()
	formatted, shown := tt.Find("Formatted terminal output")
	if !shown || formatted != original {
		t.Fatalf("report did not use the original viewport: original=%+v formatted=%+v", original, formatted)
	}
	for _, text := range []string{"logs/app log", "before", "request timeout"} {
		if !tt.HasText(text) {
			t.Fatalf("missing formatted result %q", text)
		}
	}
}

func TestMobileCommandReportPreservesTheSSHSession(t *testing.T) {
	for _, platform := range []string{"android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := newTestApp()
			t.Cleanup(a.CloseAll)
			a.MobileWindowOptions(platform)
			a.Settings.Language = domain.LanguageEnglish
			a.Sessions = []domain.Session{{ID: "one", Title: "SSH test", Status: domain.SessionConnected}}
			a.Active = "one"
			a.showMobilePage(mobileSessions)
			client, remote := net.Pipe()
			defer remote.Close()
			a.attachMobileStream("one", mobileTestPTY{client}, func(error) {})
			terminal := a.mobile.terminals["one"]
			tt := ui.NewTester(a.View, 420, 840)
			original, ok := tt.Find("SSH terminal")
			if !ok {
				t.Fatal("original SSH terminal is missing")
			}
			if _, err := io.WriteString(remote, commandReportFixture); err != nil {
				t.Fatal(err)
			}
			waitTerminalExtension(t, a, func() bool {
				view := a.extension("one").lens
				return view != nil && view.Report != nil
			})
			tt.Frame()
			assertGrepReport(t, tt, original)
			keyPlatform := platform
			if platform == "ios" {
				keyPlatform = "darwin"
			}
			binding := domain.DefaultShortcuts(keyPlatform)[domain.ShortcutTerminalOutput]
			pressShortcut(tt, binding)
			if _, shown := tt.Find("Formatted terminal output"); shown ||
				!strings.Contains(string(terminal.session.History()), "logs/app log:7:request timeout") {
				t.Fatal("the shortcut did not restore the original output")
			}
			pressShortcut(tt, binding)
			assertGrepReport(t, tt, original)
			if _, err := io.WriteString(remote, "free -h\r\ntotal used free shared buff/cache available\r\nMem: 2Gi 1Gi 512Mi 0B 512Mi 1Gi\r\ndev$ "); err != nil {
				t.Fatal(err)
			}
			waitTerminalExtension(t, a, func() bool {
				view := a.extension("one").lens
				return view != nil && view.Title == "free -h"
			})
			tt.Frame()
			bar, shown := tt.Find("Available memory")
			if !shown || bar.W < 100 || bar.X < original.X || bar.X+bar.W > original.X+original.W ||
				!tt.HasText("Available: 1Gi") {
				t.Fatalf("memory bar should fit in the mobile terminal: bar=%+v terminal=%+v", bar, original)
			}
			pressShortcut(tt, binding)
			if tt.HasText("Available: 1Gi") || !strings.Contains(string(terminal.session.History()), "Mem: 2Gi 1Gi") {
				t.Fatal("the shortcut did not restore the raw memory report")
			}
			pressShortcut(tt, binding)
			if err := tt.Click("Esc"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, shown := tt.Find("Formatted terminal output"); shown || a.mobile.terminals["one"] != terminal {
				t.Fatal("input did not return to the same SSH session")
			}
			if err := remote.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var input [1]byte
			if _, err := io.ReadFull(remote, input[:]); err != nil || input[0] != '\x1b' {
				t.Fatalf("SSH peer received %q, want Escape (%v)", input, err)
			}
		})
	}
}

func TestMobileFormattedOutputCanReturnToTheSameTerminal(t *testing.T) {
	for _, platform := range []string{"android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := newTestApp()
			t.Cleanup(a.CloseAll)
			a.MobileWindowOptions(platform)
			a.Settings.Language = domain.LanguageEnglish
			a.Sessions = []domain.Session{{ID: "one", Title: "SSH test", Status: domain.SessionConnected}}
			a.Active = "one"
			a.showMobilePage(mobileSessions)
			client, remote := net.Pipe()
			defer remote.Close()
			a.attachMobileStream("one", mobileTestPTY{client}, func(error) {})
			terminal := a.mobile.terminals["one"]
			if _, err := io.WriteString(remote, ffmpegFixture); err != nil {
				t.Fatal(err)
			}
			waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })
			tt := ui.NewTester(a.View, 420, 840)
			formatted, shown := tt.Find("Formatted terminal output")
			original, mounted := tt.Find("SSH terminal")
			if !tt.HasText("FFmpeg") || !shown || !mounted || formatted != original || formatted.H < 150 {
				t.Fatalf("formatted output did not replace the mobile output area: original=%+v formatted=%+v", original, formatted)
			}
			keyPlatform := "android"
			if platform == "ios" {
				keyPlatform = "darwin"
			}
			binding := domain.DefaultShortcuts(keyPlatform)[domain.ShortcutTerminalOutput]
			pressShortcut(tt, binding)
			if _, found := tt.Find("SSH terminal"); !found || tt.HasText("FFmpeg") || a.mobile.terminals["one"] != terminal {
				t.Fatal("mobile shortcut did not restore the original terminal")
			}
			pressShortcut(tt, binding)
			if !tt.HasText("FFmpeg") {
				t.Fatal("mobile shortcut did not restore formatted output")
			}
			if _, err := io.WriteString(remote, "Conversion failed!\r\n$ cat README.md\r\n# Mobile document\r\n$ "); err != nil {
				t.Fatal(err)
			}
			waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg == nil })
			tt.Frame()
			if _, found := tt.Find("SSH terminal"); !found || tt.HasText("Mobile document") || a.extension("one").MarkdownOpen {
				t.Fatal("cat opened a Markdown preview")
			}
			if !strings.Contains(string(terminal.session.History()), "# Mobile document") {
				t.Fatal("cat output lost Markdown syntax")
			}
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			tt.Scroll(370, 660, 0, 700)
			if err := tt.Click("Show formatted command output"); err != nil {
				t.Fatal(err)
			}
			if !a.Settings.TerminalOutputDisabled || a.mobile.terminals["one"] != terminal {
				t.Fatal("turning off formatted output changed the terminal session")
			}
		})
	}
}
