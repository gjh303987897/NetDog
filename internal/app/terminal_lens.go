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
	for _, row := range lens.Rows {
		ui.Text(c, row.Text(a.Locale())).FontSize(13).Selectable()
	}
}
