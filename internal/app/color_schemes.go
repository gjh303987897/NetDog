package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

func schemeAppearance(scheme domain.ColorScheme, accent string, dark, glass bool) (*ui.Theme, theme.Palette) {
	if scheme == domain.ColorSchemeCustom {
		return theme.ForCustomScheme(accent, dark, glass)
	}
	return theme.ForScheme(scheme, dark, glass)
}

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
				previews[schemePreviewKey{preset.id, dark, glass}] = newSchemePreview(t, colors)
			}
		}
	}
	return previews
}()

func newSchemePreview(t *ui.Theme, colors theme.Palette) schemePreview {
	return schemePreview{colors: colors, accent: t.Accent, border: t.Border, strokes: t.TextMuted.Alpha(0.36)}
}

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
		a.customColorSchemeSetting(c.Key("custom-scheme"), current == domain.ColorSchemeCustom)
	})
	if next != current {
		_ = a.SetColorScheme(next)
		c.Invalidate()
	}
}

type customColorEditor struct {
	open, saveFailed bool
	color            ui.Color
}

func (a *App) customColorSchemeSetting(c *ui.Context, selected bool) {
	title := a.T("Custom color scheme")
	t := c.Theme()
	row := ui.Row(c).FillWidth().MaxWidth(612).MinWidth(0).Gap(9).Padding(8, 10).
		AlignItems(ui.Center).Radius(t.Radius+2).Background(t.Surface).Border(1, t.Border)
	if selected {
		row.BorderColor(t.Accent)
	}
	draft := ui.Local(row, "custom-color-editor", func() customColorEditor { return customColorEditor{} })
	row.Children(func() {
		value := domain.NormalizeCustomAccent(a.Settings.CustomAccent)
		color := t.Accent
		if value != "" {
			color = ui.Hex(value).Over(t.Surface)
		}
		ui.Box(c).Size(24, 24).Radius(7).Border(1, t.Border).Background(color).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).Bold()
			if selected {
				ui.Text(c, a.T("Active color scheme")).FontSize(11).TextColor(t.TextMuted)
			}
		})
		if ui.Button(c, a.T("Choose color")).MinHeight(44).Clicked() {
			if value != "" {
				color = ui.Hex(value)
			}
			*draft = customColorEditor{open: true, color: color}
			c.Invalidate()
		}
	})
	if draft.open {
		a.customColorSchemeDialog(c.Key("picker"), draft, title)
	}
}

func (a *App) customColorSchemeDialog(c *ui.Context, draft *customColorEditor, title string) {
	width, height := c.Size()
	top, right, bottom, left := c.SafeArea()
	bodyWidth := min(360, max(0, width-left-right-52))
	ui.Modal(c, &draft.open, func() {
		ui.Column(c).Width(bodyWidth).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(18).Bold()
			ui.Scroll(c).FillWidth().Shrink(1).MinHeight(0).MaxHeight(max(72, height-top-bottom-158)).
				Children(func() {
					ui.Column(c).FillWidth().MinWidth(0).Gap(10).Children(func() {
						if ui.ColorPicker(c.Key("accent"), &draft.color).FillWidth().MinWidth(0).Changed() {
							draft.saveFailed = false
							c.Invalidate()
						}
						value := customAccentHex(draft.color)
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							for _, dark := range []bool{false, true} {
								label := "Light"
								if dark {
									label = "Dark"
								}
								widgets, colors := theme.ForCustomScheme(value, dark, a.glassAppearance())
								preview := newSchemePreview(widgets, colors)
								ui.Column(c.Key(dark)).Basis(0).Grow(1).MinWidth(0).Gap(3).Children(func() {
									ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted)
									ui.Box(c).Height(46).FillWidth().Draw(preview.draw)
								})
							}
						})
					})
				})
			if draft.saveFailed {
				ui.Text(c, a.T("Could not save the color scheme.")).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Wrap().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).MinHeight(44).Clicked() {
					draft.open = false
				}
				if ui.PrimaryButton(c, a.T("Apply")).MinHeight(44).Clicked() {
					unlock := a.lockStateIfNeeded()
					err := a.setColorScheme(domain.ColorSchemeCustom, customAccentHex(draft.color))
					unlock()
					draft.saveFailed = err != nil
					draft.open = err != nil
					c.Invalidate()
				}
			})
		})
	}).Label(title)
}

func customAccentHex(color ui.Color) string {
	if color.A != 255 {
		return fmt.Sprintf("#%02x%02x%02x%02x", color.R, color.G, color.B, color.A)
	}
	return fmt.Sprintf("#%02x%02x%02x", color.R, color.G, color.B)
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
