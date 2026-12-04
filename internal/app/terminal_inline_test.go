package app

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/terminaloutput"
)

func TestInlineDirectoryKeepsWholeEntriesInTheirOutputRows(t *testing.T) {
	const mode = "-rw-r--r-- 2 root wheel 150 Dec 1 10:21 "
	rows := []terminaloutput.ScreenRow{
		{ID: 1, Text: "dev$ ls -al"},
		{ID: 2, Text: "total 4"},
		{ID: 3, Text: mode + "研究报告-", Wrapped: true},
		{ID: 4, Text: "draft.pdf"},
		{ID: 5, Text: mode + ".hidden"},
		{ID: 6, Text: "dev$ "},
	}
	snapshot, offsets := terminaloutput.ScreenHistory(rows)
	lens := terminaloutput.InspectLens(snapshot)
	if lens == nil {
		t.Fatal("wrapped listing was not recognized")
	}
	decorations := inlineRows(rows, snapshot, offsets, lens)
	if len(decorations) != 4 {
		t.Fatalf("expected exactly the listing rows to be decorated: %+v", decorations)
	}
	for i, decoration := range decorations {
		if decoration.id != rows[i+1].ID || decoration.row.directory == nil {
			t.Fatalf("misplaced table row: %+v", decoration)
		}
	}
	header, start, continuation, next := decorations[0].row.directory, decorations[1].row.directory, decorations[2].row.directory, decorations[3].row.directory
	if header.entry != nil || start.part != 0 || continuation.part != 1 || start.entry != continuation.entry ||
		start.entry.Name != "研究报告-draft.pdf" || next.entry.Name != ".hidden" {
		t.Fatal("the listing header, wrapped filename, or next entry is misaligned")
	}
	labels := newDirectoryLabels(newTestApp())
	wide, narrow := header.table.columns(100, &labels), header.table.columns(35, &labels)
	if wide[directoryGroup] == 0 || narrow[directoryGroup] != 0 || narrow[directoryMode] == 0 || narrow[directorySize] == 0 {
		t.Fatalf("columns do not adapt to narrow panes: wide=%v narrow=%v", wide, narrow)
	}
	if next.table != header.table || start.table != header.table {
		t.Fatal("entries do not share column widths")
	}
	chunks := []string{directoryNamePart(start.entry.Name, 9, 0, 2), directoryNamePart(start.entry.Name, 9, 1, 2)}
	if !slices.Equal(chunks, []string{"研究报告-", "draft.pdf"}) {
		t.Fatalf("wide characters are split across cells: %q", chunks)
	}
	if !strings.HasSuffix(directoryNamePart(start.entry.Name, 7, 0, 1), "…") {
		t.Fatal("truncated filename has no ellipsis")
	}
}

func assertInlinePainting(t *testing.T, tt *ui.Tester, viewport ui.Rect, toggle func(), outputRows int) {
	t.Helper()
	if _, found := tt.Find("Formatted terminal output"); found {
		t.Fatal("a second view covered the terminal")
	}
	formatted := tt.Image()
	toggle()
	changed := countChangedTerminalRows(formatted, tt.Image(), viewport)
	if changed < outputRows*10 || changed > outputRows*24 {
		t.Fatalf("decoration changed %d pixel rows for %d output rows in %v", changed, outputRows, viewport)
	}
	toggle()
}

func countChangedTerminalRows(a, b *image.RGBA, r ui.Rect) int {
	changed := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		// Count interior differences, excluding borders and scrollbars.
		for x := int(r.X) + 8; x < int(r.X+r.W)-18; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				changed++
				break
			}
		}
	}
	return changed
}
