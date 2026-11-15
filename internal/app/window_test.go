package app

import (
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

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
				if _, ok := tt.Find("Title bar style"); ok || tt.HasText("Restart Netcatty to apply the title bar style.") {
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
		t.Run(tc.name, func(t *testing.T) {
			app := New()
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
			for _, label := range []string{"Application title", "Terminal tabs", "New local terminal", "Drag window"} {
				r, ok := tt.Find(label)
				if !ok || r.W <= 0 || r.X < tc.bar.Left || r.X+r.W > width-tc.bar.Right {
					t.Fatalf("%s overlaps the native buttons: %+v (width=%v insets=%+v)", label, r, width, tc.bar)
				}
			}
			assertTitleBarEdges(t, tt, tc.side, tc.bar, width, tc.zoom, true)
			top, _ := tt.Find("Search hosts")
			if top.Y < max(integratedTitleBarHeight*tc.zoom, tc.bar.Height, tc.bar.Bottom) {
				t.Fatalf("sidebar overlaps title bar: %+v", top)
			}
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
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
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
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
			assertTitleBarEdges(t, tt, tc.side, ui.TitleBar{}, width, tc.zoom, true)
			tt.SetTitleBar(tc.bar)
			tt.SetSize(1180, 760)
			tt.Frame()
			assertTitleBarEdges(t, tt, tc.side, tc.bar, 1180, tc.zoom, true)
		})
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
	tabs, _ := tt.Find("Terminal tabs")
	drag, ok := tt.Find("Drag window")
	add, _ := tt.Find("New local terminal")
	if !ok || drag.W < 64 || add.X+add.W > tabs.X || tabs.X+tabs.W > drag.X {
		t.Fatalf("overflow covers controls or the drag region: tabs=%+v add=%+v drag=%+v", tabs, add, drag)
	}
	assertTitleBarEdges(t, tt, titleBarSideRight, ui.TitleBar{Right: 138}, 860, 1, true)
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

func assertTitleBarEdges(t *testing.T, tt *ui.Tester, side titleBarSide, bar ui.TitleBar, width, zoom float32, hasTabs bool) {
	t.Helper()
	find := func(label string) ui.Rect {
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing title bar element %q: %+v", label, r)
		}
		return r
	}
	title, name := find("Application title"), find("Netcatty")
	add, drag := find("New local terminal"), find("Drag window")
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
	} else {
		closeTo(name.X+name.W, width-bar.Right-12*zoom, "name is too far from the right native buttons")
		closeTo(add.X, bar.Left+6*zoom, "new-terminal button is not at the left edge")
		if add.X+add.W > drag.X || drag.X+drag.W > title.X {
			t.Fatalf("right-side header overlaps: add=%+v drag=%+v title=%+v", add, drag, title)
		}
	}
	tabs, ok := tt.Find("Terminal tabs")
	if ok != hasTabs {
		t.Fatalf("terminal strip present=%v, want %v", ok, hasTabs)
	}
	if hasTabs {
		if drag.W < 64*zoom || tabs.W <= 0 || tabs.X < bar.Left || tabs.X+tabs.W > width-bar.Right {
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
			assertTitleBarEdges(t, tt, tc.side, tc.bar, 860, 1, false)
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
		assertTitleBarEdges(t, tt, tc.side, tc.bar, 860, 1, false)
	}
}
