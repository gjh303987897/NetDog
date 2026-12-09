package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/theme"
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

func TestColorSchemeSwitchInSettings(t *testing.T) {
	app := New()
	defer app.CloseAll()
	app.nativeGlass = true
	opts := app.WindowOptions("darwin")
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	app.Section = SectionSettings
	app.Settings.Language = domain.LanguageChinese
	app.Sessions = []domain.Session{{ID: "live", Title: "Existing terminal", Local: true, Status: domain.SessionConnected}}
	app.Active = "live"
	term := extensionTerminal(t, app, "live")
	prefs := ui.Preferences{Accent: ui.Hex("#215ed3"), TextScale: 1.1}
	tt := ui.NewTesterWith(app.View, 1000, 760, ui.TesterOptions{Preferences: prefs})
	before, beforeColors := app.theme, app.colors
	assertSelection := func(selected string) {
		t.Helper()
		for _, label := range []string{"默认配色", "石墨灰", "森林绿", "暮光紫", "琥珀", "海洋蓝", "湖水青", "玫瑰粉", "陶土橙", "橄榄绿"} {
			if card, ok := tt.AccessByRole(ui.RoleRadio, label); !ok || card.Checked != (label == selected) {
				t.Errorf("color scheme %q: found=%v checked=%v, want checked=%v", label, ok, card.Checked, label == selected)
			}
		}
	}
	assertSelection("默认配色")
	if err := tt.Click("海洋蓝"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ocean := app.theme
	if app.Settings.ColorScheme != domain.ColorSchemeOcean || app.colors == beforeColors ||
		ocean.Accent == before.Accent || ocean.FontSize != before.FontSize ||
		app.terminals["live"] != term || app.Active != "live" {
		t.Fatal("the palette switch did not update the UI and preserve the current session and text scale")
	}
	assertSelection("海洋蓝")
	tt.Frame()
	if app.theme != ocean {
		t.Fatal("an unchanged color scheme rebuilt the theme")
	}
	if updated := app.WindowOptions("darwin"); updated.BackgroundColor == opts.BackgroundColor {
		t.Fatal("the saved palette had no effect on the native glass backing")
	}
	if state, found, err := s.Load(); err != nil || !found || state.Settings.ColorScheme != domain.ColorSchemeOcean {
		t.Fatalf("the chosen color scheme was not saved: found=%v error=%v", found, err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if app.Settings.ColorScheme != domain.ColorSchemeTeal {
		t.Fatal("arrow key did not choose the next color scheme")
	}
	assertSelection("湖水青")
	if err := tt.Click("默认配色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.colors != beforeColors || app.theme.Accent != prefs.Accent {
		t.Fatal("selecting the default palette did not restore the system accent")
	}
}

func TestCustomColorSchemePicker(t *testing.T) {
	for _, platform := range []string{"linux", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := New()
			t.Cleanup(a.CloseAll)
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := a.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			a.Settings.Language = domain.LanguageEnglish
			width := 1000
			if platform == "linux" {
				a.WindowOptions(platform)
				a.Section = SectionSettings
			} else {
				a.MobileWindowOptions(platform)
				a.showMobilePage(mobileSettings)
				width = 360
			}
			tt := ui.NewTesterWith(a.View, width, 760, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			open := func() {
				t.Helper()
				if r, ok := tt.Find("Choose color"); !ok || r.Y+r.H > 690 {
					tt.Scroll(float32(width-18), 505, 0, 470)
				}
				click("Choose color")
			}
			open()
			if !tt.HasText("Light") || !tt.HasText("Dark") {
				t.Fatal("the picker did not show both appearances")
			}
			click("Red")
			click("Cancel")
			if a.Settings.CustomAccent != "" || a.Settings.ColorScheme != domain.ColorSchemeDefault {
				t.Fatal("discarding a draft changed the active scheme")
			}
			open()
			click("Hex")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("#b061dc")
			click("Apply")
			if a.Settings.CustomAccent != "#b061dc" || a.Settings.ColorScheme != domain.ColorSchemeCustom ||
				a.theme.Accent == theme.For(false).Accent {
				t.Fatalf("the typed color did not take effect: %q, %q", a.Settings.CustomAccent, a.Settings.ColorScheme)
			}
			if loaded, found, err := s.Load(); err != nil || !found ||
				loaded.Settings.CustomAccent != "#b061dc" || loaded.Settings.ColorScheme != domain.ColorSchemeCustom {
				t.Fatalf("custom color was not saved: found=%v err=%v", found, err)
			}
			if err := a.SetColorScheme(domain.ColorSchemeForest); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			open()
			click("Apply")
			if a.Settings.CustomAccent != "#b061dc" || a.Settings.ColorScheme != domain.ColorSchemeCustom {
				t.Fatal("the custom color did not survive switching to a preset")
			}
		})
	}
}

func TestColorSchemeSwitchOnMobile(t *testing.T) {
	for _, tc := range []struct {
		name, platform string
		width          int
	}{
		{"Android phone", "android", 360},
		{"iPhone", "ios", 360},
		{"iPad", "ios", 1024},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			a.Settings.Language = domain.LanguageEnglish
			a.MobileWindowOptions(tc.platform)
			tt := ui.NewTester(a.View, tc.width, 760)
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			first, _ := tt.Find("Default")
			second, _ := tt.Find("Graphite")
			third, _ := tt.Find("Forest")
			if first.W == 0 || second.Y != first.Y || second.X <= first.X ||
				(tc.width == 360 && third.Y <= first.Y) || (tc.width == 1024 && third.Y != first.Y) {
				t.Fatalf("color cards did not adapt to the available width: %v %v %v", first, second, third)
			}
			if err := tt.Click("Rose Pink"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			light := a.theme
			if a.Settings.ColorScheme != domain.ColorSchemeRose || light.Accent == theme.For(false).Accent {
				t.Fatal("settings did not apply the selected palette")
			}
			tt.SetDark(true)
			if !a.theme.Dark || a.theme.Accent == light.Accent || a.Settings.ColorScheme != domain.ColorSchemeRose {
				t.Fatal("system appearance change did not choose the dark variant")
			}
			tt.Advance(appearanceDuration)
			tt.Scroll(float32(tc.width-45), 380, 0, 10000)
			if err := tt.Click("Keychain"); err != nil {
				t.Fatalf("settings below the palette cards are unreachable: %v", err)
			}
			if a.Section != SectionKeychain {
				t.Fatal("the settings screen did not open Keychain")
			}
		})
	}
}

func TestAppearanceTransitionsInSettings(t *testing.T) {
	for _, platform := range []string{"linux", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := New()
			a.Settings.Language = domain.LanguageEnglish
			width := 960
			if platform == "linux" {
				a.WindowOptions(platform)
				a.Section = SectionSettings
			} else {
				a.MobileWindowOptions(platform)
				a.mobile.page = mobileSettings
				width = 390
			}
			var shown *ui.Theme
			tt := ui.NewTester(func(c *ui.Context) {
				a.View(c)
				shown = c.Theme()
			}, width, 840)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			light := shown
			click("Graphite")
			graphite := a.theme
			tt.Advance(appearanceDuration / 2)
			if a.Settings.ColorScheme != domain.ColorSchemeGraphite ||
				shown.Accent == light.Accent || shown.Accent == graphite.Accent {
				t.Fatal("the color scheme did not pass through an intermediate accent")
			}
			tt.Frame()
			interruptedAccent := shown.Accent
			click("Forest")
			if shown.Accent != interruptedAccent {
				t.Fatal("a second color scheme switch jumped to a different accent")
			}
			tt.Advance(appearanceDuration + 20*time.Millisecond)
			if a.Settings.ColorScheme != domain.ColorSchemeForest || shown != a.theme || shown == graphite {
				t.Fatalf("the transition did not settle on the cached Forest theme: scheme=%q shown=%p cached=%p",
					a.Settings.ColorScheme, shown, a.theme)
			}

			light = shown
			click("Theme")
			click("Dark")
			dark := a.theme
			tt.Advance(appearanceDuration / 3)
			if a.Settings.ThemeMode != domain.ThemeDark || !dark.Dark ||
				shown.Background == light.Background || shown.Background == dark.Background ||
				shown.Background.A != 255 {
				t.Fatal("the appearance did not pass through an opaque intermediate background")
			}
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			if shown != a.theme || !shown.Dark {
				t.Fatal("Reduce Motion did not settle the transition")
			}
			click("Theme")
			click("Light")
			if shown != a.theme || shown.Dark {
				t.Fatal("the explicit light mode did not take effect immediately under Reduce Motion")
			}
		})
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

// A window-wide material must never turn the header, gaps or content into
// desktop holes. Headless rendering uses the shader fallback even when the
// application requests native, shaped glass.
func TestGlassHasCompleteBackingWithAndWithoutWindowMaterial(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			app := New()
			app.nativeGlass = true
			app.WindowOptions("darwin")
			tt := ui.NewTesterWith(app.View, 1000, 680, ui.TesterOptions{Dark: dark})
			tt.SetTitleBar(ui.TitleBar{Height: 38, Left: 80, Bottom: 38})
			assertOpaqueContent := func() {
				t.Helper()
				for _, p := range [][2]int{{10, 12}, {4, 200}, {20, 300}, {300, 100}, {995, 350}, {995, 675}} {
					if got := tt.Image().RGBAAt(p[0], p[1]).A; got != 255 {
						t.Fatalf("content alpha at %v = %d, want opaque", p, got)
					}
				}
			}
			assertOpaqueContent()
			tt.SetVibrancy(true)
			assertOpaqueContent()
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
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
			assertOpaqueContent()
			tt.SetPreferences(ui.Preferences{HighContrast: true})
			assertOpaqueContent()
			tt.SetPreferences(ui.Preferences{})
			assertOpaqueContent()
			tt.SetVibrancy(false)
			assertOpaqueContent()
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
	clickWorkspaceNavigation(t, tt, app, "Settings")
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

func TestGlassSelectionRecedesWithoutLosingTabInteraction(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%v", platform, dark), func(t *testing.T) {
				app := New()
				app.Settings.UIStyle = domain.UIStyleGlass
				app.WindowOptions(platform)
				app.Sessions = []domain.Session{
					{ID: "one", Title: "First terminal", Status: domain.SessionConnecting},
					{ID: "two", Title: "Second terminal", Status: domain.SessionConnecting},
				}
				app.Active = "one"
				tt := ui.NewTesterWith(app.View, 860, 560, ui.TesterOptions{
					Dark: dark, Preferences: ui.Preferences{ReduceMotion: true},
				})
				tab, _ := tt.Find("First terminal")
				tabs, _ := tt.Find("Session tabs")
				contrast := func() int {
					t.Helper()
					img := tt.Image()
					selected := img.RGBAAt(int(tab.X+5), int(tab.Y+tab.H/2))
					base := img.RGBAAt(int(tabs.X+tabs.W-20), int(tabs.Y+tabs.H/2))
					return abs(int(selected.R)-int(base.R)) + abs(int(selected.G)-int(base.G)) +
						abs(int(selected.B)-int(base.B))
				}
				activeContrast := contrast()
				tt.SetWindowActive(false)
				if inactive := contrast(); inactive >= activeContrast {
					t.Fatalf("selection did not recede: active=%d inactive=%d", activeContrast, inactive)
				}
				// Reduce Motion must settle the custom feedback immediately.
				before := tt.Image().RGBAAt(int(tab.X+5), int(tab.Y+tab.H/2))
				tt.Advance(time.Second)
				if after := tt.Image().RGBAAt(int(tab.X+5), int(tab.Y+tab.H/2)); after != before {
					t.Fatal("Reduce Motion left a selection animation running")
				}
				tt.SetWindowActive(true)
				if err := tt.Click("Second terminal"); err != nil {
					t.Fatal(err)
				}
				if app.Active != "two" || app.Section != SectionHosts {
					t.Fatal("glass navigation lost tab interaction")
				}
			})
		}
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
		narrow   bool
		contrast bool
		inactive bool
		monitor  bool
		hideNav  bool
	}{
		{name: "macos-glass-session-light.png"},
		{name: "macos-glass-session-dark.png", dark: true},
		{name: "macos-glass-settings-zh.png", settings: true, chinese: true},
		{name: "macos-glass-reduced-dark.png", dark: true, reduced: true},
		{name: "windows-glass-session-dark.png", dark: true, platform: "windows"},
		{name: "linux-glass-settings-light.png", settings: true, platform: "linux"},
		{name: "macos-glass-session-zh-narrow.png", dark: true, chinese: true, narrow: true},
		{name: "macos-glass-contrast-dark.png", dark: true, contrast: true},
		{name: "macos-glass-inactive-dark.png", dark: true, inactive: true},
		{name: "macos-glass-monitor-dark.png", dark: true, monitor: true},
		{name: "macos-glass-sidebar-hidden-dark.png", dark: true, chinese: true, hideNav: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newTestApp()
			app.Settings.UIStyle = domain.UIStyleGlass
			app.Settings.SidebarHidden = tc.hideNav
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
			if tc.monitor {
				seedMonitorPane(app, "one", func() {})
				t.Cleanup(app.CloseAll)
			}
			width, height := 1180, 760
			if tc.narrow {
				width, height = 860, 560
			}
			tt := ui.NewTesterWith(app.View, width, height, ui.TesterOptions{
				Dark: tc.dark, Preferences: ui.Preferences{
					ReduceTransparency: tc.reduced, ReduceMotion: true, HighContrast: tc.contrast,
				},
			})
			if platform == "darwin" {
				tt.SetTitleBar(ui.TitleBar{Height: 38, Left: 80, Bottom: 38})
			} else {
				tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
			}
			// The headless tester captures the host-rendered fallback. These
			// images do not claim to show AppKit's desktop backdrop.
			if tc.inactive {
				tt.SetWindowActive(false)
			}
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

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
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
					if opts.Vibrancy != mygo.VibrancyNone {
						t.Fatalf("window-wide material %q would stack under regional glass", opts.Vibrancy)
					}
					if opts.Transparent {
						t.Fatal("a transparent window exposes the desktop behind regional glass")
					}
					if platform == "darwin" && native {
						const backing = "light-dark(#f0f0f3, #202022)"
						if opts.BackgroundColor != backing {
							t.Fatalf("native glass backing = %q, want the light and dark canvas colors %q",
								opts.BackgroundColor, backing)
						}
					} else if opts.BackgroundColor != "" {
						t.Fatalf("unexpected native glass backing %q on %s", opts.BackgroundColor, platform)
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
