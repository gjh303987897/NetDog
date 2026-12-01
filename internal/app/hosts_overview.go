package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

func (a *App) servicesPage(c *ui.Context, colors theme.Palette) {
	ui.Column(c.Key("services-page")).Fill().MinWidth(0).MinHeight(0).Background(colors.Panel).Children(func() {
		if a.mobile == nil {
			a.pageHeader(c, "Services", "", "New Local Terminal", func() { a.OpenLocalTerminal() },
				func() { a.connectionGroupButton(c, SectionServices, domain.ConnectionRef{}) })
		} else {
			ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Services")).FontSize(24).Bold().Grow(1).MinWidth(0)
				if ui.Button(c, a.T("Persistent sessions")).Height(44).Clicked() {
					a.Section = SectionPersistentSSH
				}
			})
			ui.Row(c).FillWidth().Padding(0, 12, 8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				a.serviceSearch(c)
				a.connectionGroupButton(c, SectionServices, domain.ConnectionRef{})
			})
			ui.Divider(c)
		}
		ui.Scroll(c.Key("service-list")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Padding(12).Gap(12).Children(func() {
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
	drawGroupedConnections(a, c.Key("custom-groups"), grouped, query != "", a.connectionGroupName, func(c *ui.Context, conn savedConnection) {
		a.overviewConnectionRow(c, colors, conn)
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
				ui.Text(c, a.T(label)).Padding(2, 4, 6, 4).TextColor(c.Theme().TextMuted)
			}
			for _, conn := range connections {
				a.overviewConnectionRow(c, colors, conn)
			}
		})
	}
}

func (a *App) overviewConnectionRow(c *ui.Context, colors theme.Palette, conn savedConnection) {
	c = c.Key(conn.Ref.Key())
	switch {
	case conn.host != nil:
		a.savedHostConnectionRow(c, colors, *conn.host)
	case conn.proxmox != nil:
		if savedConnectionButton(c, colors, iconHosts, conn.name, conn.detail, true).Clicked() {
			a.connectProxmox(*conn.proxmox)
			c.Invalidate()
		}
	case conn.database != nil:
		supported := conn.database.Engine.Supported()
		detail := conn.detail
		if !supported {
			detail = a.T("This database engine is no longer supported.")
		}
		if savedConnectionButton(c, colors, iconDatabase, conn.name, conn.protocol+" · "+detail, supported).Clicked() {
			a.connectDatabase(*conn.database, "")
			c.Invalidate()
		}
	}
}

func (a *App) serviceGroup(c *ui.Context, section Section, title, action string, content func()) {
	ui.Column(c.Key(section)).FillWidth().MinWidth(0).Padding(8).Gap(6).
		Radius(9).Border(1, c.Theme().Border).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T(title)).Grow(1).MinWidth(0).FontSize(14).FontWeight(600)
			button := ui.Button(c, a.T("Manage")).Label(a.T(action)).Shrink(0)
			if a.mobile != nil {
				button.Height(44)
			}
			if button.Clicked() {
				a.Section = section
				_ = a.persist()
				c.Invalidate()
			}
		})
		content()
	})
}

func savedConnectionButton(c *ui.Context, colors theme.Palette, icon *ui.SVG, name, detail string, enabled bool) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c).Label(name).Description(detail).Tooltip(detail).Disabled(!enabled).
		FillWidth().MinHeight(48).Padding(7, 8).Justify(ui.Start).Radius(9).FocusRingOffset(-2)
	surface := colors.PanelRaised
	if row.Pressed() {
		surface = t.SurfacePressed
	} else if row.Hovered() {
		surface = t.SurfaceHover
	}
	return row.Background(surface).Border(1, t.Border).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(9).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(30, 30).Shrink(0).Radius(7).Center().Background(t.Accent.Alpha(0.12)).Children(func() {
				ui.Icon(c, icon).FontSize(16).TextColor(t.Accent).Role(ui.RoleNone)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontSize(13).FontWeight(600).SingleLine()
				ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		})
	})
}
