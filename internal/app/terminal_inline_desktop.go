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

func (a *App) desktopCommandTerminal(c *ui.Context, id string, term desktopTerminal) ui.Element {
	lookup := a.terminalInlineLookup(id)
	if lookup == nil {
		return desktopTerminalView(c, term)
	}
	return terminal.ViewRows(c, term.(*terminal.Terminal), func(key terminal.RowID, row *terminal.PaintRow) bool {
		format, ok := lookup(key)
		if !ok || row == nil {
			return ok
		}
		return drawInlineOutput(row.Painter, row.Bounds, row.Baseline, row.Font, row.FG, row.BG, row.Text, format)
	})
}
