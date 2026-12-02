package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

func connectionCards[T any](c *ui.Context, items []T, draw func(*ui.Context, T)) {
	if len(items) == 0 {
		return
	}
	ui.Row(c.Key("cards")).FillWidth().MinWidth(0).Wrap().Gap(10).AlignItems(ui.Start).Children(func() {
		for _, item := range items {
			draw(c, item)
		}
	})
}

// Use a preferred width for wrapping and let cards grow into the remaining
// space, up to a limit that keeps even a lone card compact.
func connectionCardSlot(c *ui.Context) ui.Element {
	return ui.Column(c).Basis(214).MaxWidth(300).MinWidth(0).Grow(1).Shrink(1)
}

type connectionCardContent struct {
	name, protocol, address string
	description, status     string
	compact                 bool
	badge                   func()
}

func (a *App) connectionCard(c *ui.Context, colors theme.Palette, content connectionCardContent, enabled, selected bool,
	actionLabel string, actions func(*ui.Menu), open func()) {
	t := c.Theme()
	detail := content.address
	if content.protocol != "" {
		detail = content.protocol + " · " + detail
	}
	if content.description != "" {
		detail += "\n" + content.description
	}
	if content.status != "" {
		detail += "\n" + content.status
	}
	ui.Box(c).FillWidth().MinWidth(0).Children(func() {
		button := ui.ButtonBase(c.Key("open")).Label(content.name).Description(detail).Tooltip(detail).Disabled(!enabled).
			FillWidth().MinWidth(0).MinHeight(116).Padding(12).Radius(9).Justify(ui.Start).FocusRingOffset(-2)
		if content.compact {
			button.MinHeight(68).Padding(10, 12).Radius(11)
		}
		surface, border := colors.PanelRaised, t.Border
		pressed := button.Pressed()
		hovered := !pressed && button.Hovered()
		switch {
		case pressed:
			surface = t.SurfacePressed
		case hovered:
			surface = t.SurfaceHover
			if content.compact && !c.Preferences().HighContrast {
				surface = colors.PanelRaised.Mix(surface, 0.55)
			}
		case selected:
			surface = surface.Mix(t.Accent, 0.06)
		}
		if content.compact {
			switch {
			case c.Preferences().HighContrast:
				border = t.TextMuted
			case !pressed:
				shadow := t.Text.Alpha(0.14)
				rim := ui.RGBA(255, 255, 255, 0.68)
				border = border.Mix(surface, 0.28)
				if t.Dark {
					shadow = ui.RGBA(0, 0, 0, 0.42)
					rim = ui.RGBA(255, 255, 255, 0.07)
					border = t.Border.Mix(t.Text, 0.08)
				}
				offset := float32(4)
				if hovered {
					offset = 5
					shadow = shadow.Alpha(1.22)
				}
				button.Shadow(0, offset, 12, -2, shadow).InsetShadow(0, 1, 0, 0, rim)
			}
		}
		if selected {
			border = border.Mix(t.Accent, 0.48)
			if c.Preferences().HighContrast {
				border = t.Accent
			}
		}
		button.Background(surface).Border(1, border).Children(func() {
			if content.compact {
				row := ui.Row(c).FillWidth().MinWidth(0).Gap(12).AlignItems(ui.Center)
				if actions != nil {
					row.Padding(0, 36, 0, 0)
				}
				row.Children(func() {
					content.badge()
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, content.name).FontSize(15).Bold().SingleLine().Ellipsis("…")
						ui.Text(c, content.address).Font("monospace").FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
						if content.status != "" {
							ui.Text(c, content.status).FontSize(11).TextColor(t.TextMuted)
						}
					})
				})
				return
			}
			ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
				top := ui.Row(c).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(8)
				if actions != nil {
					top.Padding(0, 42, 0, 0)
				}
				top.Children(func() {
					content.badge()
					ui.Text(c, content.protocol).FontSize(11).FontWeight(600).TextColor(t.TextMuted).SingleLine().MinWidth(0)
				})
				ui.Column(c).FillWidth().MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, content.name).Bold().FontSize(14).SingleLine()
					ui.Text(c, content.address).FontSize(11).TextColor(t.TextMuted).SingleLine()
					if content.status != "" {
						ui.Text(c, content.status).FontSize(11).TextColor(t.TextMuted)
					}
				})
			})
		})
		if actions != nil {
			if a.mobile == nil {
				button.ContextMenu(actions)
			}
			size := float32(32)
			if a.mobile != nil {
				size = 44
			}
			connectionActionsButton(c.Key("actions"), actionLabel, size, actions).Absolute().Top(5).Right(5)
		}
		if button.Clicked() {
			open()
			c.Invalidate()
		}
	})
}

func connectionActionsButton(c *ui.Context, label string, size float32, actions func(*ui.Menu)) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(label).Size(size, size).Shrink(0).Padding(0).Center().Radius(6).FocusRingOffset(-2)
	color := t.TextMuted
	if c.Preferences().HighContrast {
		color = t.Text
		button.Border(1, t.Border)
	}
	switch {
	case button.Pressed():
		button.Background(t.SurfacePressed)
		color = t.Text
	case button.Hovered():
		button.Background(t.SurfaceHover)
		color = t.Text
	}
	return button.Children(func() {
		ui.Row(c).Gap(3).AccessHidden(true).Children(func() {
			for range 3 {
				ui.Box(c).Size(3, 3).Radius(1.5).Background(color)
			}
		})
	}).PopoverMenuButton(actions, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}

func connectionIconBadge(c *ui.Context, icon *ui.SVG) {
	t := c.Theme()
	ui.Box(c).Size(30, 30).Shrink(0).Radius(7).Center().Background(t.Accent.Alpha(0.12)).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(t.Accent).Role(ui.RoleNone)
	})
}

func (a *App) groupedHostCards(c *ui.Context, colors theme.Palette, hosts []domain.Host) {
	drawGroupedConnections(a, c, hosts, strings.TrimSpace(a.Query) != "", func(host domain.Host) string {
		return a.connectionGroups.Name(hostConnectionRef(host), host.Group)
	}, connectionCards[domain.Host], func(c *ui.Context, host domain.Host) {
		a.hostConnectionCard(c.Key(host.ID), colors, host)
	})
}

func (a *App) hostConnectionCard(c *ui.Context, colors theme.Palette, host domain.Host) {
	preset := savedHostIcon(host)
	var description string
	if preset.path != nil {
		description = a.T(preset.label)
	}
	connectionCardSlot(c).Children(func() {
		content := connectionCardContent{
			name: host.Label, protocol: strings.ToUpper(string(host.Protocol)), address: host.Address(), description: description,
			badge: func() {
				if host.Protocol.IsRemoteDesktop() && preset.path == nil {
					connectionIconBadge(c, iconDesktop)
				} else {
					hostIconBadge(c, preset)
				}
			},
		}
		a.connectionCard(c, colors, content, true, a.Selected == host.ID, a.T("Connection options for %s", host.Label), func(m *ui.Menu) {
			a.hostConnectionActions(m, host)
		}, func() {
			a.Selected = host.ID
			a.OpenHost(host)
		})
	})
}
