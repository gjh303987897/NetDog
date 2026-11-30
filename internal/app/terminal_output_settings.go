package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/terminaloutput"
)

const settingsPageIntroDuration = 180 * time.Millisecond

func (a *App) terminalOutputSetting(c *ui.Context) {
	label := a.T("Show formatted command output")
	enabled := !a.Settings.TerminalOutputDisabled
	ui.Column(c.Key("terminal-formatted-output")).FillWidth().Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Switch(c, &enabled).Label(label).Changed() {
				_ = a.SetTerminalOutputEnabled(enabled)
			}
			ui.Text(c, label).Grow(1).MinWidth(0)
		})
		button := ui.Button(c, a.T("Format output by command"))
		if a.mobile != nil {
			button.Height(44)
		}
		if button.Clicked() {
			a.settingsOutput = true
		}
	})
}

func (a *App) terminalOutputSettingsPage(c *ui.Context, background ui.Color) {
	padding := float32(28)
	if a.mobile != nil {
		padding = 14
	}
	ui.Box(c.Key("terminal-output-settings")).Fill().MinHeight(0).Background(background).Clip().Children(func() {
		page := ui.Column(c.Key("page")).Fill().MinHeight(0)
		introPose(c, page, ui.Pose{X: 10, Fade: 0.12}, settingsPageIntroDuration)
		page.Children(func() { a.terminalOutputSettingsContent(c, padding) })
	})
}

func (a *App) terminalOutputSettingsContent(c *ui.Context, padding float32) {
	ui.Column(c.Key("header")).MaxWidth(680).FillWidth().Shrink(0).Padding(padding, padding, 10, padding).Gap(8).
		Children(func() {
			back := ui.Button(c, a.T("Back to settings"))
			if a.mobile != nil {
				back.Height(44)
			}
			if back.Clicked() {
				a.settingsOutput = false
			}
			ui.Text(c, a.T("Format output by command")).FontSize(24).Bold()
			if a.Settings.TerminalOutputDisabled {
				ui.Text(c, a.T("Formatted output is off. These choices apply when you turn it back on.")).
					FontSize(12).TextColor(c.Theme().TextMuted)
			}
			if a.saveErr != nil {
				ui.Text(c, a.T(a.saveErr.Error())).FontSize(12).TextColor(c.Theme().Danger)
			}
		})
	ui.Scroll(c.Key("commands")).Label(a.T("Format output by command")).FillWidth().Grow(1).MinHeight(0).
		Children(func() {
			ui.Column(c).MaxWidth(680).FillWidth().Padding(0, padding, padding, padding).Children(func() {
				for _, command := range terminaloutput.FormattedCommands() {
					ui.Divider(c).Background(c.Theme().Border)
					ui.Row(c.Key(command)).FillWidth().MinHeight(44).Gap(8).AlignItems(ui.Center).Children(func() {
						enabled := a.Settings.TerminalCommandOutputEnabled(command)
						label := ui.Text(c, command).Font("monospace").Grow(1).MinWidth(0)
						if !c.Preferences().HighContrast {
							muted := float32(0)
							if !enabled {
								muted = 1
							}
							muted = label.Animate("command-muted", muted, 140*time.Millisecond)
							label.TextColor(c.Theme().Text.Mix(c.Theme().TextMuted, muted))
						}
						if ui.Switch(c, &enabled).Label(a.T("Format output for %s", command)).Changed() {
							a.Settings.SetTerminalCommandOutputEnabled(command, enabled)
							_ = a.persist()
						}
					})
				}
			})
		})
}
