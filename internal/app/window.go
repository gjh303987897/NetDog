package app

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/brand"
	"netdog/internal/domain"
)

const (
	integratedTitleBarHeight = 44
	macTitleBarHeight        = 34
	macTitleBarControlSize   = 26
	macTitleBarDragWidth     = 28
)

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
		// AppKit still draws and handles the traffic lights. MyGo reports
		// a symmetrically padded band around this native button group.
		opts.TrafficLightPosition = &mygo.Point{X: 14, Y: 10}
		if a.nativeGlass {
			// MyGo places regional AppKit glass below the UI renderer.
			// Give it an opaque window background that matches our canvas,
			// including when glass is enabled after the window is created.
			opts.BackgroundColor = a.glassWindowBackground()
		}
	}
	return opts
}

func (a *App) glassWindowBackground() string {
	light, _ := schemeAppearance(a.Settings.ColorScheme, a.Settings.CustomAccent, false, true)
	dark, _ := schemeAppearance(a.Settings.ColorScheme, a.Settings.CustomAccent, true, true)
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

func (a *App) integratedHeader(c *ui.Context) ui.Element {
	bar := c.TitleBar()
	side := a.titleBarButtonSide(bar)
	height := float32(integratedTitleBarHeight)
	var top, bottom float32
	if a.macAppearance() {
		height = max(macTitleBarHeight, bar.Height, bar.Bottom)
		if bar.Height > 0 {
			// Center on the native buttons even if app zoom makes their
			// band shorter than the space the app's own controls need.
			halfControl := float32(macTitleBarControlSize)/2 + 1
			center := min(height-halfControl, max(halfControl, bar.Height/2))
			top, bottom = max(0, 2*center-height), max(0, height-2*center)
		}
	} else {
		height = max(height, bar.Height, bar.Bottom)
	}
	// Insets are in logical units and can change with DPI, desktop button
	// placement, maximization and fullscreen. Never position OS controls here.
	// Make the entire unused header draggable, including empty space inside
	// the growing tab strip. Interactive descendants take their own clicks.
	header := ui.Row(c.Key("integrated-titlebar")).Label(a.T("Window title bar")).DragWindow().
		Height(height).
		Shrink(0).Padding(top, bar.Right+6, bottom, bar.Left+6).
		AlignItems(ui.Center).Gap(6)
	seen := ui.Local(header, "tabs-initialized", func() bool { return false })
	afterFirstFrame := *seen
	*seen = true
	header.Children(func() {
		if side == titleBarSideLeft {
			a.titleBarBrand(c)
			a.sidebarToggleButton(c)
			a.titleBarDragArea(c)
			if len(a.Sessions) > 0 {
				a.sessionTabs(c, afterFirstFrame)
			}
			a.newTerminalButton(c)
		} else {
			a.newTerminalButton(c)
			a.sidebarToggleButton(c)
			if len(a.Sessions) > 0 {
				a.sessionTabs(c, afterFirstFrame)
			}
			a.titleBarDragArea(c)
			a.titleBarBrand(c)
		}
	})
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
		width := float32(64)
		if a.macAppearance() {
			width = macTitleBarDragWidth
		}
		drag.Width(width)
	}
}

func (a *App) workspaceTopInset() float32 {
	if a.macAppearance() {
		return 3
	}
	return 6
}

type tabRenameDialog struct {
	id           string
	name         string
	nameSelected bool
	saveFailed   bool
}

func (a *App) tabRenameView(c *ui.Context) {
	dialog := a.tabRename
	if dialog == nil {
		return
	}
	index := slices.IndexFunc(a.Sessions, func(session domain.Session) bool {
		return session.ID == dialog.id && session.RootID == ""
	})
	if index < 0 {
		a.tabRename = nil
		return
	}
	title, nameLabel := a.T("Rename tab"), a.T("Tab name")
	open := true
	ui.Modal(c.Key("tab-rename"), &open, func() {
		ui.Column(c).Width(360).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, nameLabel).FontSize(12).TextColor(c.Theme().TextMuted)
				input := ui.TextInput(c, &dialog.name).Label(nameLabel).FillWidth().AutoFocus()
				if !dialog.nameSelected {
					input.SetTextSelection(0, utf8.RuneCountInString(dialog.name))
					dialog.nameSelected = true
				}
				submitted := input.Submitted()
				name := strings.TrimSpace(dialog.name)
				if dialog.saveFailed {
					ui.Text(c, a.T("Could not save the tab name. Please try again.")).
						FontSize(12).TextColor(c.Theme().Danger)
				}
				ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c, a.T("Cancel")).Clicked() {
						open = false
					}
					save := ui.PrimaryButton(c, a.T("Save")).Disabled(name == "").Clicked()
					if !open || name == "" || (!submitted && !save) {
						return
					}
					previous := a.Sessions[index].CustomTitle
					a.Sessions[index].CustomTitle = name
					if err := a.persist(); err != nil {
						a.Sessions[index].CustomTitle = previous
						dialog.saveFailed = true
						c.Invalidate()
						return
					}
					open = false
				})
			})
		})
	}).Label(title)
	if !open {
		a.tabRename = nil
		c.Invalidate()
	}
}
