package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
	"netcatty/internal/theme"
)

func TestAppearanceIsCachedPerMode(t *testing.T) {
	app := New()
	light, _ := app.appearance(false)
	again, _ := app.appearance(false)
	if light != again {
		t.Fatal("light theme identity changed")
	}
	dark, _ := app.appearance(true)
	if dark == light {
		t.Fatal("dark mode reused the light theme")
	}
}

func TestMacAppearancePreferencesAndThemeIdentity(t *testing.T) {
	app := New()
	app.WindowOptions("linux")
	shared, _ := app.appearance(false)
	app.nativeGlass = true
	app.WindowOptions("darwin")
	prefs := ui.Preferences{Accent: ui.Hex("#bf5af2")}
	mac, colors := app.appearanceWithPreferences(false, prefs)
	if mac == shared || mac.Radius <= shared.Radius || mac.Accent != prefs.Accent {
		t.Fatal("macOS did not get its own appearance and desktop accent")
	}
	if colors.Panel.A != 255 || colors.PanelRaised.A != 255 {
		t.Fatal("content surfaces must be opaque")
	}
	if again, _ := app.appearanceWithPreferences(false, prefs); again != mac {
		t.Fatal("unchanged desktop preferences recreated the theme")
	}
	prefs.HighContrast = true
	contrast, colors := app.appearanceWithPreferences(false, prefs)
	if contrast == mac || contrast.Border == mac.Border || contrast.TextMuted == mac.TextMuted ||
		contrast.Focus.A != 255 || colors.SidebarLine != contrast.Border {
		t.Fatal("Increase Contrast did not strengthen the theme and separators")
	}
	prefs.HighContrast = false
	restored, _ := app.appearanceWithPreferences(false, prefs)
	if restored.Border != mac.Border || restored.TextMuted != mac.TextMuted {
		t.Fatal("accessibility changes did not restore the original palette")
	}
	app.WindowOptions("windows")
	windows, colors := app.appearanceWithPreferences(false, prefs)
	if windows.Accent != theme.For(false).Accent || colors != theme.Colors(false) {
		t.Fatal("macOS appearance leaked into Windows")
	}
}

// A transparent native surface must expose the material only in navigation.
// The tester cannot render AppKit's desktop backdrop, but can verify the holes
// that would show it and that every content area remains opaque.
func TestMacGlassNavigationAndOpaqueContent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			app := New()
			app.nativeGlass = true
			app.WindowOptions("darwin")
			tt := ui.NewTesterWith(app.View, 1000, 680, ui.TesterOptions{Dark: dark})
			tt.SetTitleBar(ui.TitleBar{Height: 38, Left: 80, Bottom: 38})
			assertNavigationAlpha := func(want uint8) {
				t.Helper()
				for _, p := range [][2]int{{10, 12}, {4, 200}} {
					if got := tt.Image().RGBAAt(p[0], p[1]).A; got != want {
						t.Fatalf("navigation alpha at %v = %d, want %d", p, got, want)
					}
				}
			}
			assertOpaqueContent := func() {
				t.Helper()
				for _, p := range [][2]int{{300, 100}, {995, 350}, {995, 675}} {
					if got := tt.Image().RGBAAt(p[0], p[1]).A; got != 255 {
						t.Fatalf("content alpha at %v = %d, want opaque", p, got)
					}
				}
			}
			assertNavigationAlpha(255) // Material unavailable: solid fallback.
			tt.SetVibrancy(true)
			assertNavigationAlpha(0)
			assertOpaqueContent()
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			assertNavigationAlpha(0)
			assertOpaqueContent()
			if err := tt.Click("Theme"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Dark"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !app.Dark {
				t.Fatal("explicit appearance did not override system appearance")
			}
			tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
			assertNavigationAlpha(255)
			assertOpaqueContent()
			tt.SetPreferences(ui.Preferences{HighContrast: true})
			assertNavigationAlpha(255)
			tt.SetPreferences(ui.Preferences{})
			assertNavigationAlpha(0)
			tt.SetVibrancy(false)
			assertNavigationAlpha(255)
		})
	}
}

func TestOtherPlatformsKeepOpaqueNavigation(t *testing.T) {
	for _, platform := range []string{"windows", "linux"} {
		t.Run(platform, func(t *testing.T) {
			app := New()
			opts := app.WindowOptions(platform)
			if opts.Vibrancy != mygo.VibrancyNone || opts.Transparent {
				t.Fatal("macOS window material was enabled on another platform")
			}
			tt := ui.NewTester(app.View, 1000, 680)
			tt.SetVibrancy(true)
			for _, p := range [][2]int{{10, 12}, {4, 200}} {
				if got := tt.Image().RGBAAt(p[0], p[1]).A; got != 255 {
					t.Fatalf("unexpected transparent pixel at %v: alpha=%d", p, got)
				}
			}
		})
	}
}

func TestMacGlassDoesNotMakeTerminalTransparent(t *testing.T) {
	app := New()
	app.Settings.UIStyle = domain.UIStyleGlass
	app.WindowOptions("darwin")
	app.Sessions = []domain.Session{{ID: "test", Title: "Glass terminal", Local: true, Status: domain.SessionConnected}}
	app.Active = "test"
	term := extensionTerminal(t, app, "test")
	term.Feed([]byte("ops@server:~$ echo hello\r\nhello\r\n"))
	if app.terminalOptions("test").Transparent {
		t.Fatal("terminal was configured with a transparent background")
	}
	tt := ui.NewTester(app.View, 1000, 680)
	tt.SetVibrancy(true)
	for _, p := range [][2]int{{600, 350}, {980, 600}} {
		if got := tt.Image().RGBAAt(p[0], p[1]).A; got != 255 {
			t.Fatalf("terminal exposes the desktop at %v: alpha=%d", p, got)
		}
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Application behavior is stored in the native vault file.") {
		t.Fatal("settings were covered by the terminal")
	}
	if err := tt.Click("Glass terminal"); err != nil {
		t.Fatal(err)
	}
	if app.terminals["test"] != term || app.Section != SectionHosts {
		t.Fatal("switching pages replaced the terminal")
	}
}

func TestWriteMacAppearanceSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dark     bool
		settings bool
		reduced  bool
		chinese  bool
		platform string
	}{
		{name: "macos-glass-session-light.png"},
		{name: "macos-glass-session-dark.png", dark: true},
		{name: "macos-glass-settings-zh.png", settings: true, chinese: true},
		{name: "macos-glass-reduced-dark.png", dark: true, reduced: true},
		{name: "windows-glass-session-dark.png", dark: true, platform: "windows"},
		{name: "linux-glass-settings-light.png", settings: true, platform: "linux"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newTestApp()
			app.Settings.UIStyle = domain.UIStyleGlass
			platform := tc.platform
			if platform == "" {
				platform = "darwin"
			}
			app.WindowOptions(platform)
			if tc.chinese {
				app.Settings.Language = domain.LanguageChinese
			}
			app.Sessions = []domain.Session{
				{ID: "one", Title: "Production", Status: domain.SessionConnected},
				{ID: "two", Title: "Build server", Status: domain.SessionConnecting},
			}
			app.Active = "one"
			term := extensionTerminal(t, app, "one")
			term.Feed([]byte("ops@production:~$ uname -a\r\nDarwin production 26.0.0 arm64\r\n\r\nops@production:~$ git status\r\nOn branch main\r\nnothing to commit, working tree clean\r\n\r\nops@production:~$ "))
			if tc.settings {
				app.Section = SectionSettings
			}
			tt := ui.NewTesterWith(app.View, 1180, 760, ui.TesterOptions{
				Dark: tc.dark, Preferences: ui.Preferences{ReduceTransparency: tc.reduced, ReduceMotion: true},
			})
			if platform == "darwin" {
				tt.SetTitleBar(ui.TitleBar{Height: 38, Left: 80, Bottom: 38})
			} else {
				tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
			}
			// The headless tester captures the host-rendered fallback. These
			// images do not claim to show AppKit's desktop backdrop.
			tt.Frame()
			filename := filepath.Join("testdata", tc.name)
			file, err := os.Create(filename)
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, tt.Image())
			closeErr := file.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("write snapshot: %v / %v", err, closeErr)
			}
		})
	}
}

func TestUIStyleSwitchAndRestoreWithLiveTerminal(t *testing.T) {
	for _, tc := range []struct {
		name, platform string
		native         bool
		autoGlass      bool
	}{
		{"modern-macOS", "darwin", true, true},
		{"older-macOS", "darwin", false, false},
		{"Windows", "windows", false, false},
		{"Linux", "linux", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New()
			app.nativeGlass = tc.native
			app.WindowOptions(tc.platform)
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := app.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			app.Sessions = []domain.Session{{ID: "live", Title: "Existing terminal", Local: true, Status: domain.SessionConnected}}
			app.Active = "live"
			term := extensionTerminal(t, app, "live")
			app.Section = SectionSettings
			tt := ui.NewTester(app.View, 1000, 680)
			tt.SetVibrancy(tc.platform == "darwin")
			for _, choice := range []struct {
				label string
				style domain.UIStyle
				glass bool
			}{
				{"Liquid Glass", domain.UIStyleGlass, true},
				{"Classic", domain.UIStyleClassic, false},
				{"Automatic", domain.UIStyleAuto, tc.autoGlass},
			} {
				if err := tt.Click("UI style"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click(choice.label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if app.Settings.UIStyle != choice.style || app.glassAppearance() != choice.glass ||
					app.themeGlass != choice.glass || app.terminals["live"] != term {
					t.Fatalf("%s did not update styling or preserved terminal: style=%s glass=%v",
						choice.label, app.Settings.UIStyle, app.glassAppearance())
				}
				if !choice.glass && (app.colors != theme.Colors(app.Dark) || app.theme.Radius != theme.For(app.Dark).Radius) {
					t.Fatal("Classic did not restore the original colors and controls")
				}
				if !choice.glass && tt.Image().RGBAAt(4, 200).A != 255 {
					t.Fatal("Classic still exposes the desktop material")
				}
				restored := New()
				restored.nativeGlass = tc.native
				restored.WindowOptions(tc.platform)
				saved, _, err := s.Load()
				if err != nil {
					t.Fatal(err)
				}
				restored.Settings = saved.Settings
				if restored.Settings.UIStyle != choice.style || restored.glassAppearance() != choice.glass {
					t.Fatal("style choice was not restored from the vault")
				}
			}
			if err := tt.Click("Existing terminal"); err != nil {
				t.Fatal(err)
			}
			if app.Section != SectionHosts || app.terminals["live"] != term {
				t.Fatal("style changes broke returning to the terminal")
			}
		})
	}
}

func TestUIStyleWindowMaterialsAndFallback(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, native := range []bool{false, true} {
			for _, style := range []domain.UIStyle{domain.UIStyleAuto, domain.UIStyleGlass, domain.UIStyleClassic} {
				t.Run(fmt.Sprintf("%s/%v/%s", platform, native, style), func(t *testing.T) {
					app := New()
					app.nativeGlass = native
					app.Settings.UIStyle = style
					opts := app.WindowOptions(platform)
					wantMaterial := platform == "darwin" && (style == domain.UIStyleGlass ||
						(style == domain.UIStyleAuto && native))
					if (opts.Vibrancy == mygo.VibrancyGlass) != wantMaterial {
						t.Fatalf("window material = %q, want glass=%v", opts.Vibrancy, wantMaterial)
					}
					tt := ui.NewTester(app.View, 1000, 680)
					// Without a system material all styles must draw an opaque
					// navigation fallback, including manually selected glass.
					if tt.Image().RGBAAt(4, 200).A != 255 {
						t.Fatal("fallback shows a bare desktop hole")
					}
				})
			}
		}
	}
}
