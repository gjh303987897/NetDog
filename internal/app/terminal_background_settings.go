package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/i18n"
)

func (a *App) terminalBackgroundSetting(c *ui.Context) {
	ui.Row(c.Key("terminal-background-setting")).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T("Background image")).Grow(1)
		if ui.Button(c, a.T("Customize background")).MinHeight(40).Clicked() {
			a.terminalBackground.settings = true
			a.terminalBackground.editingDark = a.Dark
			c.Invalidate()
		}
	})
}

func (a *App) terminalBackgroundSettingsPage(c *ui.Context, background ui.Color) {
	ui.Scroll(c.Key("terminal-background-page")).Fill().Background(a.appCanvas(c, background)).Children(func() {
		page := ui.Column(c).FillWidth().MaxWidth(680).Padding(16).Gap(14)
		a.backgroundForm(c, page, background)
		page.Children(func() {
			if ui.Button(c, a.T("Back to settings")).MinHeight(40).Clicked() {
				a.terminalBackground.settings = false
				c.Invalidate()
			}
			ui.Text(c, a.T("Background image")).FontSize(24).Bold()
			ui.Text(c, a.T("Choose a separate image for light and dark mode. Images stay on this device.")).TextColor(c.Theme().TextMuted)
			scope := "terminal"
			if a.Settings.TerminalBackgrounds.WholeApp {
				scope = "app"
			}
			if a.selectValue(c.Key("background-scope"), &scope, []string{"terminal", "app"},
				[]string{"Terminal only", "Entire app"}, "Background scope").FillWidth().MinHeight(40).Changed() {
				a.Settings.TerminalBackgrounds.WholeApp = scope == "app"
				a.saveBackgroundSettings(c)
			}
			mode := "light"
			if a.terminalBackground.editingDark {
				mode = "dark"
			}
			if a.selectValue(c.Key("background-appearance"), &mode, []string{"light", "dark"},
				[]string{"Light", "Dark"}, "Background appearance").FillWidth().MinHeight(40).Changed() {
				a.terminalBackground.editingDark = mode == "dark"
			}
			a.terminalBackgroundControls(c.Key(mode), a.terminalBackground.editingDark)
		})
	})
}

func (a *App) saveBackgroundSettings(c *ui.Context) {
	if err := a.persist(); err != nil {
		a.setNotice(notificationError, i18n.M("Could not save the background settings."))
	}
	c.Invalidate()
}

func (a *App) terminalBackgroundControls(c *ui.Context, dark bool) {
	slot := a.terminalBackground.slot(dark)
	settings := a.Settings.TerminalBackgrounds.For(dark)
	ui.Row(c.Key("background-actions")).FillWidth().Gap(8).Wrap().Children(func() {
		label := "Choose background image"
		if slot.image != nil {
			label = "Replace background image"
		}
		if slot.busy {
			label = "Importing image…"
		}
		if ui.PrimaryButton(c, a.T(label)).MinHeight(40).Disabled(a.terminalBackground.light.busy || a.terminalBackground.dark.busy).Clicked() {
			a.chooseTerminalBackground(dark)
		}
		if slot.image != nil && ui.Button(c, a.T("Use solid background")).MinHeight(40).Disabled(slot.busy).Clicked() {
			a.removeTerminalBackground(dark)
		}
	})
	if slot.image != nil {
		fit := "cover"
		if settings.Contain {
			fit = "contain"
		}
		fill := "Fill the terminal"
		if a.Settings.TerminalBackgrounds.WholeApp {
			fill = "Fill the window"
		}
		if a.selectValue(c.Key("background-fit"), &fit, []string{"cover", "contain"},
			[]string{fill, "Show entire image"}, "Image fit").FillWidth().MinHeight(40).Changed() {
			settings.Contain = fit == "contain"
			a.saveBackgroundSettings(c)
		}
		if a.Settings.TerminalBackgrounds.WholeApp &&
			a.backgroundStrengthSlider(c.Key("app-strength"), "App image strength", "App image strength: %.0f%%",
				&settings.AppStrength, settings.AppImageStrength()) {
			a.saveBackgroundSettings(c)
		}
		if a.backgroundStrengthSlider(c.Key("terminal-strength"), "Terminal image strength", "Terminal image strength: %.0f%%",
			&settings.Strength, settings.ImageStrength()) {
			a.saveBackgroundSettings(c)
		}
		protect := !settings.ProtectionDisabled
		ui.Row(c.Key("background-protection")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Prioritize readability")).Grow(1)
			if ui.Switch(c, &protect).Label(a.T("Prioritize readability")).Changed() {
				settings.ProtectionDisabled = !protect
				a.saveBackgroundSettings(c)
			}
		})
	}
	preview := a.terminalBackdrop(dark, c.Preferences().HighContrast)
	palette := terminalBackdropPalette(dark)
	font := terminalFontFamily(a.Settings.TerminalFont)
	ui.Text(c, a.T("Terminal background preview")).Bold().FontSize(13)
	if slot.image != nil && preview.image == nil {
		ui.Text(c, a.T("High contrast mode uses a solid background.")).FontSize(12).TextColor(c.Theme().TextMuted)
	} else if preview.image != nil && !settings.ProtectionDisabled {
		strength := int(preview.effectiveStrength(palette.Background, palette.Text)*100 + 0.5)
		if strength < settings.ImageStrength() {
			ui.Text(c, a.T("Readability protection reduces image strength to %d%%.", strength)).FontSize(12).TextColor(c.Theme().TextMuted)
		}
	}
	ui.Box(c.Key("background-preview")).FillWidth().Height(136).Radius(10).Clip().Draw(func(p *ui.Painter, r ui.Rect) {
		preview.paint(p, r, r, palette.Background, palette.Text)
		draw := func(x, y float32, text string, color ui.Color) {
			p.RichText(r.X+x, r.Y+y, 0, ui.Span{Text: text, Size: 13, Font: font, Color: color})
		}
		draw(14, 13, "user@host:~$", preview.muted())
		draw(126, 13, "ls -al", palette.Text)
		draw(14, 39, "drwxr-xr-x", palette.Text)
		draw(126, 39, "projects/", palette.Accent)
		draw(14, 61, "-rw-r--r--", palette.Text)
		draw(126, 61, "notes.md", palette.Text)
		p.Fill(ui.Rect{X: r.X + 14, Y: r.Y + 91, W: 104, H: 24}, palette.Selection.Over(palette.Background), 3)
		draw(20, 94, a.T("Selected text"), palette.Text)
	})
}

func (a *App) backgroundStrengthSlider(c *ui.Context, label, valueLabel string, setting *int, value int) bool {
	strength := float64(value)
	changed := false
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T(valueLabel, strength)).FontSize(13)
		if ui.Slider(c, &strength, 1, 100).Step(1).Label(a.T(label)).Grow(1).MinWidth(0).Changed() {
			*setting, changed = int(strength), true
		}
	})
	return changed
}
