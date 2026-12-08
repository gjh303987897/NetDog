package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

var terminalTelemetryMetrics = []struct {
	metric domain.TerminalMetric
	label  string
}{
	{domain.TerminalMetricLatency, "SSH latency"},
	{domain.TerminalMetricCPU, "CPU utilization"},
	{domain.TerminalMetricMemory, "Memory usage"},
	{domain.TerminalMetricMemoryRead, "Memory read bandwidth"},
	{domain.TerminalMetricMemoryWrite, "Memory write bandwidth"},
	{domain.TerminalMetricDisk, "Disk usage"},
	{domain.TerminalMetricDiskRead, "Disk read speed"},
	{domain.TerminalMetricUpload, "Network upload speed"},
	{domain.TerminalMetricDownload, "Network download speed"},
}

func (a *App) terminalConnectionOverlay(c *ui.Context, id string) {
	prefs := a.Settings.TerminalTelemetry
	session := a.sshSessions[id]
	connected := a.sessionConns[id] != nil
	showLatency := prefs.Shows(domain.TerminalMetricLatency) && session != nil && len(session.latency) > 0
	showResources := connected && prefs.Shows(prefs.Selection()&^domain.TerminalMetricLatency)
	theme := c.Theme()
	ui.Row(c.Key("terminal-telemetry-anchor")).Absolute().Top(4).Bottom(0).Left(8).Right(8).ZIndex(1).
		Clip().PassThrough().Justify(ui.End).AlignItems(ui.Start).Children(func() {
		metrics := ui.Row(c.Key("terminal-telemetry")).PassThrough()
		contentMotionFor(c, metrics, id, showLatency || showResources, ui.Pose{Fade: .4}, 140*time.Millisecond)
		if !showLatency && !showResources {
			return
		}
		metrics.Role(ui.RoleGroup).Label(a.T("Terminal metrics")).
			Wrap().MinWidth(0).MaxWidthPercent(100).Shrink(1).AlignContent(ui.Start).AlignItems(ui.Center).
			Gap(2).Padding(2, 3).Radius(10).Border(1, theme.Border).Background(theme.Background).PassThrough().Children(func() {
			if showLatency {
				a.sshLatencyItems(c, session, connected)
			}
			if showResources {
				a.terminalTelemetryItems(c, prefs, a.monitorData[id].Telemetry)
			}
		})
	})
}

func (a *App) terminalTelemetryItems(c *ui.Context, prefs domain.TerminalTelemetry, snapshot domain.SystemSnapshot) {
	disk := terminalUsageDisk(snapshot.Disks)
	diskIO := terminalReadDisk(snapshot.DiskIO)
	network := terminalNetwork(snapshot.Network)
	for _, entry := range terminalTelemetryMetrics {
		if entry.metric == domain.TerminalMetricLatency || !prefs.Shows(entry.metric) {
			continue
		}
		label, value, device := "", "—", ""
		var usage *float64
		switch entry.metric {
		case domain.TerminalMetricCPU:
			label, usage = "CPU", snapshot.CPU
		case domain.TerminalMetricMemory:
			label = "RAM"
			if memory := snapshot.Memory; memory.Total > 0 {
				used := memory.Total - min(memory.Total, memory.Available)
				percent := domain.UsagePercent(used, memory.Total)
				usage = &percent
			}
		case domain.TerminalMetricMemoryRead:
			label, value = "RAM read", monitorRate(snapshot.Memory.ReadRate)
		case domain.TerminalMetricMemoryWrite:
			label, value = "RAM write", monitorRate(snapshot.Memory.WriteRate)
		case domain.TerminalMetricDisk:
			label, device = "Disk", disk.Mount
			if disk.Total > 0 {
				percent := domain.UsagePercent(disk.Used, disk.Total)
				usage = &percent
			}
		case domain.TerminalMetricDiskRead:
			label, value, device = "Disk read", monitorRate(diskIO.ReadRate), diskIO.Name
		case domain.TerminalMetricUpload:
			label, value, device = "Net ↑", monitorRate(network.Upload), network.Name
		case domain.TerminalMetricDownload:
			label, value, device = "Net ↓", monitorRate(network.Download), network.Name
		}
		if usage != nil {
			value = a.T("%.0f%%", *usage)
		}
		terminalResourceItem(c.Key(entry.metric), a.T(entry.label), a.T(label), value, device, usage)
	}
}

func terminalResourceItem(c *ui.Context, name, label, value, device string, usage *float64) {
	description := name + " · " + value
	if device != "" {
		label += " " + device
		description = name + " · " + device + " · " + value
	}
	t := c.Theme()
	terminalMetricItem(c, description, label, value, func() {
		if usage != nil {
			color := t.Accent
			if *usage >= 90 {
				color = t.Danger
			} else if *usage >= 75 {
				color = t.Warning
			}
			bar := ui.Box(c).Size(14, 4).Shrink(0).Radius(2).Background(t.Border).AccessHidden(true)
			target := float32(min(1, max(0, *usage/100)))
			fill := ui.Local(bar, "usage-fill", func() valueMotion { return valueMotion{target: target} })
			width := 14 * fill.update(c, target, 150*time.Millisecond, true)
			bar.Draw(func(p *ui.Painter, r ui.Rect) {
				r.W = width
				p.Fill(r, color, 2)
			})
		}
	}).IgnoreInput(true)
}

func terminalMetricItem(c *ui.Context, description, label, value string, indicator func()) ui.Element {
	item := ui.Row(c).Role(ui.RoleGroup).Label(description).Height(22).MinWidth(0).MaxWidthPercent(100).
		Gap(5).AlignItems(ui.Center).PaddingX(6)
	item.Children(func() {
		indicator()
		ui.Text(c, label).FontSize(11).TextColor(c.Theme().TextMuted).
			SingleLine().Ellipsis("…").MinWidth(0).MaxWidth(108).Shrink(1).AccessHidden(true)
		ui.Text(c, value).Font("monospace").FontSize(11).Bold().SingleLine().MinWidth(52).AccessHidden(true)
	})
	return item
}

func terminalUsageDisk(disks []domain.SystemDisk) domain.SystemDisk {
	var best domain.SystemDisk
	for _, disk := range disks {
		if disk.Total == 0 {
			continue
		}
		if disk.Mount == "/" {
			return disk
		}
		if disk.Total > best.Total || disk.Total == best.Total && disk.Mount < best.Mount {
			best = disk
		}
	}
	return best
}

func terminalReadDisk(disks []domain.SystemDiskIO) domain.SystemDiskIO {
	var best domain.SystemDiskIO
	for _, disk := range disks {
		if disk.ReadRate != nil && (best.ReadRate == nil || *disk.ReadRate > *best.ReadRate ||
			*disk.ReadRate == *best.ReadRate && disk.Name < best.Name) {
			best = disk
		}
	}
	return best
}

func terminalNetwork(interfaces []domain.SystemNetwork) domain.SystemNetwork {
	var best domain.SystemNetwork
	var bestRate float64
	for _, network := range interfaces {
		if network.Upload == nil && network.Download == nil {
			continue
		}
		var rate float64
		if network.Upload != nil {
			rate += *network.Upload
		}
		if network.Download != nil {
			rate += *network.Download
		}
		if best.Name == "" || rate > bestRate || rate == bestRate && network.Name < best.Name {
			best, bestRate = network, rate
		}
	}
	return best
}
