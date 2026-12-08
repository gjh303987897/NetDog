package app

import (
	"image"
	"image/color"
	"net"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/mobileterm"
	"netdog/internal/store"
	"netdog/internal/theme"
)

func solidTestBackdrop(c color.Color) *terminalBackgroundImage {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := range 2 {
		for x := range 2 {
			img.Set(x, y, c)
		}
	}
	return newTerminalBackgroundImage(img)
}

func TestTerminalBackgroundReadabilityAndSolidFallback(t *testing.T) {
	for _, dark := range []bool{false, true} {
		palette := terminalBackdropPalette(dark)
		img := solidTestBackdrop(color.Black)
		if dark {
			img = solidTestBackdrop(color.White)
		}
		a := New()
		a.terminalBackground.slot(dark).image = img
		a.Settings.TerminalBackgrounds.For(dark).Strength = 100
		b := a.terminalBackdrop(dark, false)
		if strength := b.effectiveStrength(palette.Background, palette.Text); strength <= 0 || strength >= 1 {
			t.Fatalf("dark=%v: expected a visible but muted image, got %v", dark, strength)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				a.terminalBackdrop(dark, c.Preferences().HighContrast).paint(p, r, r, palette.Background, palette.Text)
			})
		}, 100, 100)
		pixel := func() ui.Color {
			c := tt.Image().RGBAAt(50, 50)
			return ui.RGB(c.R, c.G, c.B)
		}
		if bg := pixel(); bg == palette.Background || contrastRatio(b.muted(), bg) < 4.49 || contrastRatio(palette.Text, bg) < 4.49 {
			t.Fatalf("dark=%v: rendered image does not protect contrast: %+v", dark, bg)
		}
		tt.SetPreferences(ui.Preferences{HighContrast: true})
		if got := pixel(); got != palette.Background {
			t.Fatalf("dark=%v: accessibility fallback shows the image: %+v", dark, got)
		}
	}
}

func TestTerminalBackgroundCoverCropsForViewport(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 12, 4))
	red, green := color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}
	for y := range 4 {
		for x := range 12 {
			pixel := red
			if x >= 4 && x < 8 {
				pixel = green
			}
			img.Set(x, y, pixel)
		}
	}
	backdrop := terminalBackdrop{
		image:    newTerminalBackgroundImage(img),
		settings: domain.TerminalBackground{Strength: 100, ProtectionDisabled: true},
	}
	for _, viewport := range []struct {
		width int
		edge  color.RGBA
	}{{100, green}, {300, red}} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				backdrop.paint(p, r, r, ui.RGB(0, 0, 0), ui.RGB(255, 255, 255))
			})
		}, viewport.width, 100)
		pixels := tt.Image()
		if pixels.RGBAAt(12, 50) != viewport.edge ||
			pixels.RGBAAt(viewport.width-13, 50) != viewport.edge ||
			pixels.RGBAAt(viewport.width/2, 50) != green {
			t.Fatalf("the image was not centered and cropped for a %dx100 viewport", viewport.width)
		}
	}
}

func TestTerminalBackgroundLiveThemeSwitchAndProgramColors(t *testing.T) {
	a := terminalOutputApp(t)
	a.Settings.ThemeMode = domain.ThemeSystem
	a.Dark = true // A pane created in dark mode must still use a light palette later.
	term := extensionTerminal(t, a, "one")
	a.terminalBackground.light.image = solidTestBackdrop(color.NRGBA{R: 220, G: 20, B: 30, A: 255})
	a.terminalBackground.dark.image = solidTestBackdrop(color.NRGBA{R: 20, G: 30, B: 220, A: 255})
	for _, dark := range []bool{false, true} {
		*a.Settings.TerminalBackgrounds.For(dark) = domain.TerminalBackground{Strength: 100, ProtectionDisabled: true}
	}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		a.desktopCommandTerminal(c, "one", term, nil).Fill()
	}, 200, 100, ui.TesterOptions{Dark: true})
	assertPixel := func(r, g, b uint8) {
		t.Helper()
		if got := tt.Image().RGBAAt(160, 70); got != (color.RGBA{R: r, G: g, B: b, A: 255}) {
			t.Fatalf("terminal background pixel: got %v, want rgb(%d,%d,%d)", got, r, g, b)
		}
	}
	assertPixel(20, 30, 220)
	tt.SetDark(false)
	assertPixel(220, 20, 30)
	term.Feed([]byte("\x1b]11;#123456\x07"))
	tt.Frame()
	assertPixel(0x12, 0x34, 0x56)
	term.Feed([]byte("\x1b]111\x07\x1b[?1049h"))
	tt.Frame()
	assertPixel(255, 255, 255)
	term.Feed([]byte("\x1b[?1049l"))
	tt.Frame()
	assertPixel(220, 20, 30)
	a.removeTerminalBackground(false)
	tt.Frame()
	assertPixel(255, 255, 255)
	tt.SetDark(true)
	assertPixel(20, 30, 220)
}

func TestTerminalBackgroundSettingsEntryAndSync(t *testing.T) {
	a := newTestApp()
	a.Settings.Language = domain.LanguageEnglish
	a.ApplyLanguage()
	tt := ui.NewTester(func(c *ui.Context) {
		if a.terminalBackground.settings {
			a.terminalBackgroundSettingsPage(c, c.Theme().Background)
		} else {
			a.terminalBackgroundSetting(c)
		}
	}, 380, 650)
	if err := tt.Click("Customize background"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Terminal background preview") || !tt.HasText("Choose background image") {
		t.Fatal("could not reach the background settings")
	}
	if err := tt.Click("Background appearance"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	if !a.terminalBackground.editingDark {
		t.Fatal("could not select dark appearance independently")
	}
	a.Settings.TerminalBackgrounds.Dark.Strength = 35
	if a.portableState().Settings.TerminalBackgrounds.Dark.Strength != 0 {
		t.Fatal("background settings were included in the sync payload")
	}
	a.applySyncedState(store.State{Settings: domain.DefaultSettings()}, time.Unix(200, 0))
	if a.Settings.TerminalBackgrounds.Dark.Strength != 35 {
		t.Fatal("sync overwrote the device-local options")
	}
}

func TestTerminalBackgroundSpansSplitWorkspace(t *testing.T) {
	a := terminalOutputApp(t)
	extensionTerminal(t, a, "one")
	extensionTerminal(t, a, "two")
	a.Sessions[1].RootID = "one"
	layout := &domain.Pane{SessionID: "one"}
	domain.SplitPaneToward(&layout, "one", "two", domain.PaneRight)
	a.splitTrees["one"] = layout
	a.Settings.TerminalBackgrounds.Light = domain.TerminalBackground{Strength: 100, ProtectionDisabled: true}
	img := image.NewNRGBA(image.Rect(0, 0, 300, 100))
	for y := range 100 {
		for x := range 300 {
			c := color.NRGBA{R: 220, A: 255}
			if x >= 150 {
				c = color.NRGBA{G: 210, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	a.terminalBackground.light.image = newTerminalBackgroundImage(img)
	size := paneSize{width: 600, height: 200}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		a.terminalWorkspace(c, theme.Colors(false), size)
	}, int(size.width), int(size.height), ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	pixels := tt.Image()
	for _, sample := range []struct {
		x    int
		want color.RGBA
	}{{75, color.RGBA{R: 220, A: 255}}, {375, color.RGBA{G: 210, A: 255}}} {
		if got := pixels.RGBAAt(sample.x, 100); got != sample.want {
			t.Fatalf("workspace x=%d: got %v, want %v", sample.x, got, sample.want)
		}
	}
}

func TestMobileTerminalUsesSeparateAppearanceBackgrounds(t *testing.T) {
	a := newTestApp()
	a.MobileWindowOptions("ios")
	client, peer := net.Pipe()
	defer peer.Close()
	term := &mobileTerminal{session: mobileterm.New(mobileTestPTY{client}, 20, nil, nil)}
	defer term.session.Close()
	light, dark := color.RGBA{R: 220, A: 255}, color.RGBA{B: 210, A: 255}
	a.terminalBackground.light.image = solidTestBackdrop(light)
	a.terminalBackground.dark.image = solidTestBackdrop(dark)
	for _, mode := range []bool{false, true} {
		*a.Settings.TerminalBackgrounds.For(mode) = domain.TerminalBackground{Strength: 100, ProtectionDisabled: true}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.mobileTerminalView(c, "demo", term, false) })
	}, 300, 200)
	if got := tt.Image().RGBAAt(150, 80); got != light {
		t.Fatalf("mobile light mode: %v", got)
	}
	tt.SetDark(true)
	if got := tt.Image().RGBAAt(150, 80); got != dark {
		t.Fatalf("mobile dark mode: %v", got)
	}
}
