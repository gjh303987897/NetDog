package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/terminaloutput"
)

func terminalReportBar(c *ui.Context, label string, fraction float64, fill, track ui.Color) {
	bar := ui.Progress(c, fraction).Label(label).Height(9).Radius(4.5).FillWidth().TextColor(fill).Background(track)
	if c.Preferences().HighContrast {
		bar.Border(1, c.Theme().Text)
	}
}

func terminalReportTrack(c *ui.Context) ui.Color {
	return c.Theme().Border.Mix(c.Theme().TextMuted, 0.45)
}

func terminalReportCard(c *ui.Context, body func()) {
	ui.Column(c).FillWidth().MinWidth(0).Gap(7).Padding(9).Radius(7).Border(1, c.Theme().Border).Children(body)
}

func terminalReportText(c *ui.Context, text string) {
	ui.Text(c, text).Font("monospace").FontSize(12).MinWidth(0).Selectable()
}

func (a *App) terminalReportVisual(c *ui.Context, row terminaloutput.ReportRow) bool {
	switch v := row.Visual.(type) {
	case terminaloutput.MemoryVisual:
		a.terminalMemoryReport(c, row, v)
	case terminaloutput.UsageVisual:
		a.terminalUsageReport(c, row, v)
	case *terminaloutput.PingVisual:
		a.terminalPingReport(c, v)
	case terminaloutput.DiffVisual:
		a.terminalDiffReport(c, row, v)
	case terminaloutput.ServiceVisual:
		a.terminalServiceReport(c, v)
	default:
		return false
	}
	return true
}

func (a *App) terminalMemoryReport(c *ui.Context, row terminaloutput.ReportRow, v terminaloutput.MemoryVisual) {
	t := c.Theme()
	name, label := a.T("Memory"), a.T("Available memory")
	if v.Swap {
		name, label = a.T("Swap space"), a.T("Swap used")
	}
	terminalReportCard(c, func() {
		terminalResultHeading(c, iconDrive, name, t.Text)
		if v.Empty {
			ui.Text(c, a.T("Swap total is zero.")).FontSize(12).TextColor(t.TextMuted)
		}
		if v.Scaled {
			ratio := a.T("%.1f%% of %s", v.Fraction*100, v.Total)
			if v.Rounded {
				ratio = a.T("≈%.1f%% of %s", v.Fraction*100, v.Total)
			}
			terminalReportBar(c, label, v.Fraction, t.Accent, terminalReportTrack(c))
			ui.Row(c).Wrap().Gap(10).Children(func() {
				if v.Swap {
					terminalCapacityLegend(c, a.T("Used: %s", v.Used), t.Accent, true)
					terminalCapacityLegend(c, a.T("Free: %s", v.Free), terminalReportTrack(c), true)
				} else {
					terminalCapacityLegend(c, a.T("Available: %s", v.Available), t.Accent, true)
					terminalCapacityLegend(c, a.T("Total minus available"), terminalReportTrack(c), true)
				}
				ui.Text(c, ratio).FontSize(12).TextColor(t.TextMuted).Selectable()
			})
		}
		terminalReportText(c, row.Text)
	})
}

func (a *App) terminalUsageReport(c *ui.Context, row terminaloutput.ReportRow, v terminaloutput.UsageVisual) {
	t := c.Theme()
	icon, name := iconDrive, row.Text
	if v.Subtotal {
		icon, name = iconFolderClosed, a.T("Subtotal for %s", name)
	} else if v.Total {
		name = a.T("Total")
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				ui.Icon(c, icon).FontSize(14).TextColor(t.Accent).Shrink(0).AccessHidden(true)
				terminalReportText(c, name)
			})
			ui.Text(c, row.Label).Bold().Font("monospace").FontSize(12).Selectable()
		})
		if v.Compared {
			terminalReportBar(c, a.T("Size comparison for %s", row.Text), v.Fraction, t.Accent, terminalReportTrack(c))
		}
	})
}

func (a *App) terminalPingReport(c *ui.Context, v *terminaloutput.PingVisual) {
	t := c.Theme()
	lossColor := terminalReportTrack(c)
	if v.Loss > 0 {
		lossColor = t.Warning
	}
	if v.Loss == 1 {
		lossColor = t.Danger
	}
	terminalReportCard(c, func() {
		terminalResultHeading(c, iconPorts, a.T("Packet delivery"), t.Text)
		terminalReportBar(c, a.T("Packets received"), 1-v.Loss, t.Success, lossColor)
		ui.Row(c).Wrap().Gap(10).Children(func() {
			terminalCapacityLegend(c, a.T("Received: %d / %d", v.Received, v.Sent), t.Success, true)
			terminalCapacityLegend(c, a.T("Packet loss: %s", v.LossText), lossColor, true)
		})
		if v.RTT != "" {
			terminalReportText(c, v.RTT)
		}
		if v.Details != "" {
			terminalReportText(c, v.Details)
		}
	})
}

func (a *App) terminalDiffReport(c *ui.Context, row terminaloutput.ReportRow, v terminaloutput.DiffVisual) {
	t := c.Theme()
	if v.Stat {
		if row.Heading != "" {
			terminalResultHeading(c, iconFile, row.Heading, t.Accent)
		} else {
			ui.Row(c).FillWidth().Gap(7).Children(func() {
				ui.Icon(c, iconFile).FontSize(14).TextColor(t.TextMuted).Shrink(0).AccessHidden(true)
				terminalReportText(c, row.Text)
			})
		}
		return
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(5).Children(func() {
		terminalResultHeading(c, iconFile, row.Text, t.Text)
		if v.Binary {
			ui.Text(c, a.T("Binary file")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Row(c).Wrap().Gap(10).Children(func() {
			terminalCapacityLegend(c, a.T("Added: +%d", v.Added), t.Success, true)
			terminalCapacityLegend(c, a.T("Removed: −%d", v.Removed), t.Danger, true)
		})
		if v.Scale <= 0 || v.Added == 0 && v.Removed == 0 {
			return
		}
		label := a.T("Changed lines in %s, +%d and −%d", row.Text, v.Added, v.Removed)
		a.drawTerminalDiffBar(c, label, float64(v.Added)/v.Scale, float64(v.Removed)/v.Scale)
	})
}

func (a *App) drawTerminalDiffBar(c *ui.Context, label string, added, removed float64) {
	t := c.Theme()
	track := terminalReportTrack(c)
	bar := ui.Box(c).FillWidth().Height(9).Role(ui.RoleImage).Label(label).Radius(4.5).Clip()
	if c.Preferences().HighContrast {
		bar.Border(1, t.Text)
	}
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, track, 0)
		width := r.W * float32(added)
		if width > 0 {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: width, H: r.H}, t.Success, 0)
		}
		if removedWidth := r.W * float32(removed); removedWidth > 0 {
			p.Fill(ui.Rect{X: r.X + width, Y: r.Y, W: removedWidth, H: r.H}, t.Danger, 0)
		}
	})
}

func (a *App) terminalServiceReport(c *ui.Context, v terminaloutput.ServiceVisual) {
	t := c.Theme()
	ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
		if v.Unit != "" {
			terminalResultHeading(c, iconSettings, v.Unit, t.Text)
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			if v.Active != "" {
				icon, color := iconMinus, t.TextMuted
				switch v.Active {
				case "active":
					icon, color = iconCheck, t.Success
				case "failed":
					icon, color = iconAlert, t.Danger
				case "activating", "deactivating", "reloading", "maintenance", "refreshing":
					icon, color = iconAlert, t.Warning
				}
				state := v.Active
				if v.Sub != "" {
					state += " (" + v.Sub + ")"
				}
				a.terminalServiceBadge(c, icon, a.T("Active state: %s", state), color)
			}
			if v.FileState != "" {
				a.terminalServiceBadge(c, iconFile, a.T("Unit file state: %s", v.FileState), t.Text)
			}
			if v.Load != "" {
				ui.Text(c, a.T("Load: %s", v.Load)).FontSize(12).TextColor(t.TextMuted).Selectable()
			}
			if v.Preset != "" {
				ui.Text(c, a.T("Preset: %s", v.Preset)).FontSize(12).TextColor(t.TextMuted).Selectable()
			}
		})
		for _, detail := range []string{v.Description, v.Details} {
			if strings.TrimSpace(detail) != "" {
				terminalReportText(c, detail)
			}
		}
	})
}

func (a *App) terminalServiceBadge(c *ui.Context, icon *ui.SVG, label string, color ui.Color) {
	t := c.Theme()
	ui.Row(c).Gap(5).AlignItems(ui.Center).Radius(5).Padding(3, 6).Border(1, t.Border).Children(func() {
		ui.Icon(c, icon).FontSize(13).TextColor(color).Shrink(0).AccessHidden(true)
		ui.Text(c, label).FontSize(12).TextColor(t.Text).Selectable()
	})
}
