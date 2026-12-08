package app

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func showFullTerminalNavigation(t *testing.T, tt *ui.Tester, a *App) {
	t.Helper()
	if err := tt.Click(a.T("Show full navigation")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * sidebarLayoutDuration)
}

func clickWorkspaceNavigation(t *testing.T, tt *ui.Tester, a *App, label string) {
	t.Helper()
	if _, ok := tt.Find(a.T("Show full navigation")); ok {
		showFullTerminalNavigation(t, tt, a)
	}
	label = a.T(label)
	nav, navOK := tt.Find(a.T("Workspace navigation"))
	item, itemOK := tt.Find(label)
	if navOK && itemOK {
		center := item.Y + item.H/2
		if center < nav.Y || center >= nav.Y+nav.H {
			tt.Scroll(nav.X+nav.W/2, nav.Y+nav.H/2, 0, center-(nav.Y+nav.H/2))
		}
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopNavigationKeepsPositionAcrossPages(t *testing.T) {
	a := New()
	a.Settings.Language = domain.LanguageEnglish
	a.Section = SectionServices
	tt := ui.NewTester(a.View, 1000, 800)
	hosts, ok := tt.Find("Hosts")
	if !ok {
		t.Fatal("Hosts navigation is missing")
	}
	for _, label := range []string{"Hosts", "VNC", "Persistent sessions", "Databases (Beta)", "Keychain",
		"Snippets", "Port Forwarding", "Proxmox VE", "Settings", "Services"} {
		clickWorkspaceNavigation(t, tt, a, label)
		if bounds, ok := tt.Find("Hosts"); !ok || bounds != hosts {
			t.Fatalf("switching to %q moved the Hosts navigation item from %+v to %+v", label, hosts, bounds)
		}
		if search, ok := tt.Find("Search hosts"); ok && search.X < sidebarWidth {
			t.Fatalf("%q displayed host search in navigation: %+v", label, search)
		}
	}
}

func TestTerminalSidebarExpandsSavedHosts(t *testing.T) {
	for _, tc := range []struct {
		name         string
		style        domain.UIStyle
		reduceMotion bool
	}{
		{"classic", domain.UIStyleClassic, false},
		{"glass", domain.UIStyleGlass, false},
		{"reduced motion", domain.UIStyleClassic, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.Settings.UIStyle = tc.style
			a.WindowOptions("darwin")
			a.Section = SectionSettings
			a.Sessions = []domain.Session{
				{ID: "one", Title: "First shell", Local: true, Status: domain.SessionConnected},
				{ID: "two", Title: "Second shell", Local: true, Status: domain.SessionConnecting},
			}
			a.Active = "one"
			t.Cleanup(a.CloseAll)
			term := extensionTerminal(t, a, "one")
			tt := ui.NewTesterWith(a.View, 860, 560, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: tc.reduceMotion},
			})
			bounds := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%q is missing", label)
				}
				return r
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			panel := func() ui.Rect { return bounds("Saved hosts") }
			anchor := bounds("Hosts")
			if _, ok := tt.Find("Saved host list"); ok {
				t.Fatal("the old pinned host list is still present in Settings")
			}
			click("First shell")
			start := panel()
			if !tc.reduceMotion && (!nearPaneRect(start, ui.Rect{X: start.X, Y: anchor.Y, W: start.W, H: anchor.H})) {
				t.Fatalf("the panel did not start at the Hosts button: button=%+v panel=%+v", anchor, start)
			}
			if _, ok := tt.Access("Workspace navigation"); ok {
				t.Fatal("navigation is still interactive beneath the expanded panel")
			}
			terminalBounds := paneRect(t, tt, "First shell")
			cols, rows := term.Size()
			assertTerminal := func() {
				t.Helper()
				if c, r := term.Size(); c != cols || r != rows ||
					!nearPaneRect(paneRect(t, tt, "First shell"), terminalBounds) ||
					!tt.Focused("Terminal") || a.terminals["one"] != term || a.Active != "one" {
					t.Fatal("the sidebar transition changed terminal geometry, identity or focus")
				}
			}
			tt.Advance(sidebarLayoutDuration / 2)
			middle := panel()
			tt.Advance(sidebarLayoutDuration)
			expanded := panel()
			search := bounds("Search hosts")
			list := bounds("Saved host list")
			last := bounds(a.Hosts[len(a.Hosts)-1].Label)
			if expanded.Y >= anchor.Y || expanded.Y+expanded.H <= anchor.Y+anchor.H || search.Y < expanded.Y || search.Y+search.H > list.Y ||
				last.Y+last.H > list.Y+list.H {
				t.Fatalf("the panel did not expand around the Hosts button: button=%+v panel=%+v last=%+v", anchor, expanded, last)
			}
			if tc.reduceMotion {
				if !nearPaneRect(start, expanded) {
					t.Fatal("the panel animated with Reduce Motion enabled")
				}
			} else if !(expanded.Y < middle.Y && middle.Y < start.Y &&
				start.Y+start.H < middle.Y+middle.H && middle.Y+middle.H < expanded.Y+expanded.H) {
				t.Fatalf("both edges should move away from the Hosts button: %+v -> %+v -> %+v", start, middle, expanded)
			}
			assertTerminal()

			showFullTerminalNavigation(t, tt, a)
			if _, ok := tt.Find("Saved host list"); ok {
				t.Fatal("restoring navigation left a duplicate list in the sidebar")
			}
			if _, ok := tt.Find("Search hosts"); ok {
				t.Fatal("restoring navigation left the host panel search visible")
			}
			assertTerminal()
			click("Second shell")
			if _, ok := tt.Find("Show saved hosts only"); !ok {
				t.Fatal("changing terminal tabs reset the restored layout")
			}
			click("Show saved hosts only")
			tt.Advance(sidebarLayoutDuration)
			if !nearPaneRect(panel(), expanded) {
				t.Fatal("the button did not expand the panel again")
			}
			clickWorkspaceNavigation(t, tt, a, "Settings")
			click("First shell")
			tt.Advance(sidebarLayoutDuration)
			if _, ok := tt.Find("Show full navigation"); !ok || !nearPaneRect(panel(), expanded) {
				t.Fatal("returning from Settings did not automatically expand the panel")
			}
		})
	}
}

func TestSavedHostsOnHomePageScrollAndEdit(t *testing.T) {
	a := newTestApp()
	a.Settings.Language = domain.LanguageChinese
	a.Section = SectionKnownHosts
	a.Sessions = []domain.Session{{ID: "shell", Title: "Open terminal", Status: domain.SessionConnecting, Local: true}}
	a.Active = "shell"
	for i := range 20 {
		label := fmt.Sprintf("Host %02d", i)
		a.Hosts = append(a.Hosts, domain.Host{ID: label, Label: label, Hostname: "test.example", Protocol: domain.ProtocolSSH})
	}
	tt := ui.NewTester(a.View, 860, 560)
	list, ok := tt.Find(a.T("Saved host list"))
	if !ok || list.X < sidebarWidth || list.W < 500 || !tt.HasText(a.T("Known Hosts")) ||
		tt.HasText(a.T("Saved hosts")) || tt.HasText(a.T("No known hosts")) || tt.HasText("ssh-ed25519") {
		t.Fatalf("the Hosts page did not show a full-width saved host list with one heading: %+v", list)
	}
	last := a.Hosts[len(a.Hosts)-1]
	tt.Wheel(list.X+list.W/2, list.Y+list.H/2, 0, 10000)
	tt.Advance(time.Second)
	if err := tt.RightClick(last.Label); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(a.T("Edit")); err != nil {
		t.Fatal(err)
	}
	if !a.hostEditor || a.editingHost != last.ID {
		t.Fatal("the saved host cannot be edited from the home page")
	}
	a.hostDraft.Label = "Unsaved label"
	if err := tt.Click(a.T("Cancel")); err != nil {
		t.Fatal(err)
	}
	if a.hostEditor || a.Section != SectionKnownHosts || !tt.HasText(a.T("Known Hosts")) {
		t.Fatal("Cancel did not return to Hosts with a terminal still open")
	}
	if a.Hosts[len(a.Hosts)-1].Label != last.Label || a.Active != "shell" || len(a.Sessions) != 1 {
		t.Fatal("Cancel changed the saved host or the open terminal")
	}
}

func TestSavedHostsCanOpenFromHomePage(t *testing.T) {
	a := newTestApp()
	a.Section = SectionSettings
	t.Cleanup(a.CloseAll)
	tt := ui.NewTester(a.View, 1000, 720)
	clickWorkspaceNavigation(t, tt, a, "Hosts")
	if err := tt.Click(a.T("Search hosts")); err != nil {
		t.Fatal(err)
	}
	local := a.Hosts[len(a.Hosts)-1]
	tt.Type(local.Label)
	if _, ok := tt.Find(a.Hosts[0].Label); ok {
		t.Fatal("search did not filter the saved hosts on the home page")
	}
	if err := tt.Click(local.Label); err != nil {
		t.Fatal(err)
	}
	session, ok := a.session(a.Active)
	if !ok || session.HostID != local.ID || a.Section != SectionHosts || a.Selected != local.ID {
		t.Fatal("clicking a saved host did not open its terminal")
	}
	if _, ok := tt.Find(a.T("Show full navigation")); !ok {
		t.Fatal("opening a saved host did not expand the sidebar")
	}
}

func TestSidebarToggleExpandsWorkspaceAndPreservesContext(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
			t.Run(platform+"/"+string(style), func(t *testing.T) {
				a := newTestApp()
				a.Settings.UIStyle = style
				a.Settings.Language = domain.LanguageChinese
				a.WindowOptions(platform)
				a.Query, a.Selected = "Edge", "edge-1"
				a.Sessions = []domain.Session{
					{ID: "one", Title: "First terminal", Local: true, Status: domain.SessionConnected},
					{ID: "two", Title: "Second terminal", Local: true, RootID: "one", Status: domain.SessionConnected},
				}
				a.Active = "one"
				layout := &domain.Pane{Direction: domain.SplitVertical, Percent: 60,
					Children: []*domain.Pane{{SessionID: "one"}, {SessionID: "two"}}}
				a.splitTrees["one"] = layout
				first, second := extensionTerminal(t, a, "one"), extensionTerminal(t, a, "two")
				first.Feed([]byte("persistent first terminal\r\n"))
				second.Feed([]byte("persistent second terminal\r\n"))
				t.Cleanup(a.CloseAll)
				tt := ui.NewTester(a.View, 1000, 680)
				firstPane := func() ui.Rect {
					r, ok := tt.Find(a.T("Terminal pane %s", "First terminal"))
					if !ok {
						t.Fatal("first terminal pane is missing")
					}
					return r
				}
				shown := firstPane()
				cols, rows := first.Size()
				if err := tt.Click(a.T("Hide sidebar")); err != nil {
					t.Fatal(err)
				}
				if !a.Settings.SidebarHidden {
					t.Fatal("navigation did not hide")
				}
				if _, ok := tt.Find(a.T("Search hosts")); ok {
					t.Fatal("hidden navigation still takes space or input")
				}
				if got, ok := tt.Access(a.T("Show sidebar")); !ok || got.Expanded || !got.Focusable {
					t.Fatal("the restore button is not available to assistive technology")
				}
				wider, sameRows := first.Size()
				if wider <= cols || sameRows != rows {
					t.Fatalf("terminal did not receive the released width: %dx%d -> %dx%d", cols, rows, wider, sameRows)
				}
				hidden := firstPane()
				if hidden.X >= shown.X || hidden.W <= shown.W {
					t.Fatalf("terminal pane did not expand on the first frame: shown=%+v hidden=%+v", shown, hidden)
				}
				tt.Advance(time.Second)
				tt.Frame()
				if !nearPaneRect(firstPane(), hidden) {
					t.Fatal("terminal pane kept animating after the toggle")
				}
				if err := tt.Click(a.T("Show sidebar")); err != nil {
					t.Fatal(err)
				}
				if !nearPaneRect(firstPane(), shown) {
					t.Fatal("terminal pane did not return to its original bounds on the first frame")
				}
				if err := tt.Click(a.T("Hide sidebar")); err != nil {
					t.Fatal(err)
				}
				a.Section = SectionSettings
				tt.Frame()
				if !tt.HasText(a.T("Application behavior is stored in the native vault file.")) {
					t.Fatal("management page is not usable with navigation hidden")
				}
				if err := tt.Click(a.T("Show sidebar")); err != nil {
					t.Fatal(err)
				}
				if a.Settings.SidebarHidden || a.Section != SectionSettings {
					t.Fatal("restoring navigation changed the current page")
				}
				if _, ok := tt.Find(a.T("Workspace navigation")); !ok {
					t.Fatal("restored navigation is missing")
				}
				if a.terminals["one"] != first || a.terminals["two"] != second || a.Active != "one" ||
					a.splitTrees["one"] != layout || layout.Percent != 60 || a.Query != "Edge" || a.Selected != "edge-1" {
					t.Fatal("navigation toggle changed terminal or vault context")
				}
				a.Section = SectionHosts
				tt.Frame()
				beforeSwap := firstPane()
				a.swapPane("one", domain.PaneRight)
				tt.Frame()
				if !nearPaneRect(firstPane(), beforeSwap) {
					t.Fatal("sidebar toggle made a subsequent pane swap jump")
				}
				tt.Advance(time.Second)
				tt.Frame()
				if firstPane().X <= beforeSwap.X {
					t.Fatal("pane swap did not move the terminal to the right")
				}
			})
		}
	}
}

// A connected emulator with no shell; capture its input to verify that the
// navigation shortcut is consumed and ordinary terminal keys still pass.
type sidebarInputConn struct {
	closed chan struct{}
	once   sync.Once
	mu     sync.Mutex
	sent   string
}

func (p *sidebarInputConn) Read([]byte) (int, error) { <-p.closed; return 0, io.EOF }
func (p *sidebarInputConn) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}
func (p *sidebarInputConn) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent += string(b)
	return len(b), nil
}
func (p *sidebarInputConn) text() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sent
}

func TestSidebarShortcutPreservesTerminalFocusAndInput(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		t.Run(platform, func(t *testing.T) {
			a := New()
			a.WindowOptions(platform)
			a.Sessions = []domain.Session{{ID: "one", Title: "Terminal", Local: true, Status: domain.SessionConnected}}
			a.Active = "one"
			conn := &sidebarInputConn{closed: make(chan struct{})}
			opts := a.terminalOptions("one")
			opts.Conn = conn
			term, err := terminal.New(opts)
			if err != nil {
				t.Fatal(err)
			}
			a.terminals["one"] = term
			t.Cleanup(a.CloseAll)
			tt := ui.NewTester(a.View, 1000, 680)
			tt.Type("a")
			waitTerminalExtension(t, a, func() bool { return strings.HasSuffix(conn.text(), "a") })
			shown := paneRect(t, tt, "Terminal")
			tt.Key(a.sidebarShortcutModifiers(), ui.KeyB)
			if !a.Settings.SidebarHidden {
				t.Fatal("shortcut did not hide navigation while the terminal has focus")
			}
			if hidden := paneRect(t, tt, "Terminal"); hidden.X >= shown.X || hidden.W <= shown.W {
				t.Fatal("shortcut did not expand the terminal pane on the first frame")
			}
			tt.Type("b")
			waitTerminalExtension(t, a, func() bool { return strings.HasSuffix(conn.text(), "b") })
			if !strings.HasSuffix(conn.text(), "ab") {
				t.Fatalf("shortcut reached the terminal or typing lost focus: %q", conn.text())
			}
			tt.KeyRepeat(a.sidebarShortcutModifiers(), ui.KeyB)
			if !a.Settings.SidebarHidden {
				t.Fatal("holding the shortcut repeatedly toggled navigation")
			}
			tt.Key(a.sidebarShortcutModifiers(), ui.KeyB)
			if a.Settings.SidebarHidden {
				t.Fatal("shortcut did not restore navigation")
			}
			if !nearPaneRect(paneRect(t, tt, "Terminal"), shown) {
				t.Fatal("shortcut did not restore the terminal pane bounds on the first frame")
			}
			tt.Type("c")
			tt.Key(ui.Ctrl, ui.KeyB)
			tt.Type("d")
			waitTerminalExtension(t, a, func() bool { return strings.HasSuffix(conn.text(), "d") })
			if !strings.HasSuffix(conn.text(), "abc\x02d") {
				t.Fatalf("toggle lost terminal focus or intercepted Ctrl+B: %q", conn.text())
			}
			if err := tt.Click("Hide sidebar"); err != nil {
				t.Fatal(err)
			}
			tt.Type("e")
			if err := tt.Click("Show sidebar"); err != nil {
				t.Fatal(err)
			}
			tt.Type("f")
			waitTerminalExtension(t, a, func() bool { return strings.HasSuffix(conn.text(), "f") })
			if !strings.HasSuffix(conn.text(), "abc\x02def") {
				t.Fatalf("clicking the sidebar button took terminal focus: %q", conn.text())
			}
			if a.terminals["one"] != term {
				t.Fatal("shortcut recreated the terminal")
			}
		})
	}
}

func TestSidebarPreferencePersistsAndCanRestoreAfterRelaunch(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	if err := a.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	a.Section = SectionSettings
	if err := a.ToggleSidebar(); err != nil {
		t.Fatal(err)
	}
	restarted := New()
	if err := restarted.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if !restarted.Settings.SidebarHidden || restarted.Section != SectionServices {
		t.Fatal("relaunch lost navigation visibility or did not open Services")
	}
	tt := ui.NewTester(restarted.View, 1000, 680)
	if err := tt.Click("Show sidebar"); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := s.Load()
	if err != nil || !found || loaded.Settings.SidebarHidden {
		t.Fatalf("restoring navigation was not saved: found=%v err=%v", found, err)
	}
}

func TestSidebarShortcutFromSearchAndSettingsInput(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	tt := ui.NewTester(a.View, 1000, 1000)
	if err := tt.Click("Search hosts"); err != nil {
		t.Fatal(err)
	}
	tt.Type("needle")
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyB)
	if !a.Settings.SidebarHidden || a.Query != "needle" {
		t.Fatal("shortcut from the search field lost the query or failed to hide navigation")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyB)
	if a.Settings.SidebarHidden || a.Query != "needle" {
		t.Fatal("search cannot be restored with its query intact")
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	// Bring the full field into view before clicking its center.
	tt.Scroll(900, 800, 0, 300)
	field, ok := tt.AccessByRole(ui.RoleTextField, "GitHub token")
	if !ok || field.Offscreen {
		t.Fatal("settings input is unavailable")
	}
	tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tt.Type("local")
	if a.Settings.SyncToken != "local" {
		t.Fatalf("settings input did not receive typing before the shortcut: %q", a.Settings.SyncToken)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyB)
	tt.Type("-only")
	if !a.Settings.SidebarHidden || a.Section != SectionSettings || a.Settings.SyncToken != "local-only" {
		t.Fatalf("shortcut changed page or focus: hidden=%v section=%s value=%q", a.Settings.SidebarHidden, a.Section, a.Settings.SyncToken)
	}
}

func TestSidebarToggleKeepsMonitorAndCurrentTarget(t *testing.T) {
	a := New()
	a.Sessions = []domain.Session{{ID: "one", Title: "Target", Status: domain.SessionConnected}}
	a.Active = "one"
	term := extensionTerminal(t, a, "one")
	stopped := false
	run := seedMonitorPane(a, "one", func() { stopped = true })
	t.Cleanup(a.CloseAll)
	tt := ui.NewTester(a.View, 1180, 760)
	for _, label := range []string{"Hide sidebar", "Show sidebar"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if !tt.HasText("System monitor") || !tt.HasText("production.internal") ||
			a.monitorRuns["one"] != run || stopped || a.Active != "one" || a.terminals["one"] != term {
			t.Fatal("navigation toggle interrupted monitoring or changed its target")
		}
	}
}

func TestSyncKeepsSidebarVisibilityOnThisDevice(t *testing.T) {
	for _, hidden := range []bool{true, false} {
		a := New()
		a.Settings.SidebarHidden = hidden
		portable := a.portableState()
		if portable.Settings.SidebarHidden {
			t.Fatal("sync contains this device's navigation visibility")
		}
		portable.Settings.SidebarHidden = !hidden
		a.applySyncedState(portable, time.Now())
		if a.Settings.SidebarHidden != hidden {
			t.Fatal("remote settings overwrote this device's navigation visibility")
		}
	}
}
