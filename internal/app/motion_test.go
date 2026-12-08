package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func TestNavigationPageMotionOnDesktopAndMobile(t *testing.T) {
	for _, platform := range []string{"desktop", "android"} {
		t.Run(platform, func(t *testing.T) {
			a := newTestApp()
			a.Section = SectionServices
			a.Settings.UIStyle = domain.UIStyleClassic
			width := 1120
			if platform == "android" {
				a.MobileWindowOptions(platform)
				width = 390
			}
			tt := ui.NewTester(a.View, width, 760)
			tt.Advance(navigationDuration)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			bounds := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s is missing", label)
				}
				return r
			}
			const action = "Import SSH config"
			nav := bounds("Hosts")
			click("Hosts")
			start := bounds(action)
			tt.Advance(navigationDuration / 3)
			middle := bounds(action)
			tt.Advance(navigationDuration)
			rest := bounds(action)
			if !(start.Y > middle.Y && middle.Y > rest.Y) || start.H != rest.H || start.W != rest.W {
				t.Fatalf("the incoming page did not settle without resizing: %+v → %+v → %+v", start, middle, rest)
			}
			if bounds("Hosts") != nav {
				t.Fatal("the page transition moved its navigation control")
			}
			click("Services")
			click("Hosts")
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			if bounds(action) != rest {
				t.Fatal("Reduce Motion did not settle the page immediately")
			}
			click("Services")
			click("Hosts")
			if bounds(action) != rest {
				t.Fatal("the page moved while Reduce Motion was enabled")
			}
		})
	}
}

func TestServiceDisclosureMotionAndSearch(t *testing.T) {
	a := New()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.serviceGroup(c, "example", "Saved hosts", a.serviceQuery != "", nil, func(c *ui.Context) {
				ui.Button(c, "Example host").Height(100)
			})
			ui.Button(c, "Next group")
		})
	}, 400, 400)
	y := func() float32 {
		t.Helper()
		r, ok := tt.Find("Next group")
		if !ok {
			t.Fatal("missing next group")
		}
		return r.Y
	}
	toggle := func() {
		t.Helper()
		if err := tt.Click("Saved hosts"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	opened := y()
	toggle()
	if _, ok := tt.Access("Example host"); ok {
		t.Fatal("closing content still appears in the accessibility tree")
	}
	tt.Advance(60 * time.Millisecond)
	intermediate := y()
	if intermediate >= opened || intermediate <= opened-100 {
		t.Fatalf("next group did not move gradually: open %v, closing %v", opened, intermediate)
	}
	toggle()
	tt.Advance(disclosureDuration)
	if y() != opened {
		t.Fatal("reversing a close did not return to the expanded position")
	}
	toggle()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	closed := y()
	if closed >= opened || tt.HasText("Example host") {
		t.Fatal("Reduce Motion did not finish the close immediately")
	}
	tt.SetPreferences(ui.Preferences{})
	a.serviceQuery = "example"
	tt.Frame()
	if y() != opened {
		t.Fatal("search should open a matching group immediately")
	}
	a.serviceQuery = ""
	tt.Frame()
	if y() != closed {
		t.Fatal("clearing search should restore the saved closed state immediately")
	}
}

func TestPortEditorReturnKeepsListPosition(t *testing.T) {
	a := New()
	a.Section = SectionPorts
	for i := range 30 {
		a.Ports = append(a.Ports, domain.PortForward{
			ID: fmt.Sprint(i), Label: fmt.Sprintf("Forward %02d", i), LocalPort: 8080,
			RemoteHost: "127.0.0.1", RemotePort: 3430,
		})
	}
	tt := ui.NewTester(a.View, 700, 480)
	scroll := a.connectionListScroll("Port Forwarding")
	scroll.Y = scroll.MaxY
	tt.Frame()
	previous := scroll.Y
	if previous == 0 {
		t.Fatal("forward list did not scroll")
	}
	card := a.Ports[len(a.Ports)-1]
	for _, label := range []string{card.Label, "Cancel"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Frame()
	if a.portEditor || scroll.Y != previous || a.editorReturn.id != "" {
		t.Fatalf("return did not restore and reveal the card: editing %v, scroll %v (was %v), pending %q",
			a.portEditor, scroll.Y, previous, a.editorReturn.id)
	}
	tt.Advance(editorHighlightDuration)
}

func TestGlassPressFeedbackKeepsHitTargetAndCanReverse(t *testing.T) {
	a := New()
	a.Settings.UIStyle = domain.UIStyleGlass
	clicks := 0
	tt := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.RGB(0, 0, 0))
		button := ui.ButtonBase(c).Label("Action").Size(40, 40)
		button.Children(func() {
			symbol := ui.Box(c).Size(20, 20).Background(ui.RGB(255, 255, 255))
			a.pressIconFeedback(c, button, symbol)
		})
		if button.Clicked() {
			clicks++
		}
	}, 80, 60)
	area := func() int {
		count := 0
		img := tt.Image()
		for y := 0; y < 40; y++ {
			for x := 0; x < 40; x++ {
				if img.RGBAAt(x, y).R > 128 {
					count++
				}
			}
		}
		return count
	}
	button, _ := tt.Find("Action")
	rest := area()
	x, y := button.X+button.W/2, button.Y+button.H/2
	tt.Press(x, y)
	tt.Advance(90 * time.Millisecond)
	pressed := area()
	if pressed >= rest {
		t.Fatal("press did not compress the symbol")
	}
	if got, _ := tt.Find("Action"); got != button {
		t.Fatal("press moved or resized the hit target")
	}
	// Cancel, then press again while the release is still moving.
	tt.Release(70, 50)
	tt.Advance(30 * time.Millisecond)
	tt.Frame()
	before := area()
	tt.Press(x, y)
	if area() != before {
		t.Fatal("reversing a press jumped to another pose")
	}
	tt.Advance(30 * time.Millisecond)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if area() != rest || tt.FramePending() {
		t.Fatal("Reduce Motion did not immediately settle the symbol")
	}
	tt.Release(x, y)
	if clicks != 1 {
		t.Fatalf("feedback changed click semantics: %d clicks", clicks)
	}
	tt.SetPreferences(ui.Preferences{})
	tt.Advance(time.Second)
	if area() != rest || tt.FramePending() {
		t.Fatal("released symbol did not come to rest")
	}
}

func TestPanelIntroIsFiniteAndDoesNotReplayOnUpdates(t *testing.T) {
	for _, tc := range []struct {
		name    string
		style   domain.UIStyle
		reduced bool
		instant bool
	}{
		{"glass", domain.UIStyleGlass, false, false},
		{"classic", domain.UIStyleClassic, false, false},
		{"reduced", domain.UIStyleGlass, true, false},
		{"instant", domain.UIStyleGlass, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			a.Settings.UIStyle = tc.style
			shown, text := false, "Panel"
			tt := ui.NewTesterWith(func(c *ui.Context) {
				c.Root().Background(ui.RGB(0, 0, 0))
				if tc.instant {
					c.DisableAnimations()
				}
				ui.Column(c).Fill().Children(func() {
					if shown {
						panel := ui.Column(c.Key("panel")).Size(160, 80).Background(ui.RGB(255, 255, 255))
						a.panelIntro(c, panel)
						panel.Children(func() { ui.Text(c, text) })
					}
				})
			}, 200, 100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.reduced}})
			sample := func() uint8 {
				t.Helper()
				p := tt.Image().RGBAAt(150, 70)
				if p.A != 255 {
					t.Fatal("panel fade exposed a transparent backing")
				}
				return p.R
			}
			shown = true
			tt.Frame()
			start := sample()
			animated := tc.style == domain.UIStyleGlass && !tc.reduced && !tc.instant
			if !animated {
				if start != 255 || tt.FramePending() {
					t.Fatal("static panel did not appear immediately")
				}
				return
			}
			if start == 0 || start == 255 || !tt.FramePending() {
				t.Fatalf("panel intro did not begin visibly: %d", start)
			}
			rect, _ := tt.Find(text)
			tt.Advance(80 * time.Millisecond)
			tt.Frame()
			middle := sample()
			if middle <= start || middle >= 255 {
				t.Fatalf("fade did not advance: start=%d middle=%d", start, middle)
			}
			if got, _ := tt.Find(text); got != rect {
				t.Fatal("fade moved or resized panel content")
			}
			text = "Updated metrics"
			tt.Frame()
			if sample() != middle {
				t.Fatal("content update replayed the intro")
			}
			tt.Advance(100 * time.Millisecond)
			if sample() != 255 || tt.FramePending() {
				t.Fatal("intro did not settle")
			}
			shown = false
			tt.Frame()
			if sample() != 0 || tt.HasText(text) || tt.FramePending() {
				t.Fatal("closed panel retained an exit copy")
			}
			shown = true
			tt.Frame()
			if sample() == 255 {
				t.Fatal("reopened panel did not introduce itself")
			}
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			if sample() != 255 || tt.FramePending() {
				t.Fatal("Reduce Motion left the intro running")
			}
			tt.SetPreferences(ui.Preferences{})
			if sample() != 255 || tt.FramePending() {
				t.Fatal("restoring motion replayed a finished intro")
			}
		})
	}
}

func TestGlassPanelsCanDismissDuringIntro(t *testing.T) {
	for _, kind := range []string{"monitor", "markdown"} {
		t.Run(kind, func(t *testing.T) {
			a := terminalOutputApp(t)
			a.Settings.UIStyle = domain.UIStyleGlass
			term := extensionTerminal(t, a, "one")
			label := ""
			stopped := false
			switch kind {
			case "monitor":
				seedMonitorPane(a, "one", func() { stopped = true })
				label = "Close monitor"
			case "markdown":
				if err := a.PreviewMarkdownText("one", "README.md", markdownFixture); err != nil {
					t.Fatal(err)
				}
				label = "Close preview"
			}
			tt := ui.NewTester(a.View, 1180, 760)
			tt.Advance(40 * time.Millisecond)
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find(label); ok {
				t.Fatal("dismissed panel still takes input")
			}
			if a.terminals["one"] != term || a.Active != "one" {
				t.Fatal("panel animation replaced or switched the terminal")
			}
			if kind == "monitor" && (!stopped || a.monitorRuns["one"] != nil) {
				t.Fatal("intro delayed monitor cancellation")
			}
			tt.Advance(time.Second)
			if _, ok := tt.Find(label); ok {
				t.Fatal("intro resurrected the dismissed panel")
			}
		})
	}
}

func TestSSHReconnectOverlayKeepsTerminalBounds(t *testing.T) {
	a := New()
	a.Settings.Language = domain.LanguageEnglish
	tab := domain.Session{ID: "test", Status: domain.SessionConnected}
	session := &sshSession{}
	a.sshSessions[tab.ID] = session
	tt := ui.NewTester(func(c *ui.Context) {
		terminalViewport(c, func() {
			ui.ButtonBase(c.Key("terminal")).Fill().Label("Test terminal")
			a.sshReconnectStatus(c, tab)
		})
	}, 600, 400)
	bounds, ok := tt.Find("Test terminal")
	if !ok {
		t.Fatal("terminal is missing")
	}
	tab.Status = domain.SessionReconnecting
	session.dial = &sshDial{cancel: func() {}}
	session.retryAttempt, session.retryLimit = 2, 5
	session.retryAt = tt.Now().Add(1500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("SSH retry 2/5 in 2 s") {
		t.Fatal("retry timing is missing")
	}
	tt.Advance(600 * time.Millisecond)
	if !tt.HasText("SSH retry 2/5 in 1 s") {
		t.Fatal("retry countdown did not advance")
	}
	if err := tt.Click("Cancel reconnection"); err != nil || session.dial != nil {
		t.Fatalf("the overlay blocked cancel: %v", err)
	}
	tab.Status = domain.SessionConnected
	session.restoredAt = tt.Now()
	tt.Frame()
	if !tt.HasText("SSH connection restored") {
		t.Fatal("reconnection success is missing")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(650 * time.Millisecond)
	if tt.HasText("SSH connection restored") {
		t.Fatal("reconnection success did not dismiss")
	}
	if after, _ := tt.Find("Test terminal"); after != bounds {
		t.Fatalf("the reconnect overlay resized the terminal: %v -> %v", bounds, after)
	}
}

func TestSidebarHighlightsSlideBetweenSections(t *testing.T) {
	a := newTestApp()
	a.Section = SectionServices
	a.Settings.UIStyle = domain.UIStyleClassic
	tt := ui.NewTester(a.View, 1120, 800)
	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	first, last := find("Services"), find("VNC")
	untouched := find("Port Forwarding")
	marker := func() float32 {
		t.Helper()
		pixels := tt.Image()
		x := int(first.X + first.W - 24)
		base := pixels.RGBAAt(x, int(untouched.Y+untouched.H/2))
		top, bottom := -1, -1
		for y := int(first.Y); y < int(last.Y+last.H); y++ {
			if pixels.RGBAAt(x, y) != base {
				if top < 0 {
					top = y
				}
				bottom = y
			}
		}
		if top < 0 {
			t.Fatal("no selected background was drawn")
		}
		return float32(top+bottom) / 2
	}
	start := marker()
	clickWorkspaceNavigation(t, tt, a, "VNC")
	tt.Move(650, 30)
	if a.Section != SectionVNC || find("VNC") != last {
		t.Fatal("the page should switch immediately and preserve the button bounds")
	}
	tt.Advance(navigationDuration / 3)
	tt.Frame()
	middle := marker()
	if middle <= start || middle >= last.Y+last.H/2-1 {
		t.Fatalf("selected background did not slide: start=%v middle=%v destination=%+v", start, middle, last)
	}
	clickWorkspaceNavigation(t, tt, a, "Services")
	tt.Move(650, 30)
	if at := marker(); at < middle-1 || at > middle+1 {
		t.Fatalf("reversing the slide jumped from %v to %v", middle, at)
	}
	tt.Advance(navigationDuration)
	if got := marker(); got < start-1 || got > start+1 {
		t.Fatalf("selection did not return to Services: %v, want %v", got, start)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	clickWorkspaceNavigation(t, tt, a, "VNC")
	tt.Move(650, 30)
	atClick := marker()
	tt.Advance(navigationDuration)
	if a.Section != SectionVNC || atClick < last.Y || atClick >= last.Y+last.H || marker() != atClick {
		t.Fatal("Reduce Motion did not move the selection directly to VNC")
	}
}
