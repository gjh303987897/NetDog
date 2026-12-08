package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/transport/proxmox"
)

func (a *App) proxmoxPowerLabel(action proxmox.PowerAction) string {
	switch action {
	case proxmox.PowerStart:
		return a.T("Start guest")
	case proxmox.PowerShutdown:
		return a.T("Shut down guest")
	default:
		return a.T("Reboot guest")
	}
}

func (a *App) proxmoxPowerControls(c *ui.Context, s *proxmoxSession, guest proxmox.Resource) {
	if guest.Template {
		return
	}
	ui.Column(c.Key("guest-power")).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.T("Power")).Bold()
		busy := a.proxmoxPowerBusy(s, guest.GuestKey())
		ui.Row(c).Wrap().Gap(6).Children(func() {
			for _, action := range []proxmox.PowerAction{proxmox.PowerStart, proxmox.PowerShutdown, proxmox.PowerReboot} {
				allowed := s.detail.canPower && !busy && action.Allowed(guest)
				if ui.Button(c.Key(action), a.proxmoxPowerLabel(action)).Height(44).Disabled(!allowed).Clicked() {
					s.confirmPower = action
				}
			}
		})
		switch {
		case busy && s.power[guest.GuestKey()] == nil:
			ui.Text(c, a.T("A power operation for this guest is being tracked in another tab.")).
				FontSize(12).TextColor(c.Theme().TextMuted)
		case !s.detail.permissionErr.Empty():
			ui.Text(c, s.detail.permissionErr.Text(a.Locale())).FontSize(12).TextColor(c.Theme().TextMuted)
		case !s.detail.permissionAt.IsZero() && !s.detail.canPower:
			ui.Text(c, a.T("Power controls need VM.PowerMgmt on this guest.")).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		if action := s.confirmPower; action != "" {
			ui.Column(c.Key("confirm")).FillWidth().Padding(10).Gap(6).Radius(8).Background(c.Theme().Surface).Children(func() {
				ui.Text(c, a.T("Confirm %s for %s on %s?", a.proxmoxPowerLabel(action), a.proxmoxResourceTitle(guest), guest.Node)).Bold()
				ui.Row(c).Wrap().Gap(6).Children(func() {
					if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
						s.confirmPower = ""
					}
					if ui.PrimaryButton(c, a.T("Confirm power action")).Height(44).
						Disabled(!s.detail.canPower || busy || !action.Allowed(guest)).Clicked() {
						a.submitProxmoxPower(s, guest, action)
					}
				})
			})
		}
	})
}

func (a *App) proxmoxPowerResult(c *ui.Context, s *proxmoxSession) {
	key := s.selected
	if s.logTask != nil {
		if operation := s.powerTask(s.logTask.UPID); operation != nil {
			key = operation.guest.GuestKey()
		}
	}
	if key == "" {
		key = s.powerFocus
	}
	p := s.power[key]
	if p == nil {
		return
	}
	ui.Column(c.Key("power-task")).Padding(6, 12).Gap(4).FillWidth().Background(c.Theme().Surface).Children(func() {
		ui.Text(c, a.proxmoxPowerLabel(p.action)+" · "+a.proxmoxResourceTitle(p.guest)).Bold().SingleLine()
		switch {
		case p.cancel != nil:
			ui.Text(c, a.T("Submitting power request…"))
		case p.uncertain:
			ui.Text(c, a.T("PVE did not confirm receipt of this power request. Check the task list and current guest state.")).FontSize(12)
		case p.status == nil:
			ui.Text(c, a.T("Power task submitted."))
		default:
			a.proxmoxTaskOutcome(c, *p.status)
			if p.status.ExitStatus == "OK" && strings.HasPrefix(p.task.Type, "ha") {
				ui.Text(c, a.T("HA accepted the request. The guest state may take time to change.")).FontSize(12)
			}
		}
		if p.cancel == nil {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				if p.task.UPID != "" && (s.logTask == nil || s.logTask.UPID != p.task.UPID) &&
					ui.Button(c, a.T("View power task log")).Height(36).Disabled(s.request != nil).Clicked() {
					a.openProxmoxTaskLog(s, p.task)
				}
				if p.pending() && ui.Button(c, a.T("Check power task")).Height(36).Disabled(s.request != nil).Clicked() {
					a.checkProxmoxPower(s, p)
				}
				if p.uncertain && !p.checked.IsZero() {
					if ui.Button(c, a.T("Dismiss unconfirmed result")).Height(36).Disabled(s.request != nil).Clicked() {
						delete(s.power, key)
					}
				} else if !p.pending() && ui.Button(c, a.T("Dismiss")).Height(36).Clicked() {
					delete(s.power, key)
				}
			})
		}
	})
}

func (a *App) proxmoxTaskOutcome(c *ui.Context, status proxmox.TaskStatus) {
	color, label := c.Theme().TextMuted, a.T("Running")
	if !status.Running() {
		switch {
		case status.ExitStatus == "OK":
			color, label = c.Theme().Success, a.T("Completed")
		case strings.HasPrefix(status.ExitStatus, "WARNINGS"):
			label = status.ExitStatus
		case status.ExitStatus == "" || status.ExitStatus == "unknown":
			label = a.T("Task result unavailable")
		default:
			color, label = c.Theme().Danger, a.T("Task failed: %s", status.ExitStatus)
		}
	}
	ui.Text(c, label).FontSize(12).TextColor(color)
}

func (a *App) openProxmoxTaskLog(s *proxmoxSession, task proxmox.Task) {
	s.showTasks = true
	s.tasks, s.taskFilter = nil, ""
	s.stopRefresh()
	a.loadProxmoxLog(s, task, 0)
}

func (a *App) proxmoxGuestAddresses(c *ui.Context, s *proxmoxSession, guest proxmox.Resource) {
	if guest.Status != "running" && !s.detail.addressesSeen {
		return
	}
	ui.Column(c.Key("guest-addresses")).FillWidth().Gap(6).Children(func() {
		if ui.Button(c, a.T("Discover guest IP addresses")).Height(44).
			Disabled(s.request != nil || guest.Status != "running").Clicked() {
			a.loadProxmoxAddresses(s, guest)
		}
		if !s.detail.addressesSeen {
			return
		}
		if len(s.detail.addresses) == 0 {
			ui.Text(c, a.T("No usable guest addresses were reported.")).TextColor(c.Theme().TextMuted)
		}
		for _, ip := range s.detail.addresses[:min(16, len(s.detail.addresses))] {
			ui.Row(c.Key(ip)).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, ip).Selectable()
				hosts := a.proxmoxAddressMatches(ip)
				if len(hosts) != 0 {
					ui.PopoverMenuButton(c, a.T("Link matching SSH host"), func(m *ui.Menu) {
						for _, host := range hosts {
							if m.Item(host.Label + " · " + host.Address()).ID(host.ID).Chosen() {
								a.linkProxmoxGuest(s, guest.GuestKey(), host.ID)
							}
						}
					}).Height(44)
				}
				if ui.Button(c, a.T("New SSH host from %s", ip)).Height(44).Clicked() {
					a.openHostEditor(domain.NormalizeHost(domain.Host{
						Protocol: domain.ProtocolSSH, Hostname: ip, Label: guest.Label(),
					}))
				}
			})
		}
	})
}

func (a *App) proxmoxDetailPanels(c *ui.Context, s *proxmoxSession, resource proxmox.Resource) {
	if resource.Type == "storage" {
		return
	}
	ui.Row(c).Wrap().Gap(6).Children(func() {
		for _, panel := range []struct{ key, label string }{
			{"history", "Historical metrics"}, {"snapshots", "Snapshots"}, {"backups", "Backups"},
		} {
			if panel.key != "history" && resource.GuestKey() == "" {
				continue
			}
			button := ui.Button(c.Key(panel.key), a.T(panel.label)).Height(44)
			if s.detail.panel == panel.key {
				button.Background(c.Theme().SurfacePressed)
			}
			if button.Clicked() {
				a.openProxmoxDetail(s, resource, panel.key, "hour")
			}
		}
	})
	switch s.detail.panel {
	case "history":
		a.proxmoxHistoryView(c, s, resource)
	case "snapshots":
		if len(s.detail.snapshots) == 0 && s.request == nil && s.notice.Empty() {
			ui.Text(c, a.T("No snapshots for this guest.")).TextColor(c.Theme().TextMuted)
		}
		for _, snapshot := range s.detail.snapshots {
			ui.Column(c.Key(snapshot.Name)).FillWidth().Padding(10).Gap(4).Radius(8).Background(c.Theme().Surface).Children(func() {
				ui.Text(c, snapshot.Name).Bold()
				if snapshot.Time > 0 {
					ui.Text(c, proxmoxDate(snapshot.Time)).FontSize(12).TextColor(c.Theme().TextMuted)
				}
				if snapshot.Description != "" {
					ui.Text(c, snapshot.Description).FontSize(12).Selectable()
				}
			})
		}
	case "backups":
		if s.detail.backup != nil {
			a.proxmoxBackupView(c, s, *s.detail.backup)
		}
	}
}

func proxmoxDate(seconds int64) string {
	return time.Unix(seconds, 0).Local().Format("2006-01-02 15:04")
}

func (a *App) proxmoxBackupView(c *ui.Context, s *proxmoxSession, detail proxmoxBackupDetails) {
	ui.Column(c.Key("backup-summary")).FillWidth().Padding(10).Gap(6).Radius(8).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, a.T("Latest visible backup")).Bold()
		inventory := detail.inventory
		switch {
		case inventory.Latest != nil:
			backup := inventory.Latest
			ui.Text(c, backup.Volume).Selectable()
			ui.Text(c, proxmoxDate(backup.Created)+" · "+formatBytes(backup.Size)).FontSize(12).TextColor(c.Theme().TextMuted)
		case inventory.Checked > 0:
			ui.Text(c, a.T("No backups found in the stores checked.")).TextColor(c.Theme().TextMuted)
		case inventory.Denied != 0:
			ui.Text(c, a.T("This token cannot read the backup stores checked.")).TextColor(c.Theme().TextMuted)
		default:
			ui.Text(c, a.T("No backup storage could be checked with this token.")).TextColor(c.Theme().TextMuted)
		}
		if inventory.Partial {
			ui.Text(c, a.T("Some backup stores could not be checked.")).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		ui.Text(c, a.T("Recent backup failures")).Bold()
		switch {
		case detail.failure != nil:
			task := *detail.failure
			ui.Text(c, proxmoxDate(task.StartTime)+" · "+task.Node).FontSize(12).TextColor(c.Theme().TextMuted)
			if ui.Button(c, a.T("View failed backup log")).Height(44).Disabled(s.request != nil).Clicked() {
				a.openProxmoxTaskLog(s, task)
			}
		case !detail.taskErr.Empty():
			ui.Text(c, detail.taskErr.Text(a.Locale())).TextColor(c.Theme().TextMuted)
		default:
			ui.Text(c, a.T("No recent backup failures were found in visible tasks.")).TextColor(c.Theme().TextMuted)
		}
	})
}

func (a *App) proxmoxHistoryView(c *ui.Context, s *proxmoxSession, resource proxmox.Resource) {
	ui.Row(c).Wrap().Gap(6).Children(func() {
		for _, period := range []struct{ key, label string }{{"hour", "1 hour"}, {"day", "1 day"}, {"week", "1 week"}} {
			button := ui.Button(c.Key(period.key), a.T(period.label)).Height(40)
			if s.detail.period == period.key {
				button.Background(c.Theme().SurfacePressed)
			}
			if button.Clicked() {
				a.openProxmoxDetail(s, resource, "history", period.key)
			}
		}
	})
	if s.request == nil && s.client != nil && !s.detail.historyRefresh.IsZero() {
		if delay := time.Until(s.detail.historyRefresh); delay > 0 {
			c.After(delay)
		} else {
			a.loadProxmoxHistory(s, resource, s.detail.period)
		}
	}
	if s.request != nil && s.detail.historyPeriod != s.detail.period {
		ui.Spinner(c.Key("history-loading")).Size(16, 16).Label(a.T("Working…"))
	}
	body := ui.Column(c.Key("history-body")).FillWidth().MinWidth(0).Gap(6)
	contentMotionFor(c, body, s.detail.historyPeriod, true, ui.Pose{Fade: .28}, 160*time.Millisecond)
	body.Children(func() {
		a.proxmoxHistoryCharts(c.Key(s.detail.historyPeriod), s, resource)
	})
}

func (a *App) proxmoxHistoryCharts(c *ui.Context, s *proxmoxSession, resource proxmox.Resource) {
	points := s.detail.history
	if len(points) == 0 {
		if s.request == nil && s.notice.Empty() {
			ui.Text(c, a.T("No historical metrics are available for this resource.")).TextColor(c.Theme().TextMuted)
		}
		return
	}
	percent := func(v float64) string { return fmt.Sprintf("%.1f%%", 100*v) }
	size := func(v float64) string { return formatBytes(int64(min(v, 1<<62))) }
	rate := func(v float64) string { return size(v) + "/s" }
	accent, second := c.Theme().Accent, c.Theme().Success
	a.proxmoxChart(c.Key("cpu"), "CPU", points, 1, percent, proxmoxSeries{"CPU", accent, func(p proxmox.HistoryPoint) *float64 { return p.CPU }})
	a.proxmoxChart(c.Key("mem"), "Memory", points, 0, size,
		proxmoxSeries{"Used", accent, func(p proxmox.HistoryPoint) *float64 { return p.Memory }},
		proxmoxSeries{"Total", second, func(p proxmox.HistoryPoint) *float64 { return p.TotalMem }})
	a.proxmoxChart(c.Key("net"), "Network", points, 0, rate,
		proxmoxSeries{"Received", accent, func(p proxmox.HistoryPoint) *float64 { return p.NetIn }},
		proxmoxSeries{"Sent", second, func(p proxmox.HistoryPoint) *float64 { return p.NetOut }})
	a.proxmoxChart(c.Key("disk"), "Root disk usage", points, 0, size,
		proxmoxSeries{"Used", accent, func(p proxmox.HistoryPoint) *float64 { return p.DiskUsed }},
		proxmoxSeries{"Total", second, func(p proxmox.HistoryPoint) *float64 { return p.DiskTotal }})
	if resource.Type == "node" {
		a.proxmoxChart(c.Key("wait"), "I/O delay", points, 1, percent, proxmoxSeries{"I/O delay", accent, func(p proxmox.HistoryPoint) *float64 { return p.IOWait }})
	} else {
		a.proxmoxChart(c.Key("disk-io"), "Disk I/O", points, 0, rate,
			proxmoxSeries{"Read", accent, func(p proxmox.HistoryPoint) *float64 { return p.DiskRead }},
			proxmoxSeries{"Write", second, func(p proxmox.HistoryPoint) *float64 { return p.DiskWrite }})
	}
	ui.Text(c, proxmoxDate(points[0].Time)+" — "+proxmoxDate(points[len(points)-1].Time)).FontSize(12).TextColor(c.Theme().TextMuted)
}

type proxmoxSeries struct {
	label string
	color ui.Color
	value func(proxmox.HistoryPoint) *float64
}

func (a *App) proxmoxChart(c *ui.Context, label string, points []proxmox.HistoryPoint, scale float64,
	format func(float64) string, series ...proxmoxSeries) {
	valid := func(value *float64) bool { return value != nil && *value >= 0 && !math.IsInf(*value, 0) }
	latest := make([]*float64, len(series))
	for i, line := range series {
		for _, point := range points {
			if value := line.value(point); valid(value) {
				latest[i] = value
				scale = max(scale, *value)
			}
		}
	}
	ui.Column(c).FillWidth().Padding(10).Gap(4).Radius(8).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, a.T(label)).Bold()
		ui.Row(c).Wrap().Gap(12).Children(func() {
			for i, line := range series {
				value := a.T("Unavailable")
				if latest[i] != nil {
					value = format(*latest[i])
				}
				if len(series) > 1 {
					value = a.T(line.label) + " " + value
				}
				ui.Row(c.Key(line.label)).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(line.color)
					ui.Text(c, value).FontSize(12)
				})
			}
		})
		if scale <= 0 {
			scale = 1
		}
		border := c.Theme().Border
		chart := ui.Box(c).FillWidth().Height(72).Clip()
		first, last := points[0].Time, points[len(points)-1].Time
		axis := updateTrendAxis(c, chart, first, last)
		chart.Draw(func(p *ui.Painter, bounds ui.Rect) {
			p.Line(bounds.X, bounds.Y+bounds.H-1, bounds.X+bounds.W, bounds.Y+bounds.H-1, 1, border)
			for _, line := range series {
				var prevX, prevY float32
				prevValid := false
				for _, point := range points {
					value := line.value(point)
					if !valid(value) {
						prevValid = false
						continue
					}
					x := axis.x(bounds, point.Time)
					y := bounds.Y + 2 + float32(1-*value/scale)*(bounds.H-4)
					if prevValid {
						p.Line(prevX, prevY, x, y, 1.5, line.color)
					} else {
						p.Fill(ui.Rect{X: x - 1, Y: y - 1, W: 2, H: 2}, line.color, 1)
					}
					if point.Time == last && axis.emphasis > 0 {
						p.Fill(ui.Rect{X: x - 2, Y: y - 2, W: 4, H: 4}, line.color.Alpha(axis.emphasis), 2)
					}
					prevX, prevY, prevValid = x, y, true
				}
			}
		})
	})
}
