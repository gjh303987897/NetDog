package app

import (
	"github.com/egoist/mygo/ui"
	"netdog/internal/domain"
	"netdog/internal/theme"
)

var colorSchemePresets = [...]struct {
	id   domain.ColorScheme
	name string
}{
	{domain.ColorSchemeDefault, "Default"},
	{domain.ColorSchemeGraphite, "Graphite"},
	{domain.ColorSchemeForest, "Forest"},
	{domain.ColorSchemeViolet, "Twilight"},
	{domain.ColorSchemeAmber, "Amber"},
	{domain.ColorSchemeOcean, "Ocean Blue"},
	{domain.ColorSchemeTeal, "Lagoon Teal"},
	{domain.ColorSchemeRose, "Rose Pink"},
	{domain.ColorSchemeTerracotta, "Terracotta"},
	{domain.ColorSchemeOlive, "Olive Green"},
}

type schemePreviewKey struct {
	scheme      domain.ColorScheme
	dark, glass bool
}

type schemePreview struct {
	colors                  theme.Palette
	accent, border, strokes ui.Color
}

// Derive the thumbnails from the same palettes used by the app, once for each appearance.
var schemePreviews = func() map[schemePreviewKey]schemePreview {
	previews := make(map[schemePreviewKey]schemePreview, len(colorSchemePresets)*4)
	for _, preset := range colorSchemePresets {
		for _, dark := range []bool{false, true} {
			for _, glass := range []bool{false, true} {
				t, colors := theme.ForScheme(preset.id, dark, glass)
				previews[schemePreviewKey{preset.id, dark, glass}] = schemePreview{
					colors: colors, accent: t.Accent, border: t.Border, strokes: t.TextMuted.Alpha(0.36),
				}
			}
		}
	}
	return previews
}()

func (a *App) colorSchemeSetting(c *ui.Context, panelRaised ui.Color) {
	t, prefs := c.Theme(), c.Preferences()
	scale := max(1, prefs.TextScale)
	cardWidth := float32(96)
	if a.mobile != nil {
		cardWidth = 116
	}
	cardWidth += 80 * (scale - 1)
	glass := a.glassAppearance()
	current := domain.NormalizeColorScheme(a.Settings.ColorScheme)
	next := current
	heading := a.T("Color scheme")
	ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
		ui.Text(c, heading).FontSize(13 * scale).Bold()
		ui.RadioGroup(c, func() {
			for _, preset := range colorSchemePresets {
				name := a.T(preset.name)
				selected := preset.id == current
				card := ui.RadioBase(c.Key(preset.id), &next, preset.id).Label(name).
					Column().AlignItems(ui.Stretch).Justify(ui.Start).
					Basis(cardWidth).Grow(1).Shrink(1).MinWidth(0).MaxWidth(max(164, cardWidth)).
					Gap(6).Padding(7).Radius(t.Radius + 2)
				fill, border := panelRaised, t.Border
				switch {
				case card.Pressed():
					fill = t.SurfacePressed
				case card.Hovered():
					fill = t.SurfaceHover
				case selected:
					fill = fill.Mix(t.Accent, 0.08)
				}
				if selected {
					border = t.Accent
					if prefs.HighContrast {
						border = t.Text
					}
				}
				card.Background(fill).Border(1, border)
				preview := schemePreviews[schemePreviewKey{preset.id, t.Dark, glass}]
				if preset.id == domain.ColorSchemeDefault && prefs.Accent.A != 0 &&
					(glass || a.mobile != nil && a.mobile.apple) {
					preview.accent = ui.RGB(prefs.Accent.R, prefs.Accent.G, prefs.Accent.B)
				}
				card.Children(func() {
					ui.Box(c).Height(46).FillWidth().Role(ui.RoleNone).Draw(func(p *ui.Painter, r ui.Rect) {
						preview.draw(p, r)
						if selected && r.W >= 32 {
							x, y := r.X+r.W-19, r.Y+4
							p.Fill(ui.Rect{X: x, Y: y, W: 15, H: 15}, t.Accent, 7.5)
							p.StrokePolyline([][2]float32{{x + 4, y + 8}, {x + 6.5, y + 10.5}, {x + 11, y + 5}}, 1.5, t.AccentText)
						}
					})
					ui.Text(c, name).MinWidth(0).FontSize(12 * scale).Bold().Role(ui.RoleNone)
				})
			}
		}).Label(heading).Row().Wrap().FillWidth().MaxWidth(612).Gap(8).AlignItems(ui.Stretch)
	})
	if next != current {
		_ = a.SetColorScheme(next)
		c.Invalidate()
	}
}

func (preview schemePreview) draw(p *ui.Painter, r ui.Rect) {
	p.Fill(r, preview.colors.Panel, 6)
	p.Stroke(r, preview.border, 6, 1)
	if r.W < 44 {
		return
	}
	sidebar := ui.Rect{X: r.X + 3, Y: r.Y + 3, W: r.W * 0.27, H: r.H - 6}
	p.Fill(sidebar, preview.colors.Sidebar, 4)
	p.Fill(ui.Rect{X: sidebar.X + 3, Y: r.Y + 8, W: sidebar.W - 6, H: 6}, preview.accent.Alpha(0.64), 3)
	p.Fill(ui.Rect{X: sidebar.X + 3, Y: r.Y + 20, W: sidebar.W * 0.5, H: 2}, preview.strokes, 1)
	p.Fill(ui.Rect{X: sidebar.X + 3, Y: r.Y + 28, W: sidebar.W * 0.5, H: 2}, preview.strokes, 1)

	x := sidebar.X + sidebar.W + 5
	width := r.X + r.W - x - 4
	p.Fill(ui.Rect{X: x, Y: r.Y + 9, W: min(width*0.55, 38), H: 3}, preview.strokes, 1.5)
	p.Fill(ui.Rect{X: x, Y: r.Y + 18, W: width, H: 23}, preview.colors.PanelRaised, 4)
	p.Fill(ui.Rect{X: x + 4, Y: r.Y + 22, W: min(width-8, 46), H: 2}, preview.strokes, 1)
	p.Fill(ui.Rect{X: x + 4, Y: r.Y + 30, W: min(width-8, 28), H: 7}, preview.accent, 3)
}
