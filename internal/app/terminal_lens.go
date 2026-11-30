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

func (a *App) terminalLensMenu(m *ui.Menu, id string, extra *terminalExtension) {
	view := extra.lens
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
			ui.Text(c, entry.Heading).FontSize(14).Bold().TextColor(c.Theme().Accent).Selectable()
			continue
		}
		nameColor := c.Theme().Text
		if entry.Mode[0] == 'd' || entry.Mode[0] == 'l' {
			nameColor = c.Theme().Accent
		}
		ui.Text(c, entry.Name).Font("monospace").FontSize(13).TextColor(nameColor).Bold().Selectable()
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
		if len(entry.Fields) != 0 {
			for index, value := range entry.Fields {
				ui.Text(c, result.Columns[index]+" · "+value).FontSize(12).Selectable()
			}
		} else {
			if entry.Mount != "" {
				ui.Text(c, entry.Mount).Bold().FontSize(14).Selectable()
			}
			for _, detail := range []string{entry.Source, entry.Type} {
				if detail != "" {
					ui.Text(c, detail).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
				}
			}
			a.terminalUsageDetail(c, entry.Total, entry.Used, entry.Available)
			a.terminalUsageDetail(c, entry.Inodes, entry.InodesUsed, entry.InodesFree)
		}
		if entry.HasPercent {
			a.terminalUsageProgress(c, a.T("%d%% used", entry.Percent), entry.Percent)
		}
		if entry.HasInodePercent {
			a.terminalUsageProgress(c, a.T("%d%% inodes used", entry.InodePercent), entry.InodePercent)
		}
	}
	if result.Truncated {
		ui.Text(c, a.T("Showing the first 150 entries.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
}

func (a *App) terminalUsageDetail(c *ui.Context, total, used, free string) {
	if total == "" && used == "" && free == "" {
		return
	}
	ui.Row(c).Wrap().Gap(8).Children(func() {
		for _, item := range []struct{ label, value string }{
			{"Total: %s", total}, {"Used: %s", used}, {"Available: %s", free},
		} {
			if item.value != "" {
				ui.Text(c, a.T(item.label, item.value)).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
			}
		}
	})
}

func (a *App) terminalUsageProgress(c *ui.Context, label string, percent int) {
	color := c.Theme().Text
	switch {
	case percent >= 95:
		color = c.Theme().Danger
	case percent >= 85:
		color = c.Theme().Warning
	}
	ui.Text(c, label).FontSize(13).TextColor(color).Selectable()
	ui.Progress(c, float64(max(0, min(100, percent)))/100).Label(label).FillWidth()
}

func (a *App) terminalCommandReport(c *ui.Context, report *terminaloutput.CommandReport) {
	if len(report.Rows) == 0 {
		ui.Text(c, a.T("No results")).FontSize(13)
		return
	}
	if len(report.Columns) != 0 {
		columns := make([]string, 0, len(report.Columns))
		for _, column := range report.Columns {
			columns = append(columns, a.T(column))
		}
		ui.Text(c, strings.Join(columns, " / ")).Bold().FontSize(13).TextColor(c.Theme().Accent)
	}
	for _, row := range report.Rows {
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
			ui.Text(c, service.Name).Bold().FontSize(14).TextColor(c.Theme().Accent).Selectable()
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
