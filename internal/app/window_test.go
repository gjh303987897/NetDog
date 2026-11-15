package app

import (
	"fmt"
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
			tt.SetTitleBar(tc.bar)
			tt.SetSize(1180, 760)
			tt.Frame()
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
