package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func (a *App) macAppearance() bool { return a.windowPlatform == "darwin" }

func (a *App) glassAppearance() bool {
	if a.mobile != nil && a.mobile.apple {
		// iOS uses the host UIKit material through mobileGlass.
		return false
	}
	return domain.ResolveUIStyle(a.Settings.UIStyle, a.windowPlatform, a.nativeGlass) == domain.UIStyleGlass
}

func (a *App) nativeThemeSource() mygo.ThemeSource {
	switch a.Settings.ThemeMode {
	case domain.ThemeLight:
		return mygo.ThemeLight
	case domain.ThemeDark:
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

// ApplyAppearance keeps AppKit's material, menus and traffic lights in the
// same appearance as the native UI. Call after loading settings and before
// creating the window, and when settings change.
func (a *App) ApplyAppearance() {
	if (a.macAppearance() || a.mobile != nil) && mygo.App.IsReady() {
		if source := a.nativeThemeSource(); source != mygo.Theme.Source() {
			mygo.Theme.SetSource(source)
		}
	}
}

func (a *App) appearanceModeSetting(c *ui.Context) {
	ui.Text(c, a.T("Appearance")).FontSize(13).Bold()
	mode := string(a.Settings.ThemeMode)
	if a.selectValue(c, &mode, []string{"system", "light", "dark"},
		[]string{"System", "Light", "Dark"}, "Theme").FillWidth().MinWidth(0).Changed() {
		a.Settings.ThemeMode = domain.ThemeMode(mode)
		a.ApplyAppearance()
		_ = a.persist()
		c.Invalidate()
	}
}

// SetUIStyle changes the appearance without recreating the window or any
// live terminal, and persists the choice using the existing vault boundary.
func (a *App) SetUIStyle(style domain.UIStyle) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.Settings.UIStyle = domain.NormalizeUIStyle(style)
	a.ApplyAppearance()
	err := a.persist()
	a.refresh()
	return err
}

// SetColorScheme applies and saves the device's UI palette.
func (a *App) SetColorScheme(scheme domain.ColorScheme) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	return a.setColorScheme(scheme, a.Settings.CustomAccent)
}

func (a *App) setColorScheme(scheme domain.ColorScheme, accent string) error {
	scheme = domain.NormalizeColorScheme(scheme)
	accent = domain.NormalizeCustomAccent(accent)
	if scheme == domain.ColorSchemeCustom && accent == "" {
		scheme = domain.ColorSchemeDefault
	}
	before, oldAccent := a.Settings.ColorScheme, a.Settings.CustomAccent
	a.Settings.ColorScheme, a.Settings.CustomAccent = scheme, accent
	if err := a.persist(); err != nil {
		a.Settings.ColorScheme, a.Settings.CustomAccent = before, oldAccent
		return err
	}
	if a.Window != nil && a.macAppearance() && a.nativeGlass {
		_ = a.Window.SetBackgroundColor(a.glassWindowBackground())
	}
	a.refresh()
	return nil
}

// Each navigation region owns exactly one Regular material. In particular,
// controls inside the sidebar and tabs inside the tab strip are thin fills,
// not another pane of glass. Native materials are placed by MyGo per region;
// a full-window vibrancy behind these panes would sample glass through glass.
func (a *App) navigationSurface(c *ui.Context, e ui.Element, fallback ui.Color) {
	prefs := c.Preferences()
	if !a.glassAppearance() || prefs.ReduceTransparency || prefs.HighContrast {
		e.Background(a.navigationFill(c, fallback))
		if a.glassAppearance() && prefs.HighContrast {
			e.Border(1, c.Theme().Border)
		}
		return
	}
	tint := ui.Transparent
	if !c.WindowActive() {
		tint = fallback.Alpha(0.18)
	}
	e.Material(glass.Glass{
		// The in-app glass can sample the wallpaper already painted by MyGo.
		Style: glass.Regular, Native: a.macAppearance() && a.nativeGlass && !a.appBackgroundVisible(c), Tint: tint,
	})
}

// These are MyGo drawing materials used by the host UI, not NetDog
// extensions.
func (a *App) toolbarButton(c *ui.Context, e ui.Element) ui.Element {
	if a.glassAppearance() {
		e.Radius(16)
		a.navigationSurface(c, e, c.Theme().Surface)
		a.navigationFeedback(c, e, false)
	}
	return e
}

// navigationFeedback never adds a second material on an existing glass pane.
// Inactive windows recede, while keyboard focus stays under MyGo's control.
func (a *App) navigationFeedback(c *ui.Context, e ui.Element, selected bool) {
	fill := float32(0)
	switch {
	case e.Pressed():
		fill = 0.14
	case selected && c.WindowActive():
		fill = 0.09
	case selected:
		fill = 0.045
	case e.Hovered():
		fill = 0.055
	}
	fill = e.Animate("navigation-fill", fill, 120*time.Millisecond)
	if fill > 0 {
		// Paint a thin overlay without replacing the parent's material.
		color := c.Theme().Text.Alpha(fill)
		e.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, color, min(r.W, r.H)/2)
		})
	}
	if selected && c.Preferences().HighContrast {
		e.Border(1, c.Theme().Border)
	}
}
