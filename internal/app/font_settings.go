package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/fonts"
	"netdog/internal/i18n"
)

func interfaceFontFamily(choice domain.InterfaceFont) string {
	if choice == domain.InterfaceFontInter {
		if family, err := fonts.Inter(); err == nil {
			return family + ", system-ui"
		}
	}
	return ""
}

func terminalFontFamily(choice domain.TerminalFont) string {
	if choice == domain.TerminalFontJetBrainsMonoNL {
		if family, err := fonts.JetBrainsMonoNL(); err == nil {
			return family + ", monospace"
		}
	}
	return "monospace"
}

func (a *App) interfaceFontSetting(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.T("Interface font")).FontSize(13).Bold()
		choice := string(domain.NormalizeInterfaceFont(a.Settings.InterfaceFont))
		if a.selectValue(c.Key("interface-font-choice"), &choice, []string{"", string(domain.InterfaceFontInter)},
			[]string{"System default", "Inter"}, "Choose interface font").FillWidth().Changed() {
			font := domain.NormalizeInterfaceFont(domain.InterfaceFont(choice))
			if font == domain.InterfaceFontInter && interfaceFontFamily(font) == "" {
				a.setNotice(notificationError, i18n.M("Could not load the font %s.", "Inter"))
			} else {
				a.Settings.InterfaceFont = font
				_ = a.persist()
			}
			c.Invalidate()
		}
		a.bundledFontLicenses(c.Key("font-licenses"))
	})
}

func (a *App) terminalFontSetting(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.T("Terminal font")).FontSize(13).Bold()
		choice := string(domain.NormalizeTerminalFont(a.Settings.TerminalFont))
		if a.selectValue(c.Key("terminal-font-choice"), &choice, []string{"", string(domain.TerminalFontJetBrainsMonoNL)},
			[]string{"System default", "JetBrains Mono NL"}, "Choose terminal font").FillWidth().Changed() {
			font := domain.NormalizeTerminalFont(domain.TerminalFont(choice))
			family := terminalFontFamily(font)
			if font == domain.TerminalFontJetBrainsMonoNL && family == "monospace" {
				a.setNotice(notificationError, i18n.M("Could not load the font %s.", "JetBrains Mono NL"))
			} else if font != a.Settings.TerminalFont {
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
				})
			})
			if ui.Button(c, a.T("Close")).AlignSelf(ui.End).Clicked() {
				*open = false
			}
		})
	}).Label(title)
}
