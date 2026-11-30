package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func TestGlassPressFeedbackKeepsHitTargetAndCanReverse(t *testing.T) {
	a := New()
	a.Settings.UIStyle = domain.UIStyleGlass
	clicks := 0
	tt := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.RGB(0, 0, 0))
		button := ui.ButtonBase(c).Label("Action").Size(40, 40)
		button.Children(func() {
			symbol := ui.Box(c).Size(20, 20).Background(ui.RGB(255, 255, 255))
			a.pressIconFeedback(c, button, symbol)
		})
		if button.Clicked() {
			clicks++
		}
	}, 80, 60)
	area := func() int {
		count := 0
		img := tt.Image()
		for y := 0; y < 40; y++ {
			for x := 0; x < 40; x++ {
				if img.RGBAAt(x, y).R > 128 {
					count++
				}
			}
		}
		return count
	}
	button, _ := tt.Find("Action")
	rest := area()
	x, y := button.X+button.W/2, button.Y+button.H/2
	tt.Press(x, y)
	tt.Advance(90 * time.Millisecond)
	pressed := area()
	if pressed >= rest {
		t.Fatal("press did not compress the symbol")
	}
	if got, _ := tt.Find("Action"); got != button {
		t.Fatal("press moved or resized the hit target")
	}
	// Cancel, then press again while the release is still moving.
	tt.Release(70, 50)
	tt.Advance(30 * time.Millisecond)
	tt.Frame()
	before := area()
	tt.Press(x, y)
	if area() != before {
		t.Fatal("reversing a press jumped to another pose")
	}
	tt.Advance(30 * time.Millisecond)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if area() != rest || tt.FramePending() {
		t.Fatal("Reduce Motion did not immediately settle the symbol")
	}
	tt.Release(x, y)
	if clicks != 1 {
		t.Fatalf("feedback changed click semantics: %d clicks", clicks)
	}
	tt.SetPreferences(ui.Preferences{})
	tt.Advance(time.Second)
	if area() != rest || tt.FramePending() {
		t.Fatal("released symbol did not come to rest")
	}
}

func TestPanelIntroIsFiniteAndDoesNotReplayOnUpdates(t *testing.T) {
	for _, tc := range []struct {
		name    string
		style   domain.UIStyle
		reduced bool
		instant bool
	}{
		{"glass", domain.UIStyleGlass, false, false},
		{"classic", domain.UIStyleClassic, false, false},
		{"reduced", domain.UIStyleGlass, true, false},
		{"instant", domain.UIStyleGlass, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			a.Settings.UIStyle = tc.style
			shown, text := false, "Panel"
			tt := ui.NewTesterWith(func(c *ui.Context) {
				c.Root().Background(ui.RGB(0, 0, 0))
				if tc.instant {
					c.DisableAnimations()
				}
				ui.Column(c).Fill().Children(func() {
					if shown {
						panel := ui.Column(c.Key("panel")).Size(160, 80).Background(ui.RGB(255, 255, 255))
						a.panelIntro(c, panel)
						panel.Children(func() { ui.Text(c, text) })
					}
				})
			}, 200, 100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.reduced}})
			sample := func() uint8 {
				t.Helper()
				p := tt.Image().RGBAAt(150, 70)
				if p.A != 255 {
					t.Fatal("panel fade exposed a transparent backing")
				}
				return p.R
			}
			shown = true
			tt.Frame()
			start := sample()
			animated := tc.style == domain.UIStyleGlass && !tc.reduced && !tc.instant
			if !animated {
				if start != 255 || tt.FramePending() {
					t.Fatal("static panel did not appear immediately")
				}
				return
			}
			if start == 0 || start == 255 || !tt.FramePending() {
				t.Fatalf("panel intro did not begin visibly: %d", start)
			}
			rect, _ := tt.Find(text)
			tt.Advance(80 * time.Millisecond)
			tt.Frame()
			middle := sample()
			if middle <= start || middle >= 255 {
				t.Fatalf("fade did not advance: start=%d middle=%d", start, middle)
			}
			if got, _ := tt.Find(text); got != rect {
				t.Fatal("fade moved or resized panel content")
			}
			text = "Updated metrics"
			tt.Frame()
			if sample() != middle {
				t.Fatal("content update replayed the intro")
			}
			tt.Advance(100 * time.Millisecond)
			if sample() != 255 || tt.FramePending() {
				t.Fatal("intro did not settle")
			}
			shown = false
			tt.Frame()
			if sample() != 0 || tt.HasText(text) || tt.FramePending() {
				t.Fatal("closed panel retained an exit copy")
			}
			shown = true
			tt.Frame()
			if sample() == 255 {
				t.Fatal("reopened panel did not introduce itself")
			}
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			if sample() != 255 || tt.FramePending() {
				t.Fatal("Reduce Motion left the intro running")
			}
			tt.SetPreferences(ui.Preferences{})
			if sample() != 255 || tt.FramePending() {
				t.Fatal("restoring motion replayed a finished intro")
			}
		})
	}
}

func TestGlassPanelsCanDismissDuringIntro(t *testing.T) {
	for _, kind := range []string{"monitor", "ffmpeg", "markdown"} {
		t.Run(kind, func(t *testing.T) {
			a := terminalOutputApp(t)
			a.Settings.UIStyle = domain.UIStyleGlass
			term := extensionTerminal(t, a, "one")
			label := ""
			stopped := false
			switch kind {
			case "monitor":
				seedMonitorPane(a, "one", func() { stopped = true })
				label = "Close monitor"
			case "ffmpeg":
				a.extension("one").FFmpeg = ffmpegTestProgress()
				label = "Show original terminal"
			case "markdown":
				if err := a.PreviewMarkdownText("one", "README.md", markdownFixture); err != nil {
					t.Fatal(err)
				}
				label = "Close preview"
			}
			tt := ui.NewTester(a.View, 1180, 760)
			tt.Advance(40 * time.Millisecond)
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find(label); ok {
				t.Fatal("dismissed panel still takes input")
			}
			if a.terminals["one"] != term || a.Active != "one" {
				t.Fatal("panel animation replaced or switched the terminal")
			}
			if kind == "monitor" && (!stopped || a.monitorRuns["one"] != nil) {
				t.Fatal("intro delayed monitor cancellation")
			}
			tt.Advance(time.Second)
			if _, ok := tt.Find(label); ok {
				t.Fatal("intro resurrected the dismissed panel")
			}
		})
	}
}

func TestTerminalResultIntroSettlesWhileFFmpegUpdates(t *testing.T) {
	a := New()
	t.Cleanup(a.CloseAll)
	extra := a.extension("one")
	restored := false
	tt := ui.NewTester(func(c *ui.Context) {
		a.terminalOutputView(c, "one", func(c *ui.Context) ui.Element {
			return ui.Box(c).Fill().Label("Original terminal")
		}, func() { restored = true })
	}, 520, 280)

	extra.FFmpeg = ffmpegTestProgress()
	tt.Frame()
	original, _ := tt.Find("Original terminal")
	result, shown := tt.Find("Formatted terminal output")
	if !shown || result != original || !tt.FramePending() {
		t.Fatal("result did not animate inside the original terminal viewport")
	}
	tt.Advance(200 * time.Millisecond)
	extra.FFmpeg.Time += 5
	tt.Frame()
	if !tt.HasText("00:00:35") || tt.FramePending() {
		t.Fatal("the progress update did not render at rest")
	}

	extra.rawOutput = true
	tt.Frame()
	extra.rawOutput = false
	tt.Frame()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if tt.FramePending() {
		t.Fatal("Reduce Motion did not settle a running intro")
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	if _, shown := tt.Find("Formatted terminal output"); shown || !restored {
		t.Fatal("dismissing the result did not immediately restore the terminal")
	}
}
