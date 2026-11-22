package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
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
	if a.macAppearance() && mygo.App.IsReady() {
		if source := a.nativeThemeSource(); source != mygo.Theme.Source() {
			mygo.Theme.SetSource(source)
		}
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
	a.Settings.ColorScheme = domain.NormalizeColorScheme(scheme)
	if a.Window != nil && a.macAppearance() && a.nativeGlass {
		_ = a.Window.SetBackgroundColor(glassWindowBackground(a.Settings.ColorScheme))
	}
	err := a.persist()
	a.refresh()
	return err
}

var colorSchemeValues = []string{
	string(domain.ColorSchemeDefault), string(domain.ColorSchemeGraphite), string(domain.ColorSchemeForest),
	string(domain.ColorSchemeViolet), string(domain.ColorSchemeAmber),
}

var colorSchemeLabels = []string{"Default colors", "Graphite", "Forest", "Twilight", "Amber"}

func (a *App) colorSchemeSetting(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Color scheme")).FontSize(13).Bold().Grow(1)
			for _, color := range []ui.Color{a.colors.Panel, a.colors.Sidebar, c.Theme().Accent} {
				ui.Box(c).Size(12, 12).Shrink(0).Radius(4).Background(color).
					Border(1, c.Theme().Border).Role(ui.RoleNone)
			}
		})
		scheme := string(domain.NormalizeColorScheme(a.Settings.ColorScheme))
		picker := a.selectValue(c, &scheme, colorSchemeValues, colorSchemeLabels, "Choose color scheme").FillWidth().MinWidth(0)
		if a.mobile != nil {
			picker.Height(44)
		}
		if picker.Changed() {
			_ = a.SetColorScheme(domain.ColorScheme(scheme))
			c.Invalidate()
		}
	})
}

// Each navigation region owns exactly one Regular material. In particular,
// controls inside the sidebar and tabs inside the tab strip are thin fills,
// not another pane of glass. Native materials are placed by MyGo per region;
// a full-window vibrancy behind these panes would sample glass through glass.
func (a *App) navigationSurface(c *ui.Context, e ui.Element, fallback ui.Color) {
	prefs := c.Preferences()
	if !a.glassAppearance() || prefs.ReduceTransparency || prefs.HighContrast {
		e.Background(fallback)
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
		Style: glass.Regular, Native: a.macAppearance() && a.nativeGlass, Tint: tint,
	})
}

// These are MyGo drawing materials used by the host UI, not Netcatty
// extensions. Community and bundled application plugins remain WASM-only.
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

func (a *App) selectedSessionTab(c *ui.Context, e ui.Element) {
	if a.glassAppearance() {
		e.Radius(13)
		a.navigationFeedback(c, e, true)
	} else {
		e.Background(c.Theme().Surface).Border(1, c.Theme().Border)
	}
}
