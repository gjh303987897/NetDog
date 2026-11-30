package app

import (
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
	default:
		for _, row := range lens.Rows {
			ui.Text(c, row.Text(a.Locale())).FontSize(13).Selectable()
		}
	}
}

func (a *App) terminalDirectoryResult(c *ui.Context, result *terminaloutput.DirectoryListing) {
	if result.Columns != "" {
		ui.Text(c, result.Columns).Font("monospace").FontSize(13).FillWidth().Selectable()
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
		})
	}
	if result.Truncated {
		ui.Text(c, a.T("Showing the first 150 entries.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
}

func (a *App) terminalFilesystemResult(c *ui.Context, result *terminaloutput.FilesystemUsage) {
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
		ui.Text(c, entry.Mount).Bold().FontSize(14).Selectable()
		ui.Text(c, entry.Source).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
		label := a.T("%d%% used", entry.Percent)
		color := c.Theme().Text
		switch {
		case entry.Percent >= 95:
			color = c.Theme().Danger
		case entry.Percent >= 85:
			color = c.Theme().Warning
		}
		ui.Text(c, label).FontSize(13).TextColor(color).Selectable()
		ui.Progress(c, float64(max(0, min(100, entry.Percent)))/100).Label(label).FillWidth()
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, detail := range []string{
				a.T("Total: %s", entry.Total), a.T("Used: %s", entry.Used), a.T("Available: %s", entry.Available),
			} {
				ui.Text(c, detail).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
			}
		})
	}
	if result.Truncated {
		ui.Text(c, a.T("Showing the first 150 entries.")).FontSize(12).TextColor(c.Theme().TextMuted)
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
