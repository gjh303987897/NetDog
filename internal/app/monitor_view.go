package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

func (a *App) monitorMenu(m *ui.Menu, id string) {
	open := a.toolPaneID(id, toolMonitor) != ""
	label := "Open system resources"
	if open {
		label = "Close system resources"
	}
	item := m.Item(a.T(label)).ID(label)
	if mods, key := shortcutKey(a.shortcuts()[domain.ShortcutMonitor]); key != ui.KeyUnknown {
		item.Shortcut(mods, key)
	}
	if item.Chosen() {
		if !open {
			a.SelectSession(id)
		}
		a.toggleSessionMonitor(id)
	}
}

func (a *App) monitorPanel(c *ui.Context, id string, colors theme.Palette) {
	paneID := a.toolPaneID(id, toolMonitor)
	state := a.monitorData[id]
	s := state.Snapshot
	panel := ui.Column(c.Key("system-monitor")).Fill().Background(colors.PanelRaised)
	if a.mobile != nil {
		a.panelIntro(c, panel)
	}
	panel.Children(func() {
		ui.Row(c).FillWidth().Padding(10, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("System monitor")).Bold().SingleLine().Shrink(1)
			ui.Spacer(c)
			if ui.ButtonBase(c).Label(a.T("Close monitor")).Tooltip(a.T("Close monitor")).KeepFocus().Size(26, 26).Radius(5).Children(func() {
				ui.Icon(c, iconClose).FontSize(12)
			}).Clicked() {
				if a.mobile != nil {
					a.ToggleMonitor()
				} else {
					a.closeToolPane(paneID)
					c.Invalidate()
				}
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		scroll := ui.Scroll(c).Label(a.T("System metrics")).Fill().Padding(12)
		if paneID != "" {
			scroll.TrackScroll(a.toolPanes[paneID].scroll).Focusable().FocusRing(false)
			a.toolPaneFocus(scroll, paneID)
		}
		scroll.Children(func() {
			ui.Column(c).FillWidth().Gap(12).Children(func() {
				if session, ok := a.session(id); ok {
					ui.Text(c, a.T("Current target: %s", session.Title)).FontSize(12).Bold()
				}
				if s.Hostname != "" {
					platform := map[string]string{"linux": "Linux", "darwin": "macOS", "windows": "Windows"}[s.Platform]
					ui.Text(c, s.Hostname+" · "+platform).FontSize(11).TextColor(c.Theme().TextMuted)
				}
				if state.Notice != "" {
					ui.Text(c, a.T(state.Notice)).FontSize(12).TextColor(c.Theme().TextMuted)
					return
				}
				a.monitorInventoryPicker(c, id, state)
				if state.InventoryKind != "" {
					a.monitorInventoryView(c, id, state)
					return
				}
				if state.Error != "" {
					ui.Text(c, a.T("Sampling failed")).FontSize(12).TextColor(c.Theme().Danger)
					ui.Text(c, a.T(state.Error)).FontSize(11).Selectable()
					if ui.Button(c, a.T("Retry monitoring")).Clicked() {
						a.stopMonitor(id)
						a.reconcileMonitor()
					}
				}
				if s.At.IsZero() {
					if state.Error == "" {
						ui.Text(c, a.T("Collecting metrics...")).FontSize(12).TextColor(c.Theme().TextMuted)
					}
					return
				}
				timeLabel := "Updated at %s"
				if state.Error != "" {
					timeLabel = "Last successful sample: %s"
				}
				ui.Text(c, a.T(timeLabel, s.At.Format("15:04:05"))).FontSize(10).TextColor(c.Theme().TextMuted)
				a.monitorCard(c, "CPU", func() {
					a.monitorUsage(c, "CPU utilization", s.CPU)
				})
				a.monitorCard(c, "Memory", func() {
					if s.Memory.Total == 0 {
						a.monitorUnavailable(c)
						return
					}
					used := s.Memory.Total - min(s.Memory.Available, s.Memory.Total)
					usage := domain.UsagePercent(used, s.Memory.Total)
					a.monitorUsage(c, "Memory utilization", &usage)
					ui.Text(c, a.T("Used %s / %s", formatBytes(int64(used)), formatBytes(int64(s.Memory.Total)))).FontSize(11)
				})
				a.monitorCard(c, "GPU", func() {
					if len(s.GPUs) == 0 {
						ui.Text(c, a.T("GPU telemetry is unavailable on this system.")).FontSize(11).TextColor(c.Theme().TextMuted)
					}
					for i, gpu := range s.GPUs {
						ui.Column(c.Key(fmt.Sprintf("gpu-%d", i))).FillWidth().Gap(5).Children(func() {
							ui.Text(c, gpu.Name).FontSize(12).Bold()
							if gpu.Utilization != nil {
								a.monitorUsage(c, "GPU utilization", gpu.Utilization)
							} else {
								ui.Text(c, a.T("GPU utilization unavailable")).FontSize(10).TextColor(c.Theme().TextMuted)
							}
							if gpu.MemoryTotal > 0 {
								ui.Text(c, a.T("VRAM %s / %s", formatBytes(int64(gpu.MemoryUsed)), formatBytes(int64(gpu.MemoryTotal)))).FontSize(11)
							}
							if gpu.Temperature != nil {
								ui.Text(c, fmt.Sprintf("%.0f °C", *gpu.Temperature)).FontSize(11)
							}
						})
					}
				})
				a.monitorCard(c, "Storage", func() {
					if len(s.Disks) == 0 {
						a.monitorUnavailable(c)
					}
					for i, disk := range s.Disks {
						ui.Column(c.Key(fmt.Sprintf("disk-%d", i))).FillWidth().Gap(5).Children(func() {
							ui.Text(c, disk.Mount).FontSize(12).Bold()
							if disk.Name != disk.Mount {
								ui.Text(c, disk.Name).FontSize(10).TextColor(c.Theme().TextMuted)
							}
							usage := domain.UsagePercent(disk.Used, disk.Total)
							a.monitorUsage(c, "Storage utilization", &usage)
							ui.Text(c, a.T("Used %s / %s", formatBytes(int64(disk.Used)), formatBytes(int64(disk.Total)))).FontSize(11)
						})
					}
				})
				a.monitorCard(c, "Network", func() {
					if len(s.Network) == 0 {
						a.monitorUnavailable(c)
					}
					for i, network := range s.Network {
						ui.Column(c.Key(fmt.Sprintf("net-%d", i))).FillWidth().Gap(5).Children(func() {
							ui.Text(c, network.Name).FontSize(12).Bold()
							ui.Text(c, a.T("Download %s · Upload %s", monitorRate(network.Download), monitorRate(network.Upload))).FontSize(11)
							ui.Text(c, a.T("Received %s · Sent %s", formatBytes(int64(network.Received)), formatBytes(int64(network.Sent)))).FontSize(10).TextColor(c.Theme().TextMuted)
						})
					}
				})
				a.monitorCard(c, "Disk I/O", func() {
					if len(s.DiskIO) == 0 {
						a.monitorUnavailable(c)
					}
					for i, disk := range s.DiskIO {
						ui.Column(c.Key(fmt.Sprintf("io-%d", i))).FillWidth().Gap(5).Children(func() {
							ui.Text(c, disk.Name).FontSize(12).Bold()
							ui.Text(c, a.T("Read %s · Write %s", monitorRate(disk.ReadRate), monitorRate(disk.WriteRate))).FontSize(11)
						})
					}
				})
				ui.Text(c, a.T("Read-only sampling · refreshes about every 3 seconds")).FontSize(10).TextColor(c.Theme().TextMuted)
			})
		})
	})
	if paneID != "" {
		a.trackToolFocus(panel, paneID)
		panel.ContextMenu(func(m *ui.Menu) {
			a.splitMenu(m, paneID)
			if m.Item(a.T("Close monitor")).Chosen() {
				a.closeToolPane(paneID)
			}
		})
	}
}

func (a *App) monitorCard(c *ui.Context, title string, body func()) {
	ui.Column(c.Key("metric-" + strings.ReplaceAll(title, " ", "-"))).FillWidth().
		Padding(10).Gap(8).Radius(8).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, a.T(title)).FontSize(12).Bold().TextColor(c.Theme().Accent)
		body()
	})
}

func (a *App) monitorUsage(c *ui.Context, label string, value *float64) {
	if value == nil {
		ui.Text(c, a.T("Waiting for a valid sample…")).FontSize(11).TextColor(c.Theme().TextMuted)
		return
	}
	ui.Text(c, fmt.Sprintf("%.1f%%", *value)).FontSize(20).Bold()
	workspaceProgress(c, a.T(label), *value/100, 150*time.Millisecond, true)
}

func (a *App) monitorUnavailable(c *ui.Context) {
	ui.Text(c, a.T("Not reported by this system.")).FontSize(11).TextColor(c.Theme().TextMuted)
}

func monitorRate(value *float64) string {
	if value == nil {
		return "—"
	}
	return formatBytes(int64(max(0, *value))) + "/s"
}
