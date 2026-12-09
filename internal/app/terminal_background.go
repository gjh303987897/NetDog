package app

import (
	"errors"
	"image"
	"image/color"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/store"
	"netdog/internal/theme"
)

type terminalBackgroundImage struct {
	bitmap    *ui.Bitmap
	low, high ui.Color
}

type terminalBackgroundSlot struct {
	image *terminalBackgroundImage
	busy  bool
}

type terminalBackgroundState struct {
	light, dark           terminalBackgroundSlot
	settings, editingDark bool
}

func (s *terminalBackgroundState) slot(dark bool) *terminalBackgroundSlot {
	if dark {
		return &s.dark
	}
	return &s.light
}

func newTerminalBackgroundImage(img image.Image) *terminalBackgroundImage {
	if img == nil {
		return nil
	}
	low, high := ui.RGB(255, 255, 255), ui.RGB(0, 0, 0)
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A == 0 {
				continue
			}
			low.R, low.G, low.B = min(low.R, c.R), min(low.G, c.G), min(low.B, c.B)
			high.R, high.G, high.B = max(high.R, c.R), max(high.G, c.G), max(high.B, c.B)
		}
	}
	return &terminalBackgroundImage{ui.NewBitmap(img), low, high}
}

type terminalBackdrop struct {
	image        *terminalBackgroundImage
	settings     domain.TerminalBackground
	dark         bool
	windowBounds *ui.Rect
}

func (a *App) terminalBackdrop(dark, highContrast bool) terminalBackdrop {
	if highContrast {
		return terminalBackdrop{dark: dark}
	}
	return terminalBackdrop{
		image: a.terminalBackground.slot(dark).image, settings: *a.Settings.TerminalBackgrounds.For(dark), dark: dark,
	}
}

func (b terminalBackdrop) muted() ui.Color {
	if b.dark {
		return ui.Hex("#a3a3a3")
	}
	return ui.Hex("#595959")
}

func terminalBackdropPalette(dark bool) *ui.Theme {
	if dark {
		return ui.DarkTheme()
	}
	return ui.LightTheme()
}

func (b terminalBackdrop) effectiveStrength(bg, fg ui.Color) float32 {
	requested := float32(b.settings.ImageStrength()) / 100
	if b.image == nil || b.settings.ProtectionDisabled {
		return requested
	}
	return b.image.readableStrength(requested, bg, fg, b.muted())
}

func (img *terminalBackgroundImage) readableStrength(requested float32, bg, fg, muted ui.Color) float32 {
	// Independent per-channel extrema bound the luma of even small bright or
	// dark patches. Include the base color for transparent pixels and margins.
	low, high := img.low, img.high
	low.R, low.G, low.B = min(bg.R, low.R), min(bg.G, low.G), min(bg.B, low.B)
	high.R, high.G, high.B = max(bg.R, high.R), max(bg.G, high.G), max(bg.B, high.B)
	fgTarget, mutedTarget := min(4.5, theme.ContrastRatio(fg, bg)), min(4.5, theme.ContrastRatio(muted, bg))
	safe := func(strength float32) bool {
		lo, hi := mixBackdropColor(bg, low, strength), mixBackdropColor(bg, high, strength)
		return backdropContrast(fg, lo, hi) >= fgTarget && backdropContrast(muted, lo, hi) >= mutedTarget
	}
	if safe(requested) {
		return requested
	}
	lo, hi := float32(0), requested
	for range 8 {
		mid := (lo + hi) / 2
		if safe(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

func backdropContrast(fg, lightnessLow, lightnessHigh ui.Color) float64 {
	// If the range straddles the foreground's luminance, some intermediate
	// shade could match it exactly.
	black := ui.RGB(0, 0, 0)
	l := theme.ContrastRatio(fg, black)
	if theme.ContrastRatio(lightnessLow, black) <= l && l <= theme.ContrastRatio(lightnessHigh, black) {
		return 1
	}
	return min(theme.ContrastRatio(fg, lightnessLow), theme.ContrastRatio(fg, lightnessHigh))
}

func mixBackdropColor(base, image ui.Color, strength float32) ui.Color {
	// Match the quantized mask alpha used by the painter.
	strength = 1 - float32(base.Alpha(1-strength).A)/255
	return base.Mix(image, strength)
}

func (b terminalBackdrop) paint(p *ui.Painter, pane, workspace ui.Rect, bg, fg ui.Color) {
	if b.image == nil {
		p.Fill(pane, bg, 0)
		return
	}
	if b.windowBounds != nil && b.windowBounds.W > 0 && b.windowBounds.H > 0 {
		workspace = *b.windowBounds
	}
	b.image.paint(p, pane, workspace, bg, b.settings.Contain, b.effectiveStrength(bg, fg))
}

func (img *terminalBackgroundImage) paint(p *ui.Painter, pane, workspace ui.Rect, bg ui.Color, contain bool, strength float32) {
	p.Fill(pane, bg, 0)
	if strength <= 0 {
		return
	}
	fit := ui.Cover
	if contain {
		fit = ui.Contain
	}
	if workspace.W <= 0 || workspace.H <= 0 {
		workspace = pane
	}
	p.Clip(pane, 0, func() { p.Image(img.bitmap, workspace, fit) })
	if strength < 1 {
		p.Fill(pane, bg.Alpha(1-strength), 0)
	}
}

func (a *App) appBackgroundVisible(c *ui.Context) bool {
	return a.Settings.TerminalBackgrounds.WholeApp && !c.Preferences().HighContrast &&
		a.terminalBackground.slot(c.Theme().Dark).image != nil
}

func appBackgroundBounds(c *ui.Context) *ui.Rect {
	return ui.Local(c.Root(), "app-background-bounds", func() ui.Rect { return ui.Rect{} })
}

func (a *App) drawAppBackground(c *ui.Context, surface ui.Element, bg ui.Color) {
	dark := c.Theme().Dark
	img := a.terminalBackground.slot(dark).image
	options := *a.Settings.TerminalBackgrounds.For(dark)
	t := c.Theme()
	strength := img.readableStrength(float32(options.AppImageStrength())/100, bg, t.Text, t.TextMuted)
	bounds := appBackgroundBounds(c)
	surface.Draw(func(p *ui.Painter, r ui.Rect) {
		*bounds = r
		img.paint(p, r, r, bg, options.Contain, strength)
	})
}

// Only the empty canvas shows the wallpaper. Controls and dense content use
// their own surfaces in front of it.
func (a *App) appCanvas(c *ui.Context, fallback ui.Color) ui.Color {
	if a.appBackgroundVisible(c) {
		return ui.Transparent
	}
	return fallback
}

func (a *App) backgroundForm(c *ui.Context, form ui.Element, background ui.Color) {
	if a.appBackgroundVisible(c) {
		form.Margin(8).Radius(12).Background(background)
	}
}

func (a *App) navigationFill(c *ui.Context, fallback ui.Color) ui.Color {
	if a.appBackgroundVisible(c) && !c.Preferences().ReduceTransparency {
		return fallback.Alpha(0.88)
	}
	return fallback
}

func (a *App) loadTerminalBackgrounds(s *store.Store) {
	for _, dark := range []bool{false, true} {
		img, err := s.LoadTerminalBackground(dark)
		if err != nil {
			a.setNotice(notificationWarning, i18n.M("Could not load a terminal background image."))
		}
		a.terminalBackground.slot(dark).image = newTerminalBackgroundImage(img)
	}
}

func (a *App) chooseTerminalBackground(dark bool) {
	parent, title, images := a.Window, a.T("Choose background image"), a.T("Background images")
	a.chooseTerminalBackgroundWith(dark, func() ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Filters: []mygo.FileFilter{
			{Name: images, Extensions: []string{"png", "jpg", "jpeg", "webp", "gif", "bmp", "tif", "tiff"},
				MIMETypes: []string{"image/png", "image/jpeg", "image/webp", "image/gif", "image/bmp", "image/tiff"}},
		}})
	})
}

func (a *App) chooseTerminalBackgroundWith(dark bool, pick func() ([]string, error)) <-chan struct{} {
	slot := a.terminalBackground.slot(dark)
	if slot.busy {
		return nil
	}
	slot.busy = true
	s, mobile := a.store, a.mobile != nil
	done := make(chan struct{})
	go func() {
		defer close(done)
		paths, err := pick()
		var next *terminalBackgroundImage
		if err == nil && len(paths) != 0 {
			path := paths[0]
			if mobile {
				defer os.Remove(path) // The mobile picker provides a temporary copy.
			}
			var img image.Image
			img, err = store.ReadTerminalBackgroundImage(path)
			if err == nil && s != nil {
				err = s.SaveTerminalBackground(dark, img)
			}
			if err == nil {
				next = newTerminalBackgroundImage(img)
			}
		}
		a.update(func() {
			slot.busy = false
			switch {
			case errors.Is(err, store.ErrTerminalBackgroundImage):
				a.setNotice(notificationError, i18n.M("Choose a PNG, JPEG, WebP, GIF, BMP or TIFF image up to 32 MB and 40 megapixels."))
			case err != nil:
				a.setNotice(notificationError, i18n.M("Could not import the terminal background image."))
			case next != nil:
				slot.image = next
			}
		})
	}()
	return done
}

func (a *App) removeTerminalBackground(dark bool) {
	if a.store != nil {
		if err := a.store.SaveTerminalBackground(dark, nil); err != nil {
			a.setNotice(notificationError, i18n.M("Could not remove the terminal background image."))
			return
		}
	}
	a.terminalBackground.slot(dark).image = nil
}
