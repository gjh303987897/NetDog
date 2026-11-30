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
	if lens.Compose != nil {
		a.composePSResult(c, lens.Compose)
		return
	}
	for _, row := range lens.Rows {
		ui.Text(c, row.Text(a.Locale())).FontSize(13).Selectable()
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
