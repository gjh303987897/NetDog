package terminal

import (
	"strings"

	"github.com/egoist/mygo/netdogterm/internal/vt"
	"github.com/egoist/mygo/ui"
)

// RowID identifies a row as it moves between the screen and scrollback.
type RowID struct{ value vt.RowID }

func (r RowID) IsZero() bool { return r == RowID{} }

type OutputRow struct {
	ID      RowID
	VT      string
	Wrapped bool
}

// OutputVersion changes when the emulator receives output or reflows rows.
func (t *Terminal) OutputVersion() uint64 { return t.outputVersion.Load() }

// OutputRows returns a bounded tail through the cursor on the main screen.
// It preserves the viewport and omits alternate screen data.
func (t *Terminal) OutputRows(maxRows, maxBytes int) []OutputRow {
	t.mu.Lock()
	defer t.mu.Unlock()
	term := t.term
	if term == nil || term.AltScreen() || t.held || maxRows <= 0 || maxBytes <= 0 {
		return nil
	}
	_, y := term.Cursor()
	end := term.ScrollbackRows() + y + 1
	lines := readLines(term, max(0, end-maxRows), end)
	t.historyRead = true
	start, size := len(lines), 0
	for start > 0 {
		size += len(lines[start-1].vt) + 1
		if size > maxBytes {
			break
		}
		start--
	}
	out := make([]OutputRow, 0, len(lines)-start)
	for _, line := range lines[start:] {
		out = append(out, OutputRow{RowID{line.id}, string(line.vt), line.wrap})
	}
	return out
}

// PaintRow supplies the geometry, raw text and current appearance of a row.
type PaintRow struct {
	Painter  *ui.Painter
	Bounds   ui.Rect
	Baseline float32 // relative to Bounds.Y
	Font     ui.Font
	FG, BG   ui.Color
	Text     string
}

// RowPainter is called with a nil row to check if an ID has a decoration.
// With a non-nil row it returns whether it drew the row in place of its text.
// It must not call back into the terminal.
type RowPainter func(RowID, *PaintRow) bool

func (v *view) readOutputRows(rs *vt.RenderState, draw RowPainter) {
	v.rowIDs = append(v.rowIDs[:0], make([]RowID, len(v.lines))...)
	v.rowText = append(v.rowText[:0], make([]string, len(v.lines))...)
	rs.Rows()
	for y := 0; y < len(v.lines) && rs.NextRow(); y++ {
		id := RowID{rs.RowID()}
		if id.IsZero() || !draw(id, nil) {
			continue
		}
		if text, safe := plainOutputRow(rs); safe {
			v.rowIDs[y], v.rowText[y] = id, text
		}
	}
}

func plainOutputRow(rs *vt.RenderState) (string, bool) {
	var text strings.Builder
	var graphemes []rune
	var lastStyle uint16
	for x, cell := range rs.RowCells() {
		if cell.Wide == vt.SpacerTail || cell.Wide == vt.SpacerHead {
			continue
		}
		if cell.Style != lastStyle {
			lastStyle = cell.Style
			if cell.Style != 0 && rs.CellStyle(x).Invisible {
				return "", false
			}
		}
		if cell.Grapheme {
			graphemes = rs.CellGraphemes(x, graphemes[:0])
			if len(graphemes) > 0 {
				for _, r := range graphemes {
					text.WriteRune(r)
				}
				continue
			}
		}
		if cell.Codepoint != 0 {
			text.WriteRune(cell.Codepoint)
		} else {
			text.WriteByte(' ')
		}
	}
	return strings.TrimRight(text.String(), " "), true
}
