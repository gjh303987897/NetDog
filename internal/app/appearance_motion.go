package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

const appearanceDuration = 250 * time.Millisecond

type appearanceFrame struct {
	theme  *ui.Theme
	colors theme.Palette
}

type appearanceMotion struct {
	from, current, target appearanceFrame
	started, sampled      time.Time
	scheme                domain.ColorScheme
	customAccent          string
}

func (a *App) viewAppearance(c *ui.Context) theme.Palette {
	a.ApplyAppearance()
	dark := c.Theme().Dark
	switch a.Settings.ThemeMode {
	case domain.ThemeLight:
		dark = false
	case domain.ThemeDark:
		dark = true
	}
	a.Dark = dark
	prefs := c.Preferences()
	widgets, colors := a.appearanceWithPreferences(dark, prefs)
	target := appearanceFrame{widgets, colors}
	motion := ui.Local(c.Root(), "appearance-motion", func() appearanceMotion {
		return appearanceMotion{target: target, current: target, scheme: a.themeScheme, customAccent: a.themeCustomAccent}
	})
	now := c.Now()
	if motion.target != target {
		if motion.target.theme.Dark != dark || motion.scheme != a.themeScheme || motion.customAccent != a.themeCustomAccent {
			motion.from, motion.started = motion.current, now
		} else {
			// Preference and style changes take effect immediately.
			motion.started = time.Time{}
		}
		motion.target, motion.scheme = target, a.themeScheme
		motion.customAccent = a.themeCustomAccent
		motion.sampled = time.Time{}
	}
	elapsed := now.Sub(motion.started)
	if motion.started.IsZero() || elapsed >= appearanceDuration || c.Instant() || prefs.ReduceMotion || prefs.HighContrast {
		motion.current = target
		motion.from, motion.started, motion.sampled = appearanceFrame{}, time.Time{}, time.Time{}
	} else {
		if motion.sampled != now {
			progress := ui.EaseInOut(float32(elapsed) / float32(appearanceDuration))
			motion.current = blendAppearance(motion.from, target, progress)
			motion.sampled = now
		}
		c.AnimationFrame()
	}
	c.SetTheme(motion.current.theme)
	a.syncWindowButtonsTheme(motion.current.theme.Dark)
	return motion.current.colors
}

func blendAppearance(from, to appearanceFrame, progress float32) appearanceFrame {
	if progress <= 0 {
		return from
	}
	old, next := from.theme, to.theme
	frame := *next
	mix := func(a, b ui.Color) ui.Color {
		if a == b {
			return a
		}
		return a.MixOklab(b, progress)
	}
	colors := theme.Palette{
		Sidebar:     mix(from.colors.Sidebar, to.colors.Sidebar),
		SidebarLine: mix(from.colors.SidebarLine, to.colors.SidebarLine),
		Panel:       mix(from.colors.Panel, to.colors.Panel),
		PanelRaised: mix(from.colors.PanelRaised, to.colors.PanelRaised),
	}
	frame.Background = mix(old.Background, next.Background)
	frame.Surface = mix(old.Surface, next.Surface)
	frame.SurfaceHover = mix(old.SurfaceHover, next.SurfaceHover)
	frame.SurfacePressed = mix(old.SurfacePressed, next.SurfacePressed)
	frame.Border = mix(old.Border, next.Border)
	frame.Accent = mix(old.Accent, next.Accent)
	frame.AccentHover = mix(old.AccentHover, next.AccentHover)
	frame.AccentPressed = mix(old.AccentPressed, next.AccentPressed)
	frame.InactiveAccent = mix(old.InactiveAccent, next.InactiveAccent)
	frame.Danger = mix(old.Danger, next.Danger)
	frame.Warning = mix(old.Warning, next.Warning)
	frame.Success = mix(old.Success, next.Success)
	frame.Selection = mix(old.Selection, next.Selection)
	frame.Focus = mix(old.Focus, next.Focus)
	frame.Scrollbar = mix(old.Scrollbar, next.Scrollbar)
	frame.Text = mix(old.Text, next.Text)
	frame.TextMuted = mix(old.TextMuted, next.TextMuted)
	frame.AccentText = mix(old.AccentText, next.AccentText)
	if old.Dark != next.Dark {
		// Interpolating opposite foregrounds through the changing canvas
		// would make text disappear around the middle of the transition.
		frame.Text, frame.TextMuted = next.Text, next.TextMuted
		if theme.ContrastRatio(old.Text, colors.Panel) > theme.ContrastRatio(next.Text, colors.Panel) {
			frame.Text, frame.TextMuted = old.Text, old.TextMuted
			frame.Dark = old.Dark
		}
		frame.AccentText = next.AccentText
		if theme.ContrastRatio(old.AccentText, frame.Accent) > theme.ContrastRatio(next.AccentText, frame.Accent) {
			frame.AccentText = old.AccentText
		}
	}
	return appearanceFrame{&frame, colors}
}
