package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Animate only the symbol, leaving the native material, hit target and layout
// fixed. A short, nonbouncing spring can reverse as soon as the press ends.
func (a *App) pressIconFeedback(c *ui.Context, button, icon ui.Element) {
	if !a.glassAppearance() {
		return
	}
	pose := ui.Pose{}
	if button.Pressed() && !c.Preferences().ReduceMotion {
		pose.Scale = 0.92
	}
	icon.AnimatePose(pose, ui.Animation{
		Spring: ui.SpringOptions{Duration: 180 * time.Millisecond},
	})
}

// A newly shown auxiliary panel settles into the content layer with a brief
// fade. Updates within it never replay the introduction. No exit copy is kept:
// closing must not delay input removal or a feature's cancellation policy.
// This is never applied to glass materials or to the terminal itself.
func (a *App) panelIntro(c *ui.Context, panel ui.Element) {
	if !a.glassAppearance() {
		return
	}
	introPose(c, panel, ui.Pose{Fade: 0.65}, 160*time.Millisecond)
}

// Animate the painted content from its entry pose while keeping layout fixed.
func introPose(c *ui.Context, element ui.Element, from ui.Pose, duration time.Duration) {
	entered := ui.Local(element, "intro-entered", func() bool { return false })
	pose := ui.Pose{}
	if !*entered {
		*entered = true
		if !c.Preferences().ReduceMotion && !c.Instant() {
			pose = from
			c.Invalidate()
		}
	}
	if c.Preferences().ReduceMotion {
		// Pose fades otherwise keep animating under Reduce Motion. Explicitly
		// settle this optional decoration, including preference changes mid-fade.
		element.Opacity(1)
		return
	}
	element.AnimatePose(pose, ui.Animation{Duration: duration})
}
