package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/theme"
)

func connectionListBackground(c *ui.Context, colors theme.Palette) ui.Color {
	t := c.Theme()
	if !c.Preferences().HighContrast && !t.Dark {
		return colors.Panel.Mix(t.SurfacePressed, 0.28)
	}
	return colors.Panel
}

func (a *App) connectionListPage(c *ui.Context, colors theme.Palette, title, listLabel, searchLabel string,
	query *string, actions func(*ui.Context, float32), content func(*ui.Context)) {
	t := c.Theme()
	canvas := connectionListBackground(c, colors)
	divider := t.Border
	if !c.Preferences().HighContrast {
		divider = divider.Mix(canvas, 0.42)
	}
	height := a.connectionToolbarHeight()
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).Background(a.appCanvas(c, canvas)).Children(func() {
		toolbar := c.Key("toolbar")
		ui.Row(toolbar).FillWidth().Shrink(0).Wrap().Padding(8, 18).Gap(8).Justify(ui.SpaceBetween).AlignItems(ui.Center).
			Children(func() {
				row := toolbar.Key("actions")
				ui.Row(row).MinWidth(0).MaxWidthPercent(100).Wrap().Gap(8).AlignItems(ui.Center).
					Children(func() { actions(row, height) })
				if query != nil {
					connectionSearchField(toolbar.Key("search"), a.T(searchLabel), query, height).
						Basis(188).Grow(1).MaxWidth(296)
				}
			})
		ui.Divider(c).Background(divider)
		list := ui.Scroll(c.Key("list")).Grow(1).MinHeight(0).FillWidth()
		switch title {
		case "All services", "Known Hosts", "VNC", "Port Forwarding":
			list.TrackScroll(a.connectionListScroll(title))
		}
		if listLabel != "" {
			list.Label(a.T(listLabel))
		}
		list.Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Padding(14, 18, 20, 18).Gap(12).Children(func() {
				ui.Text(c, a.T(title)).FontSize(18).Bold().TextColor(t.Accent)
				content(c)
			})
		})
	})
}

func (a *App) connectionToolbarHeight() float32 {
	if a.mobile != nil {
		return 44
	}
	return 38
}

func connectionSearchField(c *ui.Context, label string, query *string, height float32) ui.Element {
	t := c.Theme()
	return ui.SearchField(c, query).Label(label).Placeholder(label).MinHeight(height).MinWidth(0).
		Padding(6, 12).Gap(8).Radius(9).Background(t.SurfacePressed.Mix(t.Surface, 0.30))
}

func (a *App) serviceBackButton(c *ui.Context, height float32) {
	a.connectionBackButton(c, height, func() { a.showMobilePage(mobileServices) })
}

func (a *App) connectionBackButton(c *ui.Context, height float32, back func()) {
	label := a.T("Back")
	if connectionToolbarButton(c, iconBack, "", label, height).Size(height, height).Padding(0).Center().Tooltip(label).Clicked() {
		back()
		c.Invalidate()
	}
}

func connectionToolbarButton(c *ui.Context, icon *ui.SVG, text, label string, height float32) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(label).MinHeight(height).MaxWidthPercent(100).
		Padding(4, 10).Gap(7).Radius(9).FocusRingOffset(-2)
	if c.Preferences().HighContrast {
		button.Border(1, t.Border)
	}
	fill := t.Surface.Mix(t.SurfacePressed, 0.40)
	switch {
	case button.Pressed():
		fill = t.SurfacePressed
	case button.Hovered():
		fill = t.SurfaceHover.Mix(t.SurfacePressed, 0.35)
	}
	return button.Background(fill).Children(func() {
		ui.Icon(c, icon).Size(15, 15).Shrink(0).Role(ui.RoleNone)
		if text != "" {
			ui.Text(c, text).FontSize(13).FontWeight(600).MinWidth(0).SingleLine().Ellipsis("…").Role(ui.RoleNone)
		}
	})
}
