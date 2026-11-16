package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
)

func (a *App) macAppearance() bool { return a.windowPlatform == "darwin" }

func (a *App) glassAppearance() bool {
	return domain.ResolveUIStyle(a.Settings.UIStyle, a.windowPlatform, a.nativeGlass) == domain.UIStyleGlass
}

func (a *App) desiredVibrancy() mygo.Vibrancy {
	if a.macAppearance() && a.glassAppearance() {
		return mygo.VibrancyGlass
	}
	return mygo.VibrancyNone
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
	if a.macAppearance() && a.Window != nil {
		if material := a.desiredVibrancy(); material != a.windowVibrancy {
			a.Window.SetVibrancy(material)
			a.windowVibrancy = material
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

func (a *App) showsNavigationMaterial(c *ui.Context) bool {
	prefs := c.Preferences()
	return a.macAppearance() && a.glassAppearance() && c.Vibrancy() &&
		!prefs.ReduceTransparency && !prefs.HighContrast
}

func (a *App) navigationSurface(c *ui.Context, e ui.Element, fallback ui.Color) {
	if a.showsNavigationMaterial(c) {
		e.Background(ui.Transparent)
	} else if a.glassAppearance() && !c.Preferences().ReduceTransparency && !c.Preferences().HighContrast {
		// Other platforms sample only the host's opaque drawing surface.
		// Never leave desktop holes where the OS supplies no material.
		e.Material(glass.Glass{Clarity: 0.25})
	} else {
		e.Background(fallback)
	}
}

// These are MyGo drawing materials used by the host UI, not Netcatty
// extensions. Community and bundled application plugins remain WASM-only.
func (a *App) toolbarButton(c *ui.Context, e ui.Element) ui.Element {
	if a.glassAppearance() {
		e.Radius(14).Material(glass.Glass{Interactive: true})
		if c.Preferences().HighContrast {
			e.Border(1, c.Theme().Border)
		}
	}
	return e
}

func (a *App) selectedSessionTab(c *ui.Context, e ui.Element) {
	if a.glassAppearance() {
		tint := c.Theme().Accent.Alpha(0.08)
		if !c.WindowActive() {
			tint = ui.Transparent
		}
		e.Radius(16).Material(glass.Glass{Tint: tint})
		if c.Preferences().HighContrast {
			e.Border(1, c.Theme().Border)
		}
	} else {
		e.Background(c.Theme().Surface).Border(1, c.Theme().Border)
	}
}
