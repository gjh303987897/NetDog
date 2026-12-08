package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

// ToggleSidebar remembers this device's navigation visibility without changing
// the current page, session, filters or split layout.
func (a *App) ToggleSidebar() error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.Settings.SidebarHidden = !a.Settings.SidebarHidden
	err := a.persist()
	a.refresh()
	return err
}

func (a *App) sidebarShortcutModifiers() ui.Modifiers {
	if a.macAppearance() {
		return ui.Super | ui.Shift
	}
	return ui.Ctrl | ui.Shift
}

func (a *App) sidebarToggleButton(c *ui.Context) {
	label := a.T("Hide sidebar")
	if a.Settings.SidebarHidden {
		label = a.T("Show sidebar")
	}
	button := ui.ButtonBase(c.Key("sidebar-toggle")).Label(label).Tooltip(label).
		Size(28, 28).Shrink(0).Radius(6).FocusRingOffset(-2).KeepFocus().
		Expanded(!a.Settings.SidebarHidden)
	a.shortcutHint(button, label, domain.ShortcutSidebar)
	if a.macAppearance() {
		button.Size(macTitleBarControlSize, macTitleBarControlSize)
	}
	if a.glassAppearance() && !a.macAppearance() {
		button.Size(32, 32).Radius(16)
		a.navigationFeedback(c, button, false)
	} else if button.Pressed() {
		button.Background(c.Theme().SurfacePressed)
	} else if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	if button.Children(func() {
		icon := ui.Icon(c, iconSidebar).FontSize(17)
		a.pressIconFeedback(c, button, icon)
	}).Clicked() {
		_ = a.ToggleSidebar()
		c.Invalidate()
	}
}
