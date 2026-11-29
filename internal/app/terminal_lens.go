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

func (a *App) terminalLensPanel(c *ui.Context, id string, extra *terminalExtension) {
	view := extra.lens
	if view == nil || !view.open {
		return
	}
	panel := ui.Column(c.Key("terminal-lens-" + id)).FillWidth().MaxHeightPercent(48).Shrink(1).
		Padding(10).Gap(6).Background(c.Theme().Surface)
	a.panelIntro(c, panel)
	panel.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, view.Title).Bold().SingleLine().Grow(1).MinWidth(0)
			label := a.T("Hide Lens")
			if ui.ButtonBase(c).Label(label).Tooltip(label).KeepFocus().Size(26, 26).Radius(4).Children(func() {
				ui.Icon(c, iconClose).FontSize(12)
			}).Clicked() {
				view.open = false
			}
		})
		ui.Scroll(c).Label(view.Title).FillWidth().Height(180).Shrink(1).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				for _, row := range view.Rows {
					ui.Text(c, row.Text(a.Locale())).FontSize(12).Selectable()
				}
			})
		})
	})
}
