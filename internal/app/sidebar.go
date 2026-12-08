package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func sidebarNavigationItem(c *ui.Context, id string, icon *ui.SVG, label string) ui.Element {
	t := c.Theme()
	const iconSize = 16
	padding, vertical := t.Space(2), t.Space(1.5)
	left, right := padding*2+iconSize, padding
	rtl := c.Direction() == ui.RightToLeft
	if rtl {
		left, right = right, left
	}
	// Keep MyGo's tree item, keyboard behavior and focus ring. The icon uses
	// a steady foreground so it stays legible as the highlight slides away.
	button := ui.SidebarItem(c, id, nil, label).Padding(vertical, right, vertical, left).TextColor(t.Text)
	ink := t.Accent
	if !c.WindowActive() {
		ink = t.InactiveAccent
	}
	return button.Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X + padding
		if rtl {
			x = r.X + r.W - padding - iconSize
		}
		p.Icon(icon, ui.Rect{X: x, Y: r.Y + (r.H-iconSize)/2, W: iconSize, H: iconSize}, ink)
	})
}

func drawSidebarSelection(c *ui.Context, navigation ui.Element, items []ui.Element, selected int) {
	motion := ui.Local(navigation, "selection-slide", func() valueMotion {
		return valueMotion{target: float32(selected)}
	})
	prefs := c.Preferences()
	pos := motion.update(c, float32(selected), navigationDuration, selected >= 0 && motion.target >= 0 && !prefs.HighContrast)
	if selected < 0 {
		return
	}
	t := c.Theme()
	fill := t.SurfacePressed
	if navigation.Focused() {
		fill = t.Selection
	}
	if prefs.HighContrast {
		fill = t.Text.Alpha(0.25)
	}
	if pos == float32(selected) {
		items[selected].Background(fill)
		return
	}
	first := int(pos)
	second := min(first+1, len(items)-1)
	from, to := items[first].LayoutBounds(), items[second].LayoutBounds()
	if from.H <= 0 || to.H <= 0 {
		items[selected].Background(fill)
		return
	}
	origin := navigation.LayoutBounds()
	fraction := pos - float32(first)
	marker := ui.Rect{
		X: from.X - origin.X,
		Y: from.Y - origin.Y + (to.Y-from.Y)*fraction,
		W: from.W,
		H: from.H + (to.H-from.H)*fraction,
	}
	items[selected].Background(ui.Transparent)
	navigation.Draw(func(p *ui.Painter, viewport ui.Rect) {
		marker := marker
		marker.X += viewport.X
		marker.Y += viewport.Y
		p.Clip(viewport, 0, func() { p.Fill(marker, fill, t.Radius) })
	})
}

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
