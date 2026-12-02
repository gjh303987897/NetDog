package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

func (a *App) servicesPage(c *ui.Context, colors theme.Palette) {
	ui.Column(c.Key("services-page")).Fill().MinWidth(0).MinHeight(0).Background(colors.Panel).Children(func() {
		ui.Row(c).FillWidth().Padding(12, 18, 4, 18).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("All services")).FontSize(18).Bold().TextColor(c.Theme().Accent).Grow(1).MinWidth(0)
			if a.mobile == nil {
				if ui.Button(c, a.T("New Local Terminal")).Clicked() {
					a.OpenLocalTerminal()
				}
			} else {
				if ui.Button(c, a.T("Persistent sessions")).Height(44).Clicked() {
					a.Section = SectionPersistentSSH
				}
			}
		})
		if a.mobile != nil {
			ui.Row(c).FillWidth().Padding(4, 18).Children(func() {
				a.serviceSearch(c)
			})
		}
		ui.Scroll(c.Key("service-list")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Padding(14, 18, 20, 18).Gap(12).Children(func() {
				a.savedConnectionGroups(c, colors)
			})
		})
	})
}

func (a *App) serviceSearch(c *ui.Context) {
	label := a.T("Search services")
	ui.TextInput(c.Key("search-services"), &a.serviceQuery).Label(label).Placeholder(label).Grow(1).MinWidth(0)
}

func (a *App) savedConnectionGroups(c *ui.Context, colors theme.Palette) {
	query := strings.ToLower(strings.TrimSpace(a.serviceQuery))
	catalog := a.connectionCatalog()
	a.recentConnectionsView(c, colors, catalog, query)
	var grouped []savedConnection
	hasGrouped := make(map[Section]bool)
	ungrouped := make(map[Section][]savedConnection)
	for _, conn := range catalog {
		if !a.matchesConnection(conn, query) {
			continue
		}
		if a.connectionGroupName(conn) != "" {
			grouped = append(grouped, conn)
			hasGrouped[conn.section] = true
		} else if conn.section != SectionKnownHosts {
			ungrouped[conn.section] = append(ungrouped[conn.section], conn)
		}
	}
	drawGroupedConnections(a, c.Key("custom-groups"), grouped, query != "", a.connectionGroupName, connectionCards[savedConnection], func(c *ui.Context, conn savedConnection) {
		a.overviewConnectionCard(c, colors, conn)
	})
	for _, service := range []struct {
		section                      Section
		title, action, empty, failed string
		err                          error
	}{
		{SectionVNC, "Saved VNC connections", "Manage VNC", "No VNC connections saved.", "", nil},
		{SectionProxmox, "Saved Proxmox connections", "Manage Proxmox VE", "No Proxmox connections saved.", "Could not load saved Proxmox connections.", a.proxmox.loadError},
		{SectionDatabase, "Saved database connections", "Manage databases", "No database connections saved.", "Could not load saved database connections.", a.database.loadError},
	} {
		a.serviceGroup(c, service.section, service.title, service.action, func() {
			if service.err != nil {
				ui.Text(c, a.T(service.failed)).TextColor(c.Theme().Danger)
				return
			}
			connections := ungrouped[service.section]
			if len(connections) == 0 {
				label := service.empty
				if query != "" {
					label = "No matching connections."
				} else if hasGrouped[service.section] {
					label = "No ungrouped connections."
				}
				a.serviceEmptyState(c, label)
			}
			connectionCards(c, connections, func(c *ui.Context, conn savedConnection) {
				a.overviewConnectionCard(c, colors, conn)
			})
		})
	}
}

func (a *App) overviewConnectionCard(c *ui.Context, colors theme.Palette, conn savedConnection) {
	c = c.Key(conn.Ref.Key())
	content := connectionCardContent{name: conn.name, address: conn.detail, protocol: conn.protocol, compact: true}
	icon, tint := iconHosts, c.Theme().Accent
	var preset hostIconPreset
	var actions func(*ui.Menu)
	var actionLabel string
	var open func()
	enabled := true
	switch {
	case conn.host != nil:
		host := *conn.host
		preset = savedHostIcon(host)
		if preset.path != nil {
			content.description = a.T(preset.label)
		}
		if host.Protocol.IsRemoteDesktop() {
			icon, tint = iconDesktop, ui.Hex("#565091")
		}
		switch preset.os {
		case domain.HostOSDebian, domain.HostOSRedHat:
			tint = ui.Hex("#ae1d39")
		case domain.HostOSUbuntu, domain.HostOSProxmox:
			tint = ui.Hex("#a44a16")
		}
		actionLabel = a.T("Connection options for %s", host.Label)
		actions = func(m *ui.Menu) { a.hostConnectionActions(m, host) }
		open = func() {
			a.Selected = host.ID
			a.OpenHost(host)
		}
	case conn.proxmox != nil:
		icon, tint = iconContainer, ui.Hex("#a44a16")
		open = func() { a.connectProxmox(*conn.proxmox) }
	case conn.database != nil:
		icon, tint = iconDatabase, ui.Hex("#236b77")
		enabled = conn.database.Engine.Supported()
		if !enabled {
			content.status = a.T("This database engine is no longer supported.")
		}
		open = func() { a.connectDatabase(*conn.database, "") }
	default:
		return
	}
	ink := ui.Hex("#ffffff")
	if tint == c.Theme().Accent {
		ink = c.Theme().AccentText
	}
	content.badge = func() {
		ui.Box(c).Size(42, 42).Shrink(0).Radius(10).Center().Background(tint).Children(func() {
			if preset.path != nil {
				hostIconGlyph(c, preset, 26, ink)
			} else {
				ui.Icon(c, icon).FontSize(22).TextColor(ink).Role(ui.RoleNone)
			}
		})
	}
	ui.Column(c).Basis(230).MaxWidth(380).MinWidth(0).Grow(1).Shrink(1).Children(func() {
		a.connectionCard(c, colors, content, enabled, false, actionLabel, actions, open)
	})
}

func (a *App) serviceGroup(c *ui.Context, section Section, title, action string, content func()) {
	t := c.Theme()
	c = c.Key(section)
	ui.Column(c).FillWidth().MinWidth(0).Gap(6).Children(func() {
		ui.Divider(c).Background(t.Border)
		ui.Row(c.Key("heading")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T(title)).Grow(1).MinWidth(0).FontSize(15).FontWeight(600)
			a.manageServiceButton(c.Key("manage"), section, action)
		})
		content()
	})
}

func (a *App) manageServiceButton(c *ui.Context, section Section, action string) {
	t := c.Theme()
	height := float32(28)
	if a.mobile != nil {
		height = 44
	}
	button := ui.ButtonBase(c).Label(a.T(action)).Height(height).Shrink(0).Padding(0, 8).Radius(6)
	color := t.Accent
	if c.Preferences().HighContrast {
		color = t.Text
	}
	switch {
	case button.Pressed():
		button.Background(t.SurfacePressed)
	case button.Hovered():
		button.Background(t.SurfaceHover)
	}
	if button.Children(func() {
		ui.Text(c, a.T("Manage")).FontSize(13).FontWeight(600).TextColor(color).SingleLine().Role(ui.RoleNone)
	}).Clicked() {
		a.Section = section
		_ = a.persist()
		c.Invalidate()
	}
}

func (a *App) serviceEmptyState(c *ui.Context, label string) {
	ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted).Padding(0, 0, 4, 0)
}
