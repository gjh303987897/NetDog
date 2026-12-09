package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/fonts"
	"netdog/internal/i18n"
)

var bundledFonts = []struct {
	choice domain.InterfaceFont
	label  string
	load   func() (string, error)
}{
	{domain.InterfaceFontInter, "Inter", fonts.Inter},
	{domain.InterfaceFontJetBrainsMonoNL, "JetBrains Mono NL", fonts.JetBrainsMonoNL},
	{domain.InterfaceFontSarasaFixedSC, "Sarasa Fixed SC", fonts.SarasaFixedSC},
	{domain.InterfaceFontNotoSansSC, "Noto Sans SC", fonts.NotoSansSC},
	{domain.InterfaceFontGeistSans, "Geist Sans", fonts.GeistSans},
	{domain.InterfaceFontGeistMono, "Geist Mono", fonts.GeistMono},
}

func bundledFontFamily(choice string) (family, label string, err error) {
	for _, font := range bundledFonts {
		if string(font.choice) == choice {
			family, err = font.load()
			return family, font.label, err
		}
	}
	return "", "", nil
}

func interfaceFontFamily(choice domain.InterfaceFont) string {
	if family, _, err := bundledFontFamily(string(choice)); err == nil && family != "" {
		return family + ", system-ui"
	}
	return ""
}

func terminalFontFamily(choice domain.TerminalFont) string {
	if family, _, err := bundledFontFamily(string(choice)); err == nil && family != "" {
		return family + ", monospace"
	}
	return "monospace"
}

func proportionalTerminalFont(choice domain.TerminalFont) bool {
	return choice == domain.TerminalFontInter || choice == domain.TerminalFontNotoSansSC || choice == domain.TerminalFontGeistSans
}

func (a *App) fontSettings(c *ui.Context) {
	ui.Column(c.Key("fonts")).FillWidth().Gap(10).Children(func() {
		choices := ui.Column(c).FillWidth().Gap(10)
		if a.mobile == nil {
			choices.Row()
		}
		choices.Children(func() {
			a.interfaceFontSetting(c.Key("interface-font"))
			a.terminalFontSetting(c.Key("terminal-font"))
		})
		if a.mobile == nil {
			size := float64(a.Settings.TerminalFontSize)
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Textf(c, a.T("Font size: %.0f"), size)
				if ui.Stepper(c, &size, 8, 32, 1).Label(a.T("Terminal font size")).Changed() {
					a.Settings.TerminalFontSize = float32(size)
					_ = a.persist()
				}
			})
		}
		a.bundledFontLicenses(c.Key("font-licenses"))
	})
}

func (a *App) selectFont(c *ui.Context, choice *string, label string) bool {
	values, labels := []string{""}, []string{"System default"}
	for _, font := range bundledFonts {
		values = append(values, string(font.choice))
		labels = append(labels, font.label)
	}
	return a.selectValue(c, choice, values, labels, label).FillWidth().Changed()
}

func (a *App) interfaceFontSetting(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
		ui.Text(c, a.T("Interface font")).FontSize(13).Bold()
		choice := string(domain.NormalizeInterfaceFont(a.Settings.InterfaceFont))
		if a.selectFont(c.Key("interface-font-choice"), &choice, "Choose interface font") {
			font := domain.NormalizeInterfaceFont(domain.InterfaceFont(choice))
			if _, label, err := bundledFontFamily(string(font)); err != nil {
				a.setNotice(notificationError, i18n.M("Could not load the font %s.", a.T(label)))
			} else {
				a.Settings.InterfaceFont = font
				_ = a.persist()
			}
			c.Invalidate()
		}
	})
}

func (a *App) terminalFontSetting(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
		ui.Text(c, a.T("Terminal font")).FontSize(13).Bold()
		choice := string(domain.NormalizeTerminalFont(a.Settings.TerminalFont))
		if a.selectFont(c.Key("terminal-font-choice"), &choice, "Choose terminal font") {
			font := domain.NormalizeTerminalFont(domain.TerminalFont(choice))
			if _, label, err := bundledFontFamily(string(font)); err != nil {
				a.setNotice(notificationError, i18n.M("Could not load the font %s.", a.T(label)))
			} else if font != a.Settings.TerminalFont {
				family := terminalFontFamily(font)
				a.Settings.TerminalFont = font
				for _, term := range a.terminals {
					term.SetFontFamily(family)
				}
				for _, pane := range a.fileManagers {
					if pane.terminal != nil {
						pane.terminal.SetFontFamily(family)
					}
				}
				_ = a.persist()
			}
			c.Invalidate()
		}
	})
}

func (a *App) bundledFontLicenses(c *ui.Context) {
	title := a.T("Bundled font licenses")
	button := ui.Button(c, title).AlignSelf(ui.Start)
	open := ui.Local(button, "open", func() bool { return false })
	if button.Clicked() {
		*open = true
	}
	ui.Modal(c, open, func() {
		width, height := c.Size()
		ui.Column(c).Width(min(580, max(0, width-64))).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			ui.Scroll(c).Height(min(420, height*0.55)).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					ui.Text(c, "Inter").Bold()
					ui.Text(c, fonts.InterLicense).Selectable()
					ui.Text(c, "JetBrains Mono NL").Bold()
					ui.Text(c, fonts.JetBrainsMonoNLLicense).Selectable()
					ui.Text(c, a.T("Sarasa Fixed SC")).Bold()
					ui.Text(c, fonts.SarasaFixedSCLicense).Selectable()
					ui.Text(c, "Noto Sans SC").Bold()
					ui.Text(c, fonts.NotoSansSCLicense).Selectable()
					ui.Text(c, "Geist Sans / Geist Mono").Bold()
					ui.Text(c, fonts.GeistLicense).Selectable()
				})
			})
			if ui.Button(c, a.T("Close")).AlignSelf(ui.End).Clicked() {
				*open = false
			}
		})
	}).Label(title)
}
