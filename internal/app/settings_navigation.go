package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/theme"
)

const settingsPageIntroDuration = 180 * time.Millisecond

func (a *App) settingsNavigation(c *ui.Context, colors theme.Palette, background ui.Color, main func()) {
	key, page := "main", main
	switch {
	case a.terminalBackground.settings:
		key, page = "background", func() { a.terminalBackgroundSettingsPage(c, background) }
	case a.settingsTelemetry:
		key, page = "telemetry", func() { a.terminalTelemetrySettingsPage(c, background) }
	case a.settingsOutput:
		key, page = "output", func() { a.terminalOutputSettingsPage(c, background) }
	case a.settingsShortcuts:
		key, page = "shortcuts", func() { a.shortcutsPage(c, colors) }
	case a.mobile != nil && a.Section == SectionKeychain:
		key, page = "keychain", func() { a.keychainPage(c, colors) }
	}
	dx := float32(28)
	if key == "main" {
		dx = -dx
	}
	if c.Direction() == ui.RightToLeft {
		dx = -dx
	}
	canvas := a.appCanvas(c, background)
	host := ui.Box(c.Key("settings-navigation")).Fill().Clip().Background(canvas)
	animate := motionEnabled(c)
	if animate {
		host.ChildExit(ui.Motion{X: -dx, Opacity: 0.80})
	} else {
		// Settle any outgoing snapshot as well as the incoming page.
		c.DisableAnimations()
	}
	host.Children(func() {
		view := ui.Box(c.Key(key)).Fill().Clip().Background(canvas)
		if animate {
			view.Transition(ui.ElementTransition{
				Position: true, Duration: settingsPageIntroDuration,
				Enter: &ui.Motion{X: dx, Opacity: 0.88},
				Exit:  &ui.Motion{Opacity: 0.80},
			})
		}
		view.Children(page)
	})
}
