//go:build !android && !ios

package app

import (
	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"

	"netdog/internal/terminaloutput"
)

func terminalScreenRows(term *terminal.Terminal) []terminaloutput.ScreenRow {
	rows := term.OutputRows(terminaloutput.MaxScreenRows, terminaloutput.MaxSnapshot)
	out := make([]terminaloutput.ScreenRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, terminaloutput.ScreenRow{ID: row.ID, Text: terminaloutput.TerminalText(row.VT), Wrapped: row.Wrapped})
	}
	return out
}

func (a *App) desktopCommandTerminal(c *ui.Context, id string, term desktopTerminal, workspace *ui.Rect) ui.Element {
	backdrop := a.terminalBackdrop(c.Theme().Dark, c.Preferences().HighContrast)
	var background terminal.BackgroundPainter
	if backdrop.image != nil {
		background = func(p *ui.Painter, pane ui.Rect, bg, fg ui.Color) {
			bounds := pane
			if workspace != nil {
				bounds = *workspace
			}
			backdrop.paint(p, pane, bounds, bg, fg)
		}
	}
	var draw terminal.RowPainter
	if lookup := a.terminalInlineLookup(id); lookup != nil {
		draw = func(key terminal.RowID, row *terminal.PaintRow) bool {
			format, ok := lookup(key)
			if !ok || row == nil {
				return ok
			}
			return drawInlineOutput(row.Painter, row.Bounds, row.Baseline, row.Font, row.FG, row.BG, row.Text, format)
		}
	}
	return terminal.ViewSurface(c, term.(*terminal.Terminal), draw, background)
}
