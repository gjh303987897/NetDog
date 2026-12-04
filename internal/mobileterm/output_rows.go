package mobileterm

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"netdog/internal/terminaloutput"
)

type outputRowID struct {
	generation uint64
	index      int
}

// The VT keeps line allocations as scrollback advances, even at capacity.
// A retained cell from the newest nonempty line measures rows discarded at
// the front. If the line is gone, discard the old row identities entirely.
type outputRowIndex struct {
	active                   bool
	generation               uint64
	base, count, anchorIndex int
	anchor                   *uv.Cell
}

func (s *Session) indexOutputRows() {
	i := &s.rowIndex
	if !i.active || s.vt.IsAltScreen() {
		return
	}
	back := s.vt.Scrollback()
	count := back.Len()
	if count < i.count || i.anchor != nil && count == back.MaxLines() {
		found := -1
		for row := min(i.anchorIndex, count-1); row >= 0; row-- {
			line := back.Line(row)
			if len(line) > 0 && &line[0] == i.anchor {
				found = row
				break
			}
		}
		if found < 0 {
			i.generation++
			i.base = 0
		} else {
			i.base += i.anchorIndex - found
		}
	}
	i.count, i.anchor, i.anchorIndex = count, nil, -1
	for row := count - 1; row >= 0; row-- {
		if line := back.Line(row); len(line) > 0 {
			i.anchor, i.anchorIndex = &line[0], row
			break
		}
	}
}

func (s *Session) OutputVersion() uint64 { return s.outputVersion.Load() }

func (s *Session) OutputRows() []terminaloutput.ScreenRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt.IsAltScreen() {
		return nil
	}
	if !s.rowIndex.active {
		s.rowIndex.active = true
		s.indexOutputRows()
	}
	end := s.rowIndex.count + s.vt.CursorPosition().Y + 1
	rows := make([]terminaloutput.ScreenRow, 0, min(end, terminaloutput.MaxScreenRows))
	size := 0
	for index := end - 1; index >= 0 && len(rows) < terminaloutput.MaxScreenRows; index-- {
		var text strings.Builder
		for x := range s.vt.Width() {
			cell := s.outputCell(x, index-s.rowIndex.count)
			if cell == nil || cell.Width != 0 && cell.Content == "" {
				text.WriteByte(' ')
			} else if cell.Width != 0 {
				text.WriteString(cell.Content)
			}
		}
		raw := strings.TrimRight(text.String(), " ")
		// A shell prompt's last space is significant. Its cursor column
		// also recovers the space when the emulator optimizes empty cells.
		if index == end-1 {
			columns := s.vt.CursorPosition().X
			if raw == "" || columns == 0 {
				continue
			}
			raw = raw + strings.Repeat(" ", max(0, columns-ansi.StringWidth(raw)))
		}
		size += len(raw) + 1
		if size > terminaloutput.MaxSnapshot {
			break
		}
		rows = append(rows, terminaloutput.ScreenRow{ID: s.terminalRowID(index), Text: raw})
	}
	for l, r := 0, len(rows)-1; l < r; l, r = l+1, r-1 {
		rows[l], rows[r] = rows[r], rows[l]
	}
	restoreOutputWraps(rows, s.output.String(), s.vt.Width())
	return rows
}

// The mobile VT exposes cells but does not identify soft wraps. Recover the
// wraps only where the visible rows match a complete line from the PTY stream.
// Stop at redraws or partial history that cannot be matched exactly.
func restoreOutputWraps(rows []terminaloutput.ScreenRow, history string, columns int) {
	history = strings.TrimSuffix(terminaloutput.TerminalText(history), "\n")
	for last := len(rows) - 1; last >= 0 && history != ""; {
		prefix, line, found := strings.CutLast(history, "\n")
		if !found {
			return // the first stream line could have been clipped
		}
		history = prefix
		tail := strings.TrimRight(rows[last].Text, " ")
		left, ok := strings.CutSuffix(strings.TrimRight(line, " "), tail)
		if !ok || tail == "" && left != "" {
			return
		}
		first := last
		var pads []int
		for left != "" && first > 0 {
			raw := rows[first-1].Text
			room := columns - ansi.StringWidth(raw)
			if room < 0 {
				return
			}
			withoutSpaces := strings.TrimRight(left, " ")
			padding := min(room, len(left)-len(withoutSpaces))
			// A wide glyph can wrap one column early. In that case the
			// empty cell on the previous row may not be a literal space.
			for ; padding >= 0; padding-- {
				if prefix, matched := strings.CutSuffix(left[:len(left)-padding], raw); matched {
					left = prefix
					break
				}
			}
			if padding < 0 || room-padding > 1 {
				return
			}
			first--
			pads = append(pads, padding)
		}
		if left != "" {
			return
		}
		for i, padding := range pads {
			row := &rows[last-1-i]
			row.Text += strings.Repeat(" ", padding)
			row.Wrapped = true
		}
		last = first - 1
	}
}

func (s *Session) outputCell(x, y int) *uv.Cell {
	if y < 0 {
		return s.vt.ScrollbackCellAt(x, s.rowIndex.count+y)
	}
	return s.vt.CellAt(x, y)
}

func (s *Session) terminalRowID(index int) outputRowID {
	return outputRowID{s.rowIndex.generation, s.rowIndex.base + index}
}
