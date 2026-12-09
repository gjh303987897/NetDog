//go:build !android && !ios

package app

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTerminalWaterDrop(t *testing.T) {
	for _, mode := range []string{"hold", "release", "drag", "cancel", "remote mouse", "reduce motion"} {
		t.Run(mode, func(t *testing.T) {
			a := terminalOutputApp(t)
			term := extensionTerminal(t, a, "one")
			// Hide the cursor so only the ripple changes the sampled area.
			term.Feed([]byte("\x1b[?25l"))
			other := extensionTerminal(t, a, "two")
			other.Feed([]byte("\x1b[?25l"))
			tt := ui.NewTesterWith(func(c *ui.Context) {
				ui.Box(c).Fill().Children(func() {
					a.desktopCommandTerminal(c.Key("one"), "one", term, nil).Label("Left pane").
						Absolute().Left(0).Top(0).Size(240, 200)
					a.desktopCommandTerminal(c.Key("two"), "two", other, nil).Label("Right pane").
						Absolute().Left(240).Top(0).Size(240, 200)
				})
			}, 480, 200, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: mode == "reduce motion"}})
			if mode == "remote mouse" {
				term.Feed([]byte("\x1b[?1000h\x1b[?1006h"))
				tt.Frame()
			}
			// Keep the selection's row out of the comparison. Dragging may
			// highlight it, even though it must not draw a ripple.
			snapshot := func() []byte { return bytes.Clone(tt.Image().Pix[:480*4*88]) }
			before := snapshot()
			tt.Press(225, 100)
			tt.Advance(1499 * time.Millisecond)
			if !bytes.Equal(before, snapshot()) {
				t.Fatal("terminal changed before the hold elapsed")
			}
			switch mode {
			case "release":
				tt.Release(225, 100)
			case "drag":
				tt.Move(208, 100)
			case "cancel":
				tt.CancelPress()
			}
			tt.Advance(200 * time.Millisecond)
			if mode != "hold" {
				if !bytes.Equal(before, snapshot()) {
					after := tt.Image()
					for i := 0; i < len(before); i += 4 {
						if !bytes.Equal(before[i:i+4], after.Pix[i:i+4]) {
							t.Fatalf("a disallowed gesture changed (%d,%d): %v → %v", i/4%480, i/4/480, before[i:i+4], after.Pix[i:i+4])
						}
					}
				}
				return
			}
			during := tt.Image()
			if bytes.Equal(before, during.Pix[:len(before)]) {
				t.Fatal("the ripple did not appear at the end of the hold")
			}
			// The outer ring reaches the divider, but all pixels next door
			// stay untouched.
			for y := range 88 {
				start := during.PixOffset(240, y)
				end := start + 240*4
				if !bytes.Equal(before[start:end], during.Pix[start:end]) {
					t.Fatalf("the ripple crossed the divider at y=%d", y)
				}
			}
			changed := 0
			for y := 40; y < 88; y++ {
				start, end := during.PixOffset(164, y), during.PixOffset(240, y)
				for i := start; i < end; i += 4 {
					if !bytes.Equal(before[i:i+4], during.Pix[i:i+4]) {
						changed++
					}
				}
			}
			if changed < 200 {
				t.Fatalf("ripple around press covered only %d pixels", changed)
			}
			tt.Advance(3 * time.Second)
			if !bytes.Equal(before, snapshot()) {
				t.Fatal("the ripple did not clear or repeated while the button was held")
			}
			tt.Release(225, 100)
		})
	}
}
