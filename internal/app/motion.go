package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const navigationDuration = 180 * time.Millisecond

type navigationMotion struct {
	section Section
	started time.Time
}

// Keep the animation with the navigation container so changes inside the
// active page do not replay it. An empty destination is a live workspace.
func navigationPage(c *ui.Context, owner ui.Element, section Section, slide bool, draw func()) {
	motion := ui.Local(owner, "navigation-motion", func() navigationMotion {
		return navigationMotion{section: section}
	})
	now := c.Now()
	if motion.section != section {
		motion.section, motion.started = section, now
	}
	elapsed := now.Sub(motion.started)
	if section == "" || c.Instant() || c.Preferences().ReduceMotion || elapsed >= navigationDuration {
		motion.started = time.Time{}
	}
	if section == "" {
		draw()
		return
	}
	ui.Box(c.Key("navigation-page")).Fill().Clip().Children(func() {
		page := ui.Box(c.Key("navigation-page-content")).Fill()
		if !motion.started.IsZero() {
			progress := ui.EaseOut(float32(elapsed) / float32(navigationDuration))
			page.Opacity(0.76 + 0.24*progress)
			if slide {
				page.Translate(0, 7*(1-progress))
			}
			c.AnimationFrame()
		}
		page.Children(draw)
	})
}

func navigationSelectionMotion(c *ui.Context, item ui.Element) ui.Element {
	if !c.Preferences().ReduceMotion {
		item.Transition(ui.ElementTransition{Colors: true, Duration: navigationDuration})
	}
	return item
}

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
