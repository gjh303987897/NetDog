package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/theme"
)

const integratedTitleBarHeight = 44

// WindowOptions captures the startup preference before the window is created.
// Later settings changes take effect on the next launch so that native window
// decorations and the content layout always use the same mode.
func (a *App) WindowOptions(platform string) mygo.WindowOptions {
	a.windowPlatform = platform
	a.activeTitleBar = domain.ResolveTitleBar(a.Settings.TitleBarMode, platform)
	opts := mygo.WindowOptions{
		Title:         "Netcatty",
		Width:         1180,
		Height:        760,
		MinWidth:      860,
		MinHeight:     560,
		StateKey:      "main",
		Content:       ui.View(a.View),
		TitleBarStyle: mygo.TitleBarDefault,
	}
	if a.integratedTitleBar() {
		opts.TitleBarStyle = mygo.TitleBarHidden
		if platform == "darwin" {
			opts.TitleBarStyle = mygo.TitleBarHiddenInset
		}
		opts.TitleBarHeight = integratedTitleBarHeight
	}
	return opts
}

func (a *App) integratedTitleBar() bool {
	return a.activeTitleBar == domain.TitleBarIntegrated
}

func (a *App) titleBarRestartNeeded() bool {
	return domain.ResolveTitleBar(a.Settings.TitleBarMode, a.windowPlatform) != a.activeTitleBar
}

func (a *App) syncWindowButtonsTheme(dark bool) {
	if a.Window == nil || !a.integratedTitleBar() || a.windowPlatform != "windows" {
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

func (a *App) integratedHeader(c *ui.Context, colors theme.Palette) {
	bar := c.TitleBar()
	// Insets are in logical units and can change with DPI, desktop button
	// placement, maximization and fullscreen. Never position OS controls here.
	ui.Row(c.Key("integrated-titlebar")).Label("Window title bar").
		Height(max(integratedTitleBarHeight, bar.Height, bar.Bottom)).
		Shrink(0).Padding(0, bar.Right+6, 0, bar.Left+6).
		Background(colors.PanelRaised).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Row(c).Width(max(100, sidebarWidth-bar.Left-12)).Shrink(0).
			Height(integratedTitleBarHeight).AlignItems(ui.Center).
			Padding(0, 12).DragWindow().Children(func() {
			ui.Text(c, "Netcatty").Bold()
		})
		a.sessionTabs(c)
		a.newTerminalButton(c)
		// Only empty regions drag. A fixed minimum keeps a drag target available
		// even when the tab strip overflows.
		ui.Box(c).Label("Drag window").Width(64).Shrink(0).
			Height(integratedTitleBarHeight).DragWindow()
	})
	ui.Divider(c).Background(c.Theme().Border)
}
