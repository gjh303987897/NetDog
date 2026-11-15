package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

func TestWindowTitleBarOptions(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows"} {
		for _, mode := range []domain.TitleBarMode{domain.TitleBarAuto, domain.TitleBarSystem, domain.TitleBarIntegrated} {
			t.Run(platform+"/"+string(mode), func(t *testing.T) {
				app := New()
				app.Settings.TitleBarMode = mode
				opts := app.WindowOptions(platform)
				want := mygo.TitleBarDefault
				integrated := mode == domain.TitleBarIntegrated || (mode == domain.TitleBarAuto && platform != "linux")
				if integrated {
					want = mygo.TitleBarHidden
					if platform == "darwin" {
						want = mygo.TitleBarHiddenInset
					}
				}
				if opts.TitleBarStyle != want || opts.Frameless || opts.HideWindowButtons {
					t.Fatalf("style=%q frameless=%v hideButtons=%v", opts.TitleBarStyle, opts.Frameless, opts.HideWindowButtons)
				}
				if integrated && opts.TitleBarHeight != integratedTitleBarHeight {
					t.Fatalf("title bar height = %d", opts.TitleBarHeight)
				}
				if opts.Content == nil || app.integratedTitleBar() != integrated || app.titleBarRestartNeeded() {
					t.Fatal("startup window and view modes disagree")
				}
			})
		}
	}
}

func TestTitleBarSettingAppliesAfterRestart(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			app := New()
			app.WindowOptions(platform)
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			app.store = s
			wasIntegrated := app.integratedTitleBar()
			tt := ui.NewTester(app.View, 1180, 760)
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			target := "Integrated"
			wantMode := domain.TitleBarIntegrated
			if wasIntegrated {
				target, wantMode = "System", domain.TitleBarSystem
			}
			if err := tt.Click("Title bar style"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(target); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if app.Settings.TitleBarMode != wantMode || !app.titleBarRestartNeeded() {
				t.Fatalf("setting=%s pending=%v", app.Settings.TitleBarMode, app.titleBarRestartNeeded())
			}
			if app.integratedTitleBar() != wasIntegrated || !tt.HasText("Restart Netcatty to apply the title bar style.") {
				t.Fatal("settings changed active decorations or omitted the restart hint")
			}
			loaded, found, err := s.Load()
			if err != nil || !found || loaded.Settings.TitleBarMode != wantMode {
				t.Fatalf("preference was not saved: found=%v err=%v mode=%s", found, err, loaded.Settings.TitleBarMode)
			}
			restarted := New()
			restarted.Settings = loaded.Settings
			restarted.WindowOptions(platform)
			if restarted.integratedTitleBar() == wasIntegrated || restarted.titleBarRestartNeeded() {
				t.Fatal("saved style did not take effect on the next window")
			}
			// Auto and its equivalent explicit style need no restart.
			app.Settings.TitleBarMode = app.activeTitleBar
			if app.titleBarRestartNeeded() {
				t.Fatal("equivalent mode requires a restart")
			}
		})
	}
}

func TestIntegratedTitleBarInsetsAndInteractions(t *testing.T) {
	for _, tc := range []struct {
		name          string
		bar           ui.TitleBar
		width, height int
		scale, zoom   float32
	}{
		{"macOS", ui.TitleBar{Height: 38, Left: 80, Bottom: 38}, 1180, 760, 1, 1},
		{"Windows at 150%", ui.TitleBar{Height: 44, Right: 138, Bottom: 44}, 860, 560, 1.5, 1},
		{"Linux left buttons", ui.TitleBar{Height: 48, Left: 120, Bottom: 48}, 860, 560, 1, 1},
		{"Linux both sides at 200%", ui.TitleBar{Height: 48, Left: 40, Right: 120, Bottom: 48}, 1180, 760, 2, 1.25},
		{"fullscreen", ui.TitleBar{}, 860, 560, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New()
			app.Settings.TitleBarMode = domain.TitleBarIntegrated
			app.WindowOptions("linux")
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
			for _, label := range []string{"Terminal tabs", "New local terminal", "Drag window"} {
				r, ok := tt.Find(label)
				if !ok || r.W <= 0 || r.X < tc.bar.Left || r.X+r.W > width-tc.bar.Right {
					t.Fatalf("%s overlaps the native buttons: %+v (width=%v insets=%+v)", label, r, width, tc.bar)
				}
			}
			top, _ := tt.Find("Search hosts")
			if top.Y < max(integratedTitleBarHeight*tc.zoom, tc.bar.Height, tc.bar.Bottom) {
				t.Fatalf("sidebar overlaps title bar: %+v", top)
			}
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("Title bar") {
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
			tt.SetTitleBar(tc.bar)
			tt.SetSize(1180, 760)
			tt.Frame()
		})
	}
}

func TestIntegratedTitleBarOverflow(t *testing.T) {
	app := New()
	app.Settings.TitleBarMode = domain.TitleBarIntegrated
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
	if !ok || drag.W < 64 || drag.X+drag.W > 860-138 || tabs.X+tabs.W > add.X || add.X+add.W > drag.X {
		t.Fatalf("overflow covers controls or the drag region: tabs=%+v add=%+v drag=%+v", tabs, add, drag)
	}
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
