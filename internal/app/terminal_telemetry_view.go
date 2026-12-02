package app

import (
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

func (a *App) terminalTelemetryView(c *ui.Context, id string, latency bool) {
	prefs := a.Settings.TerminalTelemetry
	if a.sessionConns[id] == nil || !prefs.Shows(prefs.Selection()&^domain.TerminalMetricLatency) {
		return
	}
	top := float32(4)
	if session := a.sshSessions[id]; latency && session != nil && len(session.latency) > 0 {
		top = 34
	}
	snapshot := a.monitorData[id].Telemetry
	disk := terminalUsageDisk(snapshot.Disks)
	diskIO := terminalReadDisk(snapshot.DiskIO)
	network := terminalNetwork(snapshot.Network)
	ui.Row(c.Key("terminal-telemetry")).Absolute().Top(top).Bottom(0).Left(8).Right(8).ZIndex(1).
		Clip().IgnoreInput(true).Gap(5).Wrap().AlignContent(ui.Start).Justify(ui.End).Children(func() {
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
			a.terminalTelemetryChip(c.Key(entry.metric), a.T(entry.label), a.T(label), value, device, usage)
		}
	})
}

func (a *App) terminalTelemetryChip(c *ui.Context, name, label, value, device string, usage *float64) {
	description := name + " · " + value
	if device != "" {
		label += " " + device
		description = name + " · " + device + " · " + value
	}
	t := c.Theme()
	ui.Row(c).Role(ui.RoleGroup).Label(description).Height(24).MaxWidth(192).Gap(5).
		AlignItems(ui.Center).PaddingX(7).Radius(12).Border(1, t.Border).
		Background(t.Background).Children(func() {
		if usage != nil {
			color := t.Accent
			if *usage >= 90 {
				color = t.Danger
			} else if *usage >= 75 {
				color = t.Warning
			}
			ui.Box(c).Size(14, 4).Shrink(0).Radius(2).Background(t.Border).AccessHidden(true).Children(func() {
				ui.Box(c).Width(14 * float32(*usage/100)).Height(4).Radius(2).Background(color)
			})
		}
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine().MinWidth(0).Shrink(1).AccessHidden(true)
		ui.Text(c, value).Font("monospace").FontSize(11).Bold().SingleLine().Shrink(0).AccessHidden(true)
	})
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
