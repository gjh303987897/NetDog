package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

var (
	connectionDesktopTint  = ui.Hex("#565091")
	connectionProxmoxTint  = ui.Hex("#a44a16")
	connectionDatabaseTint = ui.Hex("#236b77")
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
	slot := ui.Column(c).Basis(230).MaxWidth(380).MinWidth(0).Grow(1).Shrink(1)
	duration := 150 * time.Millisecond
	if !motionEnabled(c) {
		duration = -1
	}
	return slot.Transition(ui.ElementTransition{Position: true, Duration: duration})
}

type connectionCardContent struct {
	name, protocol, address string
	description, status     string
	metadata                string
	statusColor             ui.Color
	showProtocol            bool
	wrapAddress             bool
	badge                   func()
	footer                  func()
	revealID                string
	groupRef                domain.ConnectionRef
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
	if content.metadata != "" {
		detail += "\n" + content.metadata
	}
	if content.status != "" {
		detail += "\n" + content.status
	}
	actionSize := float32(32)
	if a.mobile != nil {
		actionSize = 44
	}
	highContrast := c.Preferences().HighContrast
	ui.Box(c).FillWidth().MinWidth(0).Children(func() {
		var card ui.Element
		if open != nil {
			card = ui.ButtonBase(c.Key("open")).Label(content.name).Description(detail).
				Disabled(!enabled).Justify(ui.Start).FocusRingOffset(-2)
		} else {
			card = ui.Box(c.Key("surface")).Row().AlignItems(ui.Center)
		}
		card.Tooltip(detail).FillWidth().MinWidth(0).MinHeight(68).Padding(10, 12).Radius(11)
		surface, border := colors.PanelRaised, t.Border
		pressed := open != nil && card.Pressed()
		hovered := open != nil && !pressed && card.Hovered()
		switch {
		case pressed:
			surface = t.SurfacePressed
		case hovered:
			surface = t.SurfaceHover
			if !highContrast {
				surface = colors.PanelRaised.Mix(surface, 0.55)
			}
		case selected:
			surface = surface.Mix(t.Accent, 0.06)
		}
		switch {
		case highContrast:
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
			card.Shadow(0, offset, 12, -2, shadow).InsetShadow(0, 1, 0, 0, rim)
		}
		if selected {
			border = border.Mix(t.Accent, 0.48)
			if highContrast {
				border = t.Accent
			}
		}
		a.highlightEditedConnection(c, card, content.revealID)
		a.highlightGroupMove(c, card, content.groupRef)
		if motionEnabled(c) {
			card.Transition(ui.ElementTransition{Colors: true, Shadows: true, Duration: cardDuration})
		}
		card.Background(surface).Border(1, border).Children(func() {
			row := ui.Row(c).FillWidth().MinWidth(0).Gap(12).AlignItems(ui.Center)
			if actions != nil {
				row.Padding(0, actionSize, 0, 0)
			}
			row.Children(func() {
				badge := ui.Box(c.Key("card-badge")).Shrink(0)
				if motionEnabled(c) {
					scale := float32(1)
					if pressed {
						scale = 0.94
					}
					badge.AnimatePose(ui.Pose{Scale: scale}, ui.Animation{Duration: cardDuration})
				}
				badge.Children(content.badge)
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, content.name).FontSize(15).Bold().SingleLine().Ellipsis("…")
					if content.address != "" || content.showProtocol && content.protocol != "" {
						ui.Row(c).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
							if content.showProtocol && content.protocol != "" {
								ui.Text(c, content.protocol).FontSize(11).FontWeight(600).TextColor(t.TextMuted).
									SingleLine().MinWidth(0).Ellipsis("…")
								if content.address != "" {
									ui.Text(c, "·").FontSize(11).TextColor(t.TextMuted).Shrink(0).Role(ui.RoleNone)
								}
							}
							if content.address != "" {
								address := ui.Text(c, content.address).Font("monospace").FontSize(12).
									TextColor(t.TextMuted).Grow(1).MinWidth(0)
								if !content.wrapAddress {
									address.SingleLine().Ellipsis("…")
								}
							}
						})
					}
					if content.metadata != "" {
						ui.Text(c, content.metadata).FontSize(11).TextColor(t.TextMuted).MinWidth(0)
					}
					if content.status != "" {
						color := content.statusColor
						if color == (ui.Color{}) {
							color = t.TextMuted
						}
						ui.Text(c, content.status).FontSize(11).TextColor(color)
					}
					if content.footer != nil {
						content.footer()
					}
				})
			})
		})
		if actions != nil {
			if a.mobile == nil {
				card.ContextMenu(actions)
			}
			connectionActionsButton(c.Key("actions"), actionLabel, actionSize, actions).Absolute().Top(5).Right(5)
		}
		if open != nil && card.Clicked() {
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

func connectionIconBadge(c *ui.Context, icon *ui.SVG, tint ui.Color) {
	connectionBadge(c, tint, func(ink ui.Color) {
		ui.Icon(c, icon).FontSize(22).TextColor(ink).Role(ui.RoleNone)
	})
}

func connectionBadge(c *ui.Context, tint ui.Color, glyph func(ink ui.Color)) {
	ink := ui.RGB(255, 255, 255)
	if tint == c.Theme().Accent {
		ink = c.Theme().AccentText
	}
	ui.Box(c).Size(42, 42).Shrink(0).Radius(10).Center().Background(tint).Children(func() {
		glyph(ink)
	})
}

func connectionHostBadge(c *ui.Context, host domain.Host, preset hostIconPreset) {
	icon, tint := iconHosts, c.Theme().Accent
	if host.Protocol.IsRemoteDesktop() {
		icon, tint = iconDesktop, connectionDesktopTint
	}
	switch preset.os {
	case domain.HostOSDebian, domain.HostOSRedHat:
		tint = ui.Hex("#ae1d39")
	case domain.HostOSUbuntu, domain.HostOSProxmox:
		tint = connectionProxmoxTint
	}
	if preset.path == nil {
		connectionIconBadge(c, icon, tint)
		return
	}
	connectionBadge(c, tint, func(ink ui.Color) {
		hostIconGlyph(c, preset, 26, ink)
	})
}

func (a *App) groupedHostCards(c *ui.Context, colors theme.Palette, hosts []domain.Host, searching bool) {
	drawGroupedConnections(a, c, hosts, searching, func(host domain.Host) string {
		return a.connectionGroups.Name(hostConnectionRef(host), host.Group)
	}, connectionCards[domain.Host], func(c *ui.Context, host domain.Host) {
		a.hostConnectionCard(c.Key(host.ID), colors, host, a.Selected == host.ID, false)
	})
}

func (a *App) hostConnectionCard(c *ui.Context, colors theme.Palette, host domain.Host, selected, recent bool) {
	preset := savedHostIcon(host)
	var description string
	if preset.path != nil {
		description = a.T(preset.label)
	}
	connectionCardSlot(c).Children(func() {
		content := connectionCardContent{
			name: host.Label, protocol: strings.ToUpper(string(host.Protocol)), address: host.Address(), description: description,
			showProtocol: host.Protocol != domain.ProtocolSSH && host.Protocol != domain.ProtocolVNC,
			revealID:     host.ID,
			badge: func() {
				connectionHostBadge(c, host, preset)
			},
		}
		if !recent {
			content.groupRef = hostConnectionRef(host)
		}
		a.connectionCard(c, colors, content, true, selected, a.T("Connection options for %s", host.Label), func(m *ui.Menu) {
			a.hostConnectionActions(m, host)
		}, func() {
			a.Selected = host.ID
			a.OpenHost(host)
		})
	})
}
