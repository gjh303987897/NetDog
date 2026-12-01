package app

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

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
