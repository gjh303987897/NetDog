package app

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func chooseTabMenuItem(t *testing.T, tester *ui.Tester, tab, item string) {
	t.Helper()
	if err := tester.RightClick(tab); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem(item); err != nil {
		t.Fatal(err)
	}
}

func TestWindowTitleBarOptions(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			app := New()
			opts := app.WindowOptions(platform)
			want := mygo.TitleBarHidden
			if platform == "darwin" {
				want = mygo.TitleBarHiddenInset
			}
			if opts.TitleBarStyle != want || opts.Frameless || opts.HideWindowButtons {
				t.Fatalf("style=%q frameless=%v hideButtons=%v", opts.TitleBarStyle, opts.Frameless, opts.HideWindowButtons)
			}
			if opts.TitleBarHeight != integratedTitleBarHeight || opts.Content == nil {
				t.Fatal("custom title bar configuration is missing")
			}
			if opts.Vibrancy != mygo.VibrancyNone {
				t.Fatal("auto mode enabled a system material without a supported system")
			}
			tt := ui.NewTester(app.View, 1180, 760)
			if _, ok := tt.Find("Window title bar"); !ok {
				t.Fatal("custom title bar is missing from the default shell")
			}
		})
	}
}

func TestLegacyTitleBarPreferenceCannotRestoreSystemTitleBar(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows"} {
		for _, mode := range []string{"", "auto", "system", "integrated", "unknown"} {
			t.Run(platform+"/"+mode, func(t *testing.T) {
				s, err := store.Open(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				legacy := `{"version":3,"settings":{"titleBarMode":"` + mode + `","themeMode":"dark"}}`
				if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
					t.Fatal(err)
				}
				loaded, found, err := s.Load()
				if err != nil || !found {
					t.Fatalf("legacy vault: found=%v err=%v", found, err)
				}
				app := New()
				app.Settings = loaded.Settings
				opts := app.WindowOptions(platform)
				if opts.TitleBarStyle != mygo.TitleBarHidden && opts.TitleBarStyle != mygo.TitleBarHiddenInset {
					t.Fatal("legacy preference restored the system title bar")
				}
				if err := app.AttachStore(s); err != nil {
					t.Fatal(err)
				}
				tt := ui.NewTester(app.View, 1180, 760)
				if err := tt.Click("Settings"); err != nil {
					t.Fatal(err)
				}
				if _, ok := tt.Find("Window title bar"); !ok {
					t.Fatal("custom title bar disappeared after loading settings")
				}
				if _, ok := tt.Find("Title bar style"); ok || tt.HasText("Restart NetDog to apply the title bar style.") {
					t.Fatal("settings still offer a title bar style choice")
				}
				if !tt.HasText("Application behavior is stored in the native vault file.") || app.Settings.ThemeMode != domain.ThemeDark {
					t.Fatal("other settings were not preserved")
				}
			})
		}
	}
}

func TestIntegratedTitleBarInsetsAndInteractions(t *testing.T) {
	for _, tc := range []struct {
		name, platform string
		side           titleBarSide
		bar            ui.TitleBar
		width, height  int
		scale, zoom    float32
	}{
		{"macOS", "darwin", titleBarSideLeft, ui.TitleBar{Height: 38, Left: 80, Bottom: 38}, 1180, 760, 1, 1},
		{"Windows at 150%", "windows", titleBarSideRight, ui.TitleBar{Height: 44, Right: 138, Bottom: 44}, 860, 560, 1.5, 1},
		{"Linux left buttons", "linux", titleBarSideLeft, ui.TitleBar{Height: 48, Left: 120, Bottom: 48}, 860, 560, 1, 1},
		{"Linux right buttons", "linux", titleBarSideRight, ui.TitleBar{Height: 48, Right: 120, Bottom: 48}, 860, 560, 1, 1},
		{"Linux both sides at 200%", "linux", titleBarSideRight, ui.TitleBar{Height: 48, Left: 40, Right: 120, Bottom: 48}, 1180, 760, 2, 1.25},
		{"macOS fullscreen", "darwin", titleBarSideLeft, ui.TitleBar{}, 860, 560, 1, 1},
		{"Windows fullscreen", "windows", titleBarSideRight, ui.TitleBar{}, 860, 560, 1, 1},
	} {
		for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
			t.Run(tc.name+"/"+string(style), func(t *testing.T) {
				app := New()
				app.Settings.UIStyle = style
				app.WindowOptions(tc.platform)
				app.Sessions = []domain.Session{
					{ID: "a", Title: "First terminal", Status: domain.SessionConnecting},
					{ID: "b", Title: "Second terminal", Status: domain.SessionConnecting},
				}
				app.Active = "a"
				tt := ui.NewTester(app.View, tc.width, tc.height)
				tt.SetScale(tc.scale)
				tt.SetZoom(tc.zoom)
				tt.SetTitleBar(tc.bar)
				tt.Frame()
				// Tester.Find returns window coordinates even when content is zoomed.
				width := float32(tc.width)
				for _, label := range []string{"Application title", "Session tabs", "New local terminal", "Drag window", "Hide sidebar"} {
					r, ok := tt.Find(label)
					if !ok || r.W <= 0 || r.X < tc.bar.Left || r.X+r.W > width-tc.bar.Right {
						t.Fatalf("%s overlaps the native buttons: %+v (width=%v insets=%+v)", label, r, width, tc.bar)
					}
				}
				assertTitleBarEdges(t, tt, tc.platform, tc.side, tc.bar, width, tc.zoom, true)
				top, _ := tt.Find("Search hosts")
				header, _ := tt.Find("Window title bar")
				if top.Y < header.Y+header.H || header.H < max(tc.bar.Height, tc.bar.Bottom) {
					t.Fatalf("sidebar overlaps title bar: %+v", top)
				}
				clickWorkspaceNavigation(t, tt, app, "Settings")
				if !tt.HasText("Application behavior is stored in the native vault file.") {
					t.Fatal("management page is hidden by the terminal")
				}
				if err := tt.Click("Second terminal"); err != nil {
					t.Fatal(err)
				}
				if app.Section != SectionHosts || app.Active != "b" {
					t.Fatal("title bar tab did not return to the terminal")
				}
				if err := tt.Click("Close First terminal"); err != nil {
					t.Fatal(err)
				}
				if len(app.Sessions) != 1 || app.Active != "b" {
					t.Fatal("close button did not preserve the active tab")
				}
				clickWorkspaceNavigation(t, tt, app, "Settings")
				defer app.CloseAll()
				if err := tt.Click("New local terminal"); err != nil {
					t.Fatal(err)
				}
				if len(app.Sessions) != 2 || app.Section != SectionHosts || app.Active == "b" {
					t.Fatal("title bar new-terminal button did not create a terminal")
				}
				// Native insets disappear in fullscreen, and return on exit.
				tt.SetTitleBar(ui.TitleBar{})
				tt.Frame()
				assertTitleBarEdges(t, tt, tc.platform, tc.side, ui.TitleBar{}, width, tc.zoom, true)
				tt.SetTitleBar(tc.bar)
				tt.SetSize(1180, 760)
				tt.Frame()
				assertTitleBarEdges(t, tt, tc.platform, tc.side, tc.bar, 1180, tc.zoom, true)
			})
		}
	}
}

func TestDesktopSurfaceJoinsHeaderToServicesAndTerminal(t *testing.T) {
	for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%v", style, dark), func(t *testing.T) {
				app := New()
				app.Settings.UIStyle = style
				app.WindowOptions("darwin")
				app.Sessions = []domain.Session{{ID: "local", Title: "Local shell", Local: true, Status: domain.SessionConnected}}
				term := extensionTerminal(t, app, "local")
				app.Section = SectionServices
				tt := ui.NewTesterWith(app.View, 1000, 680, ui.TesterOptions{
					Dark: dark, Preferences: ui.Preferences{ReduceMotion: true},
				})
				tt.SetTitleBar(ui.TitleBar{Height: 32, Left: 68, Bottom: 22})
				checkSurface := func() {
					t.Helper()
					drag, _ := tt.Find("Drag window")
					pixels := tt.Image()
					header := pixels.RGBAAt(int(drag.X+drag.W/2), int(drag.Y+drag.H/2))
					if body := pixels.RGBAAt(910, 620); body != header || body.A != 255 {
						t.Fatalf("the title bar and content have separate backgrounds: header=%v body=%v", header, body)
					}
					if pixels.RGBAAt(0, 0) == header || pixels.RGBAAt(999, 0) == header {
						t.Fatal("the shared surface should have rounded top corners")
					}
				}
				checkSurface()
				if err := tt.Click("Local shell"); err != nil {
					t.Fatal(err)
				}
				checkSurface()
				if app.Section != SectionHosts || app.Active != "local" || app.terminals["local"] != term {
					t.Fatal("switching to the terminal lost the live session")
				}
			})
		}
	}
}

func TestIntegratedTitleBarOverflow(t *testing.T) {
	app := New()
	app.WindowOptions("windows")
	for i := range 20 {
		app.Sessions = append(app.Sessions, domain.Session{
			ID: fmt.Sprint(i), Title: fmt.Sprintf("Terminal %02d with a long title", i), Status: domain.SessionConnecting,
		})
	}
	app.Active = "0"
	tt := ui.NewTester(app.View, 860, 560)
	tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138})
	tt.Frame()
	tabs, _ := tt.Find("Session tabs")
	drag, ok := tt.Find("Drag window")
	add, _ := tt.Find("New local terminal")
	if !ok || drag.W < 64 || add.X+add.W > tabs.X || tabs.X+tabs.W > drag.X {
		t.Fatalf("overflow covers controls or the drag region: tabs=%+v add=%+v drag=%+v", tabs, add, drag)
	}
	assertTitleBarEdges(t, tt, "windows", titleBarSideRight, ui.TitleBar{Right: 138}, 860, 1, true)
	first, _ := tt.Find("Terminal 00 with a long title")
	tt.Scroll(tabs.X+tabs.W/2, tabs.Y+tabs.H/2, 10000, 0)
	last, _ := tt.Find("Terminal 19 with a long title")
	if last.X < tabs.X || last.X+last.W > tabs.X+tabs.W {
		t.Fatalf("cannot reach the last tab by scrolling: %+v viewport=%+v first=%+v", last, tabs, first)
	}
	if err := tt.Click("Terminal 19 with a long title"); err != nil {
		t.Fatal(err)
	}
	if app.Active != "19" {
		t.Fatal("overflowed tab is not interactive")
	}
	// A keyboard/menu selection reveals a tab at the other end automatically.
	app.SelectSession("0")
	tt.Frame()
	tt.Frame()
	first, _ = tt.Find("Terminal 00 with a long title")
	if first.X < tabs.X || first.X+first.W > tabs.X+tabs.W {
		t.Fatalf("selected tab was not revealed: %+v viewport=%+v", first, tabs)
	}
}

func TestTitleBarSelectionSlidesBetweenTabs(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	a.Settings.UIStyle = domain.UIStyleClassic
	a.Settings.ThemeMode = domain.ThemeLight
	a.Sessions = []domain.Session{
		{ID: "a", Title: "First", Status: domain.SessionConnecting},
		{ID: "b", Title: "A wider second tab", Status: domain.SessionConnecting},
	}
	a.Active = "a"
	tt := ui.NewTester(a.View, 960, 600)
	first, foundFirst := tt.Find("First")
	second, foundSecond := tt.Find("A wider second tab")
	if !foundFirst || !foundSecond {
		t.Fatal("session tabs are missing")
	}
	marker := func() (left, right int) {
		img, fill := tt.Image(), a.theme.Surface
		left, right = -1, -1
		for x := int(first.X); x < int(second.X+second.W); x++ {
			p := img.RGBAAt(x, int(first.Y+4))
			if p.R == fill.R && p.G == fill.G && p.B == fill.B && p.A == fill.A {
				if left < 0 {
					left = x
				}
				right = x
			}
		}
		return left, right
	}
	startLeft, startRight := marker()
	if startLeft < 0 || startRight > int(second.X) {
		t.Fatalf("selection did not start on the first tab: %d to %d", startLeft, startRight)
	}
	if err := tt.Click("A wider second tab"); err != nil {
		t.Fatal(err)
	}
	if a.Active != "b" {
		t.Fatal("the tab did not activate immediately")
	}
	if got, _ := marker(); got != startLeft {
		t.Fatalf("the selection jumped to its destination: x=%d, want %d", got, startLeft)
	}
	tt.Advance(sessionTabSlide / 2)
	midLeft, midRight := marker()
	if midLeft <= startLeft || midLeft >= int(second.X) || midRight-midLeft <= startRight-startLeft {
		t.Fatalf("the selection did not move and widen: start=%d to %d, mid=%d to %d", startLeft, startRight, midLeft, midRight)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if endLeft, _ := marker(); math.Abs(float64(endLeft)-float64(second.X+1)) > 2 {
		t.Fatalf("Reduce Motion did not settle the selection on the second tab: x=%d, tab=%+v", endLeft, second)
	}
	if got, _ := tt.Find("First"); got != first {
		t.Fatalf("the switch moved the tab button: before=%+v after=%+v", first, got)
	}
	a.SelectSession("a")
	tt.Frame()
	if got, _ := marker(); got != startLeft {
		t.Fatalf("Reduce Motion animated the return to the first tab: x=%d, want %d", got, startLeft)
	}
}

func TestTitleBarCloseReflowsRemainingTabs(t *testing.T) {
	app := New()
	app.WindowOptions("darwin")
	app.Sessions = []domain.Session{
		{ID: "a", Title: "First shell", Status: domain.SessionConnecting},
		{ID: "b", Title: "Second shell", Status: domain.SessionConnecting},
		{ID: "c", Title: "Third shell", Status: domain.SessionConnecting},
	}
	app.Active = "a"
	tt := ui.NewTester(app.View, 980, 600)
	first, _ := tt.Find("First shell")
	second, _ := tt.Find("Second shell")
	third, _ := tt.Find("Third shell")
	if err := tt.Click("Close First shell"); err != nil {
		t.Fatal(err)
	}
	if app.Active != "b" || len(app.Sessions) != 2 || tt.HasText("First shell") {
		t.Fatal("closing the tab did not immediately remove it and select its neighbor")
	}
	if start, _ := tt.Find("Second shell"); start.X != second.X {
		t.Fatalf("the second tab jumped at the start: before=%v after=%v", second.X, start.X)
	}
	tt.Advance(sessionTabReflow / 2)
	tt.Frame()
	mid, _ := tt.Find("Second shell")
	if mid.X <= first.X || mid.X >= second.X {
		t.Fatalf("the second tab did not slide into the vacated space: x=%v, want between %v and %v", mid.X, first.X, second.X)
	}
	if err := tt.Click("Close Second shell"); err != nil {
		t.Fatal(err)
	}
	if app.Active != "c" || len(app.Sessions) != 1 {
		t.Fatalf("the second close action failed during reflow: active=%q tabs=%d", app.Active, len(app.Sessions))
	}
	if start, _ := tt.Find("Third shell"); start.X <= first.X || start.X >= third.X {
		t.Fatalf("another close did not continue from the current position: x=%v", start.X)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if end, _ := tt.Find("Third shell"); end.X != first.X {
		t.Fatalf("Reduce Motion did not settle reflow: x=%v, want %v", end.X, first.X)
	}
}

func TestTitleBarNewTabFadesInPlace(t *testing.T) {
	app := New()
	app.WindowOptions("darwin")
	tt := ui.NewTester(app.View, 980, 600)
	app.Sessions = []domain.Session{{ID: "a", Title: "New shell", Status: domain.SessionConnecting}}
	app.Active = "a"
	tt.Frame()
	start, ok := tt.Find("New shell")
	if !ok {
		t.Fatal("the first tab is unavailable during its entrance")
	}
	image := tt.Image()
	x, y := int(start.X+13), int(start.Y+6)
	first := image.RGBAAt(x, y)
	tt.Advance(sessionTabReflow / 2)
	mid := tt.Image().RGBAAt(x, y)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	end := tt.Image().RGBAAt(x, y)
	if first == mid || mid == end {
		t.Fatalf("the first tab did not fade in and then settle: first=%v mid=%v end=%v", first, mid, end)
	}
	if r, _ := tt.Find("New shell"); r != start {
		t.Fatalf("the entrance changed the tab's position: before=%+v after=%+v", start, r)
	}
}

func TestTitleBarOverflowHintsFollowScrollAndResize(t *testing.T) {
	app := New()
	app.WindowOptions("linux")
	app.Settings.UIStyle = domain.UIStyleClassic
	for i := range 6 {
		app.Sessions = append(app.Sessions, domain.Session{ID: fmt.Sprint(i), Title: fmt.Sprintf("Terminal %d with a long title", i)})
	}
	app.Active = ""
	app.Section = SectionServices
	tt := ui.NewTesterWith(app.View, 860, 480, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tabs, _ := tt.Find("Session tabs")
	tt.Scroll(tabs.X+tabs.W/2, tabs.Y+tabs.H/2, app.sessionTabScroll.MaxX/2, 0)
	tt.Frame()
	// Both edges should blend toward the strip's backing color.
	before := tt.Image()
	bg := app.theme.Background
	if app.sessionTabScroll.X <= 0 || app.sessionTabScroll.X >= app.sessionTabScroll.MaxX {
		t.Fatal("the strip did not scroll to the middle")
	}
	distance := func(x float32) int {
		pixel := before.RGBAAt(int(x), int(tabs.Y+5))
		return abs(int(pixel.R)-int(bg.R)) + abs(int(pixel.G)-int(bg.G)) + abs(int(pixel.B)-int(bg.B))
	}
	if distance(tabs.X+6) >= distance(tabs.X+16) || distance(tabs.X+tabs.W-6) >= distance(tabs.X+tabs.W-16) {
		t.Fatal("the scrolled strip does not fade toward both outer edges")
	}
	tt.SetSize(2200, 480)
	tt.Frame()
	if app.sessionTabScroll.X != 0 || app.sessionTabScroll.MaxX != 0 {
		t.Fatal("resizing the strip did not remove its horizontal overflow")
	}
	tabs, _ = tt.Find("Session tabs")
	after := tt.Image()
	if after.RGBAAt(int(tabs.X+tabs.W-6), int(tabs.Y+9)) != after.RGBAAt(int(tabs.X+tabs.W-19), int(tabs.Y+9)) {
		t.Fatal("the right edge still fades after all tabs fit")
	}
}

func TestTitleBarSessionStatusFollowsConnection(t *testing.T) {
	for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
		t.Run(string(style), func(t *testing.T) {
			a := New()
			a.Settings.UIStyle = style
			a.Settings.Language = domain.LanguageChinese
			a.Settings.ThemeMode = domain.ThemeLight
			if style == domain.UIStyleGlass {
				a.Settings.ThemeMode = domain.ThemeDark
			}
			a.WindowOptions("windows")
			const id = "remote"
			const title = "Production server with a long name that must be truncated within the terminal tab"
			a.Sessions = []domain.Session{{ID: id, Title: title, Status: domain.SessionConnecting}}
			a.Active = id
			tt := ui.NewTester(a.View, 860, 560)
			tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138})
			colors, _ := a.appearance(a.Dark)

			checkStatus := func(label string, want ui.Color) {
				t.Helper()
				tt.Frame()
				tab, ok := tt.Access(title)
				if !ok || tab.Description != label {
					t.Fatalf("tab status = %q, want %q", tab.Description, label)
				}
				closeButton, ok := tt.Find(a.T("Close %s", title))
				if !ok {
					t.Fatal("tab close button is missing")
				}
				img := tt.Image()
				y := int(closeButton.Y + closeButton.H/2)
				edge := int(closeButton.X)
				for x := edge - 20; x < edge; x++ {
					if px := img.RGBAAt(x, y); px.R == want.R && px.G == want.G && px.B == want.B && px.A == want.A {
						return
					}
				}
				t.Fatalf("status %q has no visible dot before the close button", label)
			}

			checkStatus("正在连接", colors.TextMuted)
			a.setSessionError(id, "SSH connection timed out.")
			checkStatus("失败", colors.Danger)
			a.setSessionStatus(id, domain.SessionReconnecting)
			checkStatus("正在重连", colors.TextMuted)
			a.setSessionStatus(id, domain.SessionConnected)
			checkStatus("已连接", colors.Success)
			a.setSessionClosed(id, 12)
			checkStatus("已退出，代码 12", colors.Danger)
			a.setSessionClosed(id, 0)
			checkStatus("已退出，代码 0", colors.TextMuted)
		})
	}
}

func TestTitleBarRenameUsesTheClickedTab(t *testing.T) {
	a := New()
	a.Settings.Language = domain.LanguageChinese
	a.Sessions = []domain.Session{
		{ID: "one", Title: "First"},
		{ID: "two", Title: "构建终端"},
	}
	a.Active = "one"
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	tt := ui.NewTester(a.View, 900, 560)
	openRename := func() {
		t.Helper()
		chooseTabMenuItem(t, tt, "构建终端", "重命名标签页…")
		field, ok := tt.AccessByRole(ui.RoleTextField, "标签页名称")
		if !ok || field.Value != "构建终端" || !tt.Focused("标签页名称") {
			t.Fatalf("rename field did not start focused with the current name: %+v", field)
		}
	}
	openRename()
	tt.Type("取消编辑")
	tt.Key(0, ui.KeyEscape)
	if _, open := tt.Find("标签页名称"); open || a.Sessions[1].TabTitle() != "构建终端" {
		t.Fatal("Escape did not discard the new name")
	}

	openRename()
	tt.Type("   ")
	save, ok := tt.Access("保存")
	if !ok || !save.Disabled {
		t.Fatal("the dialog accepts a whitespace-only name")
	}
	tt.Key(0, ui.KeyEnter)
	if _, open := tt.Find("标签页名称"); !open {
		t.Fatal("Enter submitted a blank name")
	}
	tt.Type(" 发布窗口 ")
	tt.Key(0, ui.KeyEnter)
	if _, open := tt.Find("标签页名称"); open || a.Active != "one" || a.Sessions[1].TabTitle() != "发布窗口" {
		t.Fatal("saving did not rename just the clicked tab")
	}

	a.renameSession("two", "Shell updated its title")
	tt.Frame()
	if _, ok := tt.Find("发布窗口"); !ok {
		t.Fatal("a terminal title update hid the custom name")
	}
	if _, ok := tt.Find(a.T("Close %s", "发布窗口")); !ok {
		t.Fatal("the close button label did not follow the custom name")
	}
	saved, found, err := s.Load()
	if err != nil || !found || len(saved.OpenTabs) != 2 || saved.OpenTabs[1].CustomTitle != "发布窗口" {
		t.Fatalf("custom name was not saved with its tab: %v", err)
	}
}

func TestTitleBarBlankSpaceRemainsAWindowDragHandle(t *testing.T) {
	for _, tc := range []struct {
		platform string
		bar      ui.TitleBar
	}{
		{"darwin", ui.TitleBar{Height: 38, Left: 80, Bottom: 38}},
		{"windows", ui.TitleBar{Height: 44, Right: 138}},
		{"linux", ui.TitleBar{Height: 48, Left: 120}},
		{"linux", ui.TitleBar{Height: 48, Right: 120}},
	} {
		for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
			t.Run(fmt.Sprintf("%s/%s/left=%v", tc.platform, style, tc.bar.Left), func(t *testing.T) {
				app := New()
				app.Settings.UIStyle = style
				app.WindowOptions(tc.platform)
				app.Sessions = []domain.Session{{ID: "a", Title: "Terminal", Status: domain.SessionConnecting}}
				app.Active = "a"
				doubles := 0
				tt := ui.NewTester(func(c *ui.Context) {
					ui.Column(c).Fill().Children(func() {
						// WindowDoubleClicked observes the same DragWindow input
						// path as moving/maximizing the real native window.
						if app.integratedHeader(c).WindowDoubleClicked() {
							doubles++
						}
					})
				}, 1180, 760)
				tt.SetTitleBar(tc.bar)
				tt.Frame()
				tabs, _ := tt.Find("Session tabs")
				tab, _ := tt.Find("Terminal")
				x, y := tabs.X+tabs.W*0.75, tabs.Y+tabs.H/2
				if x <= tab.X+tab.W || x >= tabs.X+tabs.W {
					t.Fatalf("expected blank space inside the tab strip: tab=%+v strip=%+v", tab, tabs)
				}
				tt.ClickAt(x, y)
				tt.ClickAt(x, y)
				if doubles != 1 {
					t.Fatalf("blank title bar space did not use the native window drag/double-click path: %d", doubles)
				}
				if app.Active != "a" || len(app.Sessions) != 1 {
					t.Fatal("dragging blank space changed the terminal")
				}
				tt.Advance(time.Second)
				for range 2 {
					if err := tt.Click("Terminal"); err != nil {
						t.Fatal(err)
					}
				}
				if doubles != 1 {
					t.Fatal("terminal tab clicks were intercepted by window dragging")
				}
			})
		}
	}
}

func TestTitleBarOverflowScrollingInputs(t *testing.T) {
	for _, tc := range []struct {
		platform string
		bar      ui.TitleBar
	}{
		{"darwin", ui.TitleBar{Height: 38, Left: 80, Bottom: 38}},
		{"windows", ui.TitleBar{Height: 44, Right: 138}},
		{"linux", ui.TitleBar{Height: 48, Left: 120}},
	} {
		for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
			t.Run(tc.platform+"/"+string(style), func(t *testing.T) {
				app := New()
				app.Settings.UIStyle = style
				app.WindowOptions(tc.platform)
				for i := range 20 {
					app.Sessions = append(app.Sessions, domain.Session{
						ID: fmt.Sprint(i), Title: fmt.Sprintf("Terminal %02d with a long title", i), Status: domain.SessionConnecting,
					})
				}
				app.Active = "0"
				tt := ui.NewTester(app.View, 860, 560)
				tt.SetTitleBar(tc.bar)
				tt.Frame()
				tabs, _ := tt.Find("Session tabs")
				x, y := tabs.X+tabs.W/2, tabs.Y+tabs.H/2
				assertVisible := func(index int) {
					t.Helper()
					r, ok := tt.Find(fmt.Sprintf("Terminal %02d with a long title", index))
					if !ok || r.X < tabs.X || r.X+r.W > tabs.X+tabs.W {
						t.Fatalf("tab %d is not visible: tab=%+v strip=%+v", index, r, tabs)
					}
					if app.Active != "0" {
						t.Fatal("scrolling changed the active terminal")
					}
				}
				// A normal vertical mouse wheel must scroll the strip both ways.
				tt.Wheel(x, y, 0, 10000)
				tt.Advance(time.Second)
				assertVisible(19)
				tt.Wheel(x, y, 0, -10000)
				tt.Advance(time.Second)
				assertVisible(0)
				// Precise vertical and horizontal touchpad gestures also work.
				tt.Scroll(x, y, 0, 10000)
				assertVisible(19)
				tt.Scroll(x, y, -10000, 0)
				assertVisible(0)
				// Shift+wheel keeps the toolkit's normal horizontal behavior.
				tt.HoldModifiers(ui.Shift)
				tt.Wheel(x, y, 0, 10000)
				tt.Advance(time.Second)
				tt.HoldModifiers(0)
				assertVisible(19)
				// Redrawing must not snap back to the still-active first tab.
				tt.Frame()
				assertVisible(19)
				tt.Scroll(x, y, -10000, 0)
				assertVisible(0)
				// The scrollbar is another pointer-accessible way to reach tabs.
				y = tabs.Y + tabs.H - 4
				tt.Move(tabs.X+12, y)
				tt.Press(tabs.X+12, y)
				tt.Move(tabs.X+tabs.W-4, y)
				tt.Release(tabs.X+tabs.W-4, y)
				assertVisible(19)
			})
		}
	}
}

func assertTitleBarEdges(t *testing.T, tt *ui.Tester, platform string, side titleBarSide, bar ui.TitleBar, width, zoom float32, hasTabs bool) {
	t.Helper()
	find := func(label string) ui.Rect {
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing title bar element %q: %+v", label, r)
		}
		return r
	}
	title, name := find("Application title"), find("NetDog")
	add, drag := find("New local terminal"), find("Drag window")
	sidebar, ok := tt.Find("Hide sidebar")
	if !ok {
		sidebar = find("Show sidebar")
	}
	closeTo := func(got, want float32, message string) {
		t.Helper()
		if math.Abs(float64(got-want)) > 0.1 {
			t.Fatalf("%s: got %.2f, want %.2f", message, got, want)
		}
	}
	if side == titleBarSideLeft {
		closeTo(name.X, bar.Left+12*zoom, "name is too far from the left native buttons")
		closeTo(add.X+add.W, width-bar.Right-6*zoom, "new-terminal button is not at the right edge")
		if title.X+title.W > drag.X || drag.X+drag.W > add.X {
			t.Fatalf("left-side header overlaps: title=%+v drag=%+v add=%+v", title, drag, add)
		}
		if sidebar.X < title.X+title.W || sidebar.X+sidebar.W > drag.X {
			t.Fatalf("sidebar toggle overlaps the brand or drag area: %+v", sidebar)
		}
	} else {
		closeTo(name.X+name.W, width-bar.Right-12*zoom, "name is too far from the right native buttons")
		closeTo(add.X, bar.Left+6*zoom, "new-terminal button is not at the left edge")
		if add.X+add.W > drag.X || drag.X+drag.W > title.X {
			t.Fatalf("right-side header overlaps: add=%+v drag=%+v title=%+v", add, drag, title)
		}
		if sidebar.X < add.X+add.W || sidebar.X+sidebar.W > drag.X {
			t.Fatalf("sidebar toggle overlaps the new-terminal button or drag area: %+v", sidebar)
		}
	}
	tabs, ok := tt.Find("Session tabs")
	if ok != hasTabs {
		t.Fatalf("terminal strip present=%v, want %v", ok, hasTabs)
	}
	if hasTabs {
		dragWidth := float32(64)
		if platform == "darwin" {
			dragWidth = macTitleBarDragWidth
		}
		if drag.W < dragWidth*zoom || tabs.W <= 0 || tabs.X < bar.Left || tabs.X+tabs.W > width-bar.Right {
			t.Fatalf("tab overflow covers drag area or OS buttons: tabs=%+v drag=%+v", tabs, drag)
		}
		if side == titleBarSideLeft && (drag.X+drag.W > tabs.X || tabs.X+tabs.W > add.X) ||
			side == titleBarSideRight && (add.X+add.W > tabs.X || tabs.X+tabs.W > drag.X) {
			t.Fatalf("tabs overlap header controls: tabs=%+v add=%+v drag=%+v", tabs, add, drag)
		}
	}
}

func TestEmptyTitleBarEdgePlacement(t *testing.T) {
	for _, tc := range []struct {
		name, platform string
		side           titleBarSide
		bar            ui.TitleBar
	}{
		{"macOS", "darwin", titleBarSideLeft, ui.TitleBar{Left: 80, Height: 38, Bottom: 38}},
		{"Windows", "windows", titleBarSideRight, ui.TitleBar{Right: 138, Height: 44}},
		{"Linux left", "linux", titleBarSideLeft, ui.TitleBar{Left: 120, Height: 48}},
		{"Linux right", "linux", titleBarSideRight, ui.TitleBar{Right: 120, Height: 48}},
		{"Linux split left", "linux", titleBarSideLeft, ui.TitleBar{Left: 120, Right: 40, Height: 48}},
		{"Linux split right", "linux", titleBarSideRight, ui.TitleBar{Left: 40, Right: 120, Height: 48}},
		{"macOS without insets", "darwin", titleBarSideLeft, ui.TitleBar{}},
		{"Windows without insets", "windows", titleBarSideRight, ui.TitleBar{}},
		{"Linux without insets", "linux", titleBarSideRight, ui.TitleBar{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New()
			app.WindowOptions(tc.platform)
			tt := ui.NewTester(app.View, 860, 560)
			tt.SetTitleBar(tc.bar)
			tt.Frame()
			assertTitleBarEdges(t, tt, tc.platform, tc.side, tc.bar, 860, 1, false)
			// The middle becomes a large drag target when there are no tabs.
			drag, _ := tt.Find("Drag window")
			if drag.W < 400 {
				t.Fatalf("empty title bar does not use its blank area for dragging: %+v", drag)
			}
		})
	}
}

func TestTitleBarFollowsLinuxButtonPlacement(t *testing.T) {
	app := New()
	app.WindowOptions("linux")
	tt := ui.NewTester(app.View, 860, 560)
	for _, tc := range []struct {
		bar  ui.TitleBar
		side titleBarSide
	}{
		{ui.TitleBar{Left: 120, Height: 48}, titleBarSideLeft},
		{ui.TitleBar{}, titleBarSideLeft}, // Fullscreen keeps the desktop's side.
		{ui.TitleBar{Right: 120, Height: 48}, titleBarSideRight},
		{ui.TitleBar{}, titleBarSideRight},
		{ui.TitleBar{Left: 120, Right: 40, Height: 48}, titleBarSideLeft},
		{ui.TitleBar{Left: 40, Right: 120, Height: 48}, titleBarSideRight},
		{ui.TitleBar{Left: 80, Right: 80, Height: 48}, titleBarSideLeft},
	} {
		tt.SetTitleBar(tc.bar)
		tt.Frame()
		assertTitleBarEdges(t, tt, "linux", tc.side, tc.bar, 860, 1, false)
	}
}

func TestMacTitleBarControlsAlignAndTabsAreDistinct(t *testing.T) {
	for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
		t.Run(string(style), func(t *testing.T) {
			a := New()
			a.Settings.UIStyle = style
			a.Settings.ThemeMode = domain.ThemeLight
			a.WindowOptions("darwin")
			a.Section, a.Active = SectionHosts, "a"
			a.Sessions = []domain.Session{
				{ID: "a", Title: "First", Status: domain.SessionConnected},
				{ID: "b", Title: "Second", Status: domain.SessionConnected},
				{ID: "c", Title: "Third", Status: domain.SessionConnected},
			}
			tt := ui.NewTesterWith(a.View, 1100, 620, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			tt.SetTitleBar(ui.TitleBar{Height: 32, Left: 68, Bottom: 22})
			find := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			if header := find("Window title bar"); header.H > 36 || header.H < 32 {
				t.Fatalf("unexpected compact header bounds: %+v", header)
			}
			for _, label := range []string{"Application title", "Hide sidebar", "First", "Second", "Close First", "New local terminal"} {
				r := find(label)
				if center := r.Y + r.H/2; math.Abs(float64(center-16)) > 1 {
					t.Errorf("%q is off the native control center: %+v", label, r)
				}
			}
			first, second, third := find("First"), find("Second"), find("Third")
			pixels := tt.Image()
			y := int(second.Y + second.H/2)
			separator := int((second.X + second.W + third.X) / 2)
			if third.X <= second.X+second.W || pixels.RGBAAt(separator, y) == pixels.RGBAAt(separator, int(second.Y)+2) {
				t.Fatal("adjacent inactive tabs have no visible separator")
			}
			if pixels.RGBAAt(int(first.X)+3, y) == pixels.RGBAAt(int(second.X)+3, y) {
				t.Fatal("the selected tab has the same background as an inactive tab")
			}
		})
	}
}
