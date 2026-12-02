package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func (a *App) terminalTelemetrySetting(c *ui.Context) {
	button := ui.Button(c.Key("terminal-telemetry-settings"), a.T("Terminal metrics"))
	if a.mobile != nil {
		button.Height(44)
	}
	if button.Clicked() {
		a.settingsTelemetry = true
	}
}

func (a *App) terminalTelemetrySettingsPage(c *ui.Context, background ui.Color) {
	padding := float32(28)
	if a.mobile != nil {
		padding = 14
	}
	page := ui.Column(c.Key("terminal-telemetry-page")).Fill().MinHeight(0).Padding(padding).Gap(10).Background(background)
	introPose(c, page, ui.Pose{X: 10, Fade: 0.12}, settingsPageIntroDuration)
	page.Children(func() {
		back := ui.Button(c, a.T("Back to settings"))
		if a.mobile != nil {
			back.Height(44)
		}
		if back.Clicked() {
			a.settingsTelemetry = false
		}
		ui.Text(c, a.T("Terminal metrics")).FontSize(24).Bold()
		ui.Scroll(c.Key("metrics")).Label(a.T("Terminal metrics")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).MaxWidth(680).FillWidth().Gap(8).Children(func() {
				a.terminalTelemetrySettingsContent(c)
			})
		})
	})
}

func (a *App) terminalTelemetrySettingsContent(c *ui.Context) {
	prefs := a.Settings.TerminalTelemetry
	changed := false
	toggle := func(c *ui.Context, label string, enabled *bool) bool {
		toggled := false
		ui.Row(c).FillWidth().MinHeight(40).Gap(8).AlignItems(ui.Center).Children(func() {
			toggled = ui.Switch(c, enabled).Label(label).Changed()
			ui.Text(c, label).Grow(1).MinWidth(0)
		})
		return toggled
	}
	enabled := !prefs.Disabled
	if toggle(c.Key("enabled"), a.T("Show metrics in SSH terminals"), &enabled) {
		prefs.Disabled, changed = !enabled, true
	}
	ui.Row(c.Key("interval")).FillWidth().MinHeight(44).Gap(8).AlignItems(ui.Center).Children(func() {
		label := "Refresh interval"
		ui.Text(c, a.T(label)).Grow(1).MinWidth(0)
		interval := a.T("%d s", prefs.RefreshSeconds())
		var labels []string
		for _, seconds := range domain.TerminalTelemetryIntervals {
			labels = append(labels, a.T("%d s", seconds))
		}
		if ui.Select(c, &interval, labels).Label(a.T("Metric refresh interval")).MinWidth(96).Height(40).Changed() {
			for i, value := range labels {
				if interval == value {
					prefs.Seconds = domain.TerminalTelemetryIntervals[i]
					changed = true
					break
				}
			}
		}
	})
	ui.Text(c, a.T("Memory bandwidth requires hardware counters and may be unavailable.")).
		FontSize(12).TextColor(c.Theme().TextMuted)
	for _, entry := range terminalTelemetryMetrics {
		selected := prefs.Selection()&entry.metric != 0
		if toggle(c.Key(entry.metric), a.T(entry.label), &selected) {
			prefs.SetMetric(entry.metric, selected)
			changed = true
		}
	}
	if changed {
		a.Settings.TerminalTelemetry = prefs
		a.reconcileMonitor()
		_ = a.persist()
	}
	if a.saveErr != nil {
		ui.Text(c, a.T(a.saveErr.Error())).FontSize(12).TextColor(c.Theme().Danger)
	}
}
