package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/terminaloutput"
)

type terminalLensView struct {
	*terminaloutput.Lens
	open bool
}

func (a *App) terminalLensMenu(m *ui.Menu, id string, view *terminalLensView) {
	if view == nil {
		return
	}
	label := "Show Lens"
	if view.open {
		label = "Hide Lens"
	}
	if m.Item(a.T(label)).ID(label).Chosen() {
		a.SelectSession(id)
		view.open = !view.open
	}
}

func (a *App) terminalLensResult(c *ui.Context, lens *terminaloutput.Lens) {
	switch {
	case lens.Compose != nil:
		a.composePSResult(c, lens.Compose)
	case lens.Directory != nil:
		a.terminalDirectoryResult(c, lens.Directory)
	case lens.Filesystems != nil:
		a.terminalFilesystemResult(c, lens.Filesystems)
	case lens.Report != nil:
		a.terminalCommandReport(c, lens.Report)
	default:
		for _, row := range lens.Rows {
			ui.Text(c, row.Text(a.Locale())).FontSize(13).Selectable()
		}
	}
}

func (a *App) terminalDirectoryResult(c *ui.Context, result *terminaloutput.DirectoryListing) {
	if result.Columns != "" {
		ui.Text(c, result.Columns).Font("monospace").FontSize(13).FillWidth().Selectable()
		if result.Truncated {
			ui.Text(c, a.T("Showing the first 150 entries.")).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		return
	}
	if len(result.Entries) == 0 {
		ui.Text(c, a.T("No files")).FontSize(13)
		return
	}
	for index, entry := range result.Entries {
		if index != 0 {
			ui.Divider(c)
		}
		if entry.Heading != "" {
			terminalResultHeading(c, iconFolderClosed, entry.Heading, c.Theme().Accent)
			continue
		}
		nameColor := c.Theme().Text
		icon := iconFile
		switch entry.Mode[0] {
		case 'd':
			icon, nameColor = iconFolderClosed, c.Theme().Accent
		case 'l':
			icon, nameColor = iconLink, c.Theme().Accent
		case 'b', 'c':
			icon = iconDrive
		}
		ui.Row(c).Gap(7).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, icon).FontSize(15).TextColor(nameColor).Shrink(0).AccessHidden(true)
			ui.Text(c, entry.Name).Font("monospace").FontSize(13).TextColor(nameColor).Bold().Grow(1).MinWidth(0).Selectable()
		})
		ui.Row(c).Wrap().Gap(8).Children(func() {
			ui.Text(c, entry.Mode).Font("monospace").FontSize(12).Selectable()
			for _, detail := range []string{
				a.T("Owner: %s", entry.Owner), a.T("Group: %s", entry.Group),
				a.T("Size: %s", entry.Size), entry.Modified,
			} {
				ui.Text(c, detail).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
			}
			if entry.Inode != "" {
				ui.Text(c, a.T("Inode: %s", entry.Inode)).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
			}
			if entry.Blocks != "" {
				ui.Text(c, a.T("Blocks: %s", entry.Blocks)).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
			}
		})
	}
	if result.Truncated {
		ui.Text(c, a.T("Showing the first 150 entries.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
}

func terminalResultHeading(c *ui.Context, icon *ui.SVG, text string, color ui.Color) {
	ui.Row(c).Gap(7).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(color).Shrink(0).AccessHidden(true)
		ui.Text(c, text).FontSize(14).Bold().TextColor(color).Grow(1).MinWidth(0).Selectable()
	})
}

func (a *App) terminalFilesystemResult(c *ui.Context, result *terminaloutput.FilesystemUsage) {
	if result.Table != "" {
		ui.Text(c, result.Table).Font("monospace").FontSize(13).FillWidth().Selectable()
		if result.Truncated {
			ui.Text(c, a.T("Showing the first 150 entries.")).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		return
	}
	if len(result.Entries) == 0 {
		ui.Text(c, a.T("No filesystems listed.")).FontSize(13)
		return
	}
	if result.Units != "" {
		ui.Text(c, a.T("Reported units: %s", result.Units)).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	for index, entry := range result.Entries {
		if index != 0 {
			ui.Divider(c)
		}
		space := terminalCapacity{
			name: a.T("Disk space"), percentage: a.T("%d%% used", entry.Percent),
			percent: entry.Percent, hasPercent: entry.HasPercent,
		}
		inodes := terminalCapacity{
			name: a.T("Inodes"), percentage: a.T("%d%% inodes used", entry.InodePercent),
			percent: entry.InodePercent, hasPercent: entry.HasInodePercent,
		}
		if len(entry.Fields) != 0 {
			for index, value := range entry.Fields {
				ui.Text(c, result.Columns[index]+" · "+value).FontSize(12).Selectable()
			}
		} else {
			if entry.Mount != "" {
				terminalResultHeading(c, iconDrive, entry.Mount, c.Theme().Text)
			}
			for _, detail := range []string{entry.Source, entry.Type} {
				if detail != "" {
					ui.Text(c, detail).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
				}
			}
			space.total, space.used, space.available = entry.Total, entry.Used, entry.Available
			inodes.total, inodes.used, inodes.available = entry.Inodes, entry.InodesUsed, entry.InodesFree
		}
		a.terminalFilesystemCapacity(c, space)
		a.terminalFilesystemCapacity(c, inodes)
	}
	if result.Truncated {
		ui.Text(c, a.T("Showing the first 150 entries.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
}

type terminalCapacity struct {
	name, percentage, total, used, available string
	percent                                  int
	hasPercent                               bool
}

func (a *App) terminalFilesystemCapacity(c *ui.Context, capacity terminalCapacity) {
	if !capacity.hasPercent && capacity.total == "" && capacity.used == "" && capacity.available == "" {
		return
	}
	t := c.Theme()
	usedColor, percentageColor := t.Accent, t.Text
	availableColor := terminalReportTrack(c)
	switch {
	case capacity.percent >= 95:
		usedColor, percentageColor = t.Danger, t.Danger
	case capacity.percent >= 85:
		usedColor, percentageColor = t.Warning, t.Warning
	}
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, capacity.name).FontSize(12).Bold().Grow(1).MinWidth(0)
			if capacity.hasPercent {
				ui.Text(c, capacity.percentage).FontSize(12).Bold().TextColor(percentageColor).Selectable()
			}
		})
		if capacity.hasPercent {
			fraction := float64(max(0, min(100, capacity.percent))) / 100
			terminalReportBar(c, a.T("%s usage", capacity.name), fraction, usedColor, availableColor)
		}
		ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
			usedLabel, availableLabel := a.T("Used"), a.T("Available")
			if capacity.used != "" {
				usedLabel = a.T("Used: %s", capacity.used)
			}
			if capacity.available != "" {
				availableLabel = a.T("Available: %s", capacity.available)
			}
			if capacity.hasPercent || capacity.used != "" {
				terminalCapacityLegend(c, usedLabel, usedColor, capacity.hasPercent)
			}
			if capacity.hasPercent || capacity.available != "" {
				terminalCapacityLegend(c, availableLabel, availableColor, capacity.hasPercent)
			}
			if capacity.total != "" {
				ui.Text(c, a.T("Total: %s", capacity.total)).FontSize(12).TextColor(t.TextMuted).Selectable()
			}
		})
	})
}

func terminalCapacityLegend(c *ui.Context, label string, color ui.Color, swatch bool) {
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		if swatch {
			ui.Box(c).Size(8, 8).Shrink(0).Radius(2).Background(color).AccessHidden(true)
		}
		ui.Text(c, label).FontSize(12).Selectable()
	})
}

func (a *App) terminalCommandReport(c *ui.Context, report *terminaloutput.CommandReport) {
	if len(report.Rows) == 0 && report.Summary == nil {
		ui.Text(c, a.T("No results")).FontSize(13)
		return
	}
	if report.Summary != nil {
		a.terminalReportVisual(c, *report.Summary)
	}
	if len(report.Columns) != 0 {
		columns := make([]string, 0, len(report.Columns))
		for _, column := range report.Columns {
			columns = append(columns, a.T(column))
		}
		ui.Text(c, strings.Join(columns, " / ")).Bold().FontSize(13).TextColor(c.Theme().Accent)
	}
	for _, row := range report.Rows {
		if usage, ok := row.Visual.(terminaloutput.UsageVisual); ok && usage.Compared {
			ui.Text(c, a.T("Bars compare entries in the same parent directory.")).FontSize(12).TextColor(c.Theme().TextMuted)
			break
		}
	}
	for _, row := range report.Rows {
		if a.terminalReportVisual(c, row) {
			continue
		}
		if row.Heading != "" {
			ui.Text(c, row.Heading).Bold().FontSize(14).TextColor(c.Theme().Accent).Selectable()
			if row.Label == "" && row.Text == "" {
				continue
			}
		}
		color := c.Theme().Text
		switch row.Tone {
		case terminaloutput.ReportMuted:
			color = c.Theme().TextMuted
		case terminaloutput.ReportAccent:
			color = c.Theme().Accent
		case terminaloutput.ReportAdded:
			color = c.Theme().Success
		case terminaloutput.ReportRemoved:
			color = c.Theme().Danger
		case terminaloutput.ReportWarning:
			color = c.Theme().Warning
		}
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			if row.Label != "" {
				ui.Text(c, row.Label).Bold().Font("monospace").FontSize(12).TextColor(color).Selectable()
			}
			if row.Text != "" || row.Label == "" {
				text := row.Text
				if text == "" {
					text = " "
				}
				ui.Text(c, text).Grow(1).MinWidth(0).Font("monospace").FontSize(13).TextColor(color).Selectable()
			}
		})
	}
	if report.Total > len(report.Rows) {
		ui.Text(c, a.T("Showing %d of %d entries.", len(report.Rows), report.Total)).FontSize(12).TextColor(c.Theme().TextMuted)
	}
}

func (a *App) composePSResult(c *ui.Context, result *terminaloutput.ComposePSResult) {
	if result.Total == 0 {
		ui.Text(c, a.T("No containers listed.")).FontSize(13)
		return
	}
	ui.Text(c, a.T("Containers: %d", result.Total)).FontSize(12).TextColor(c.Theme().TextMuted)
	visible := 0
	for _, service := range result.Services {
		ui.Column(c.Key(service.Name)).FillWidth().MinWidth(0).Gap(6).PaddingY(4).Children(func() {
			terminalResultHeading(c, iconContainer, service.Name, c.Theme().Accent)
			for index, container := range service.Containers {
				ui.Column(c.Key(index)).FillWidth().MinWidth(0).Gap(3).Padding(8).Radius(5).
					Border(1, c.Theme().Border).Children(func() {
					ui.Text(c, container.Name).Bold().FontSize(13).Selectable()
					ui.Text(c, container.Image).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
					a.composeContainerStatus(c, container)
					if container.Ports != "" {
						ui.Text(c, a.T("Ports: %s", container.Ports)).FontSize(12).Selectable()
					}
				})
			}
		})
		visible += len(service.Containers)
	}
	if visible < result.Total {
		ui.Text(c, a.T("Showing the first 100 containers.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
}

func (a *App) composeContainerStatus(c *ui.Context, container terminaloutput.ComposeContainer) {
	var label string
	color := c.Theme().Text
	switch container.State {
	case terminaloutput.ComposeStatusRestarting:
		label, color = a.T("Restarting"), c.Theme().Warning
	case terminaloutput.ComposeStatusUnhealthy:
		label, color = a.T("Unhealthy"), c.Theme().Danger
	case terminaloutput.ComposeStatusFailedExit:
		label, color = a.T("Failed exit"), c.Theme().Danger
	case terminaloutput.ComposeStatusNormalExit:
		label, color = a.T("Exited normally"), c.Theme().TextMuted
	}
	status := container.Status
	if label != "" {
		status = label + " · " + status
	}
	ui.Text(c, status).FontSize(12).TextColor(color).Selectable()
}
