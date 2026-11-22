package app

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/brand"
	"netdog/internal/domain"
	"netdog/internal/theme"
)

const integratedTitleBarHeight = 44

type titleBarSide uint8

const (
	titleBarSideUnknown titleBarSide = iota
	titleBarSideLeft
	titleBarSideRight
)

// WindowOptions uses the application's title bar on every desktop platform.
// Keep the native controls and frame so OS window management stays available.
func (a *App) WindowOptions(platform string) mygo.WindowOptions {
	a.windowPlatform = platform
	a.windowButtonsSide = titleBarSideUnknown
	if mygo.App.IsReady() && platform == runtime.GOOS {
		a.nativeGlass = nativeLiquidGlassAvailable()
	}
	opts := mygo.WindowOptions{
		Title:          brand.Name,
		Width:          1180,
		Height:         760,
		MinWidth:       860,
		MinHeight:      560,
		StateKey:       "main",
		Content:        ui.View(a.View),
		TitleBarStyle:  mygo.TitleBarHidden,
		TitleBarHeight: integratedTitleBarHeight,
	}
	if platform == "darwin" {
		opts.TitleBarStyle = mygo.TitleBarHiddenInset
		if a.nativeGlass {
			// MyGo places regional AppKit glass below the UI renderer.
			// Give it an opaque window background that matches our canvas,
			// including when glass is enabled after the window is created.
			opts.BackgroundColor = glassWindowBackground(a.Settings.ColorScheme)
		}
	}
	return opts
}

func glassWindowBackground(scheme domain.ColorScheme) string {
	light, _ := theme.ForScheme(scheme, false, true)
	dark, _ := theme.ForScheme(scheme, true, true)
	bg, darkBG := light.Background, dark.Background
	return fmt.Sprintf("light-dark(#%02x%02x%02x, #%02x%02x%02x)",
		bg.R, bg.G, bg.B, darkBG.R, darkBG.G, darkBG.B)
}

func (a *App) syncWindowButtonsTheme(dark bool) {
	if a.Window == nil || a.windowPlatform != "windows" {
		return
	}
	source := mygo.ThemeLight
	if dark {
		source = mygo.ThemeDark
	}
	if a.windowButtonsTheme != source {
		a.Window.SetWindowButtonsTheme(source)
		a.windowButtonsTheme = source
	}
}

func (a *App) titleBarButtonSide(bar ui.TitleBar) titleBarSide {
	// Linux desktops may put controls on either or both sides. Follow the
	// larger reserved group; equal groups prefer the left. Keep that side
	// when fullscreen temporarily removes all native control insets.
	switch {
	case bar.Left > 0 && bar.Left >= bar.Right:
		a.windowButtonsSide = titleBarSideLeft
	case bar.Right > 0:
		a.windowButtonsSide = titleBarSideRight
	}
	if a.windowButtonsSide != titleBarSideUnknown {
		return a.windowButtonsSide
	}
	if a.windowPlatform == "darwin" {
		return titleBarSideLeft
	}
	return titleBarSideRight
}

func (a *App) integratedHeader(c *ui.Context, colors theme.Palette) ui.Element {
	bar := c.TitleBar()
	side := a.titleBarButtonSide(bar)
	// Insets are in logical units and can change with DPI, desktop button
	// placement, maximization and fullscreen. Never position OS controls here.
	// Make the entire unused header draggable, including empty space inside
	// the growing tab strip. Interactive descendants take their own clicks.
	header := ui.Row(c.Key("integrated-titlebar")).Label(a.T("Window title bar")).DragWindow().
		Height(max(integratedTitleBarHeight, bar.Height, bar.Bottom)).
		Shrink(0).Padding(0, bar.Right+6, 0, bar.Left+6).
		AlignItems(ui.Center).Gap(6)
	if !a.glassAppearance() {
		header.Background(colors.PanelRaised)
	}
	header.Children(func() {
		if side == titleBarSideLeft {
			a.titleBarBrand(c)
			a.sidebarToggleButton(c)
			a.titleBarDragArea(c)
			if len(a.Sessions) > 0 {
				a.sessionTabs(c)
			}
			a.newTerminalButton(c)
		} else {
			a.newTerminalButton(c)
			a.sidebarToggleButton(c)
			if len(a.Sessions) > 0 {
				a.sessionTabs(c)
			}
			a.titleBarDragArea(c)
			a.titleBarBrand(c)
		}
	})
	if !a.glassAppearance() {
		ui.Divider(c).Background(c.Theme().Border)
	}
	return header
}

func (a *App) titleBarBrand(c *ui.Context) {
	// Size to the name instead of the sidebar, so it stays next to the OS
	// controls and does not reserve an unnecessary block of title bar space.
	ui.Row(c).Label(a.T("Application title")).Shrink(0).FillHeight().
		AlignItems(ui.Center).Padding(0, 6).DragWindow().Children(func() {
		ui.Text(c, brand.Name).Bold().SingleLine()
	})
}

func (a *App) titleBarDragArea(c *ui.Context) {
	drag := ui.Box(c).Label(a.T("Drag window")).Shrink(0).FillHeight().DragWindow()
	if len(a.Sessions) == 0 {
		drag.Grow(1)
	} else {
		// Keep a usable drag target when the tab strip overflows. This sits
		// inside the bar, so the new-terminal button can reach the opposite edge.
		drag.Width(64)
	}
}
