package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/theme"
)

func (a *App) servicesPage(c *ui.Context, colors theme.Palette) {
	a.connectionListPage(c.Key("services-page"), colors, "All services", "", "Search services", &a.serviceQuery,
		func(c *ui.Context, height float32) {
			action, icon := a.T("New Local Terminal"), iconPlus
			if a.mobile != nil {
				action, icon = a.T("Persistent sessions"), iconTerminal
			}
			if connectionToolbarButton(c.Key("open"), icon, action, action, height).Clicked() {
				if a.mobile != nil {
					a.Section = SectionPersistentSSH
				} else {
					a.OpenLocalTerminal()
				}
				c.Invalidate()
			}
		}, func(c *ui.Context) {
			a.savedConnectionGroups(c, colors)
		})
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
		} else {
			ungrouped[conn.section] = append(ungrouped[conn.section], conn)
		}
	}
	drawGroupedConnections(a, c.Key("custom-groups"), grouped, query != "", a.connectionGroupName, connectionCards[savedConnection], func(c *ui.Context, conn savedConnection) {
		a.overviewConnectionCard(c, colors, conn, false)
	})
	for _, service := range []struct {
		section                      Section
		title, action, empty, failed string
		err                          error
	}{
		{SectionKnownHosts, "Saved hosts", "Manage hosts", "No saved hosts", "", nil},
		{SectionVNC, "Saved VNC connections", "Manage VNC", "No VNC connections saved.", "", nil},
		{SectionProxmox, "Saved Proxmox connections", "Manage Proxmox VE", "No Proxmox connections saved.", "Could not load saved Proxmox connections.", a.proxmox.loadError},
		{SectionDatabase, "Saved database connections", "Manage databases", "No database connections saved.", "Could not load saved database connections.", a.database.loadError},
	} {
		connections := ungrouped[service.section]
		a.serviceGroup(c, string(service.section), service.title, query != "" && len(connections) != 0, func(c *ui.Context, height float32) {
			a.manageServiceButton(c, service.section, service.action, height)
		}, func(c *ui.Context) {
			if service.err != nil {
				ui.Text(c, a.T(service.failed)).TextColor(c.Theme().Danger)
				return
			}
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
				a.overviewConnectionCard(c, colors, conn, false)
			})
		})
	}
}

func (a *App) overviewConnectionCard(c *ui.Context, colors theme.Palette, conn savedConnection, recent bool) {
	c = c.Key(conn.Ref.Key())
	switch {
	case conn.host != nil:
		a.hostConnectionCard(c, colors, *conn.host, false, recent)
	case conn.proxmox != nil:
		connectionCardSlot(c).Children(func() {
			content := connectionCardContent{
				name: conn.name, address: conn.detail, protocol: conn.protocol,
				badge: func() { connectionIconBadge(c, iconContainer, connectionProxmoxTint) },
			}
			if !recent {
				content.groupRef = conn.Ref
			}
			a.connectionCard(c, colors, content, true, false, "", nil, func() { a.connectProxmox(*conn.proxmox) })
		})
	case conn.database != nil:
		a.databaseConnectionCard(c, colors, *conn.database, false, recent)
	}
}

func (a *App) serviceGroup(c *ui.Context, key, title string, showMatch bool, manage func(*ui.Context, float32), content func(*ui.Context)) {
	t := c.Theme()
	c = c.Key(key)
	expanded := showMatch || !a.connectionGroups.CollapsedServiceSections[key]
	height := float32(27)
	if a.mobile != nil {
		height = 44
	}
	label := a.T(title)
	group := ui.Column(c).FillWidth().MinWidth(0).Gap(6)
	progress := disclosureProgress(c, group, expanded, strings.TrimSpace(a.serviceQuery) != "", disclosureDuration)
	group.Children(func() {
		if manage != nil {
			ui.Divider(c).Background(t.Border)
		}
		ui.Row(c.Key("heading")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			toggle := ui.ButtonBase(c.Key("toggle")).Label(label).Expanded(expanded).Disabled(showMatch).
				Grow(1).MinWidth(0).Height(height).Radius(7).Padding(0, 4).FocusRingOffset(-2).
				Gap(6).Justify(ui.Start)
			if !showMatch && (toggle.Hovered() || toggle.Pressed()) {
				toggle.Background(t.SurfaceHover)
			}
			toggle.Children(func() {
				disclosureArrow(c, progress)
				if manage == nil {
					ui.Icon(c, iconClock).FontSize(16).TextColor(t.TextMuted).Shrink(0).Role(ui.RoleNone)
				}
				heading := ui.Text(c, label).MinWidth(0).SingleLine().Ellipsis("…").FontSize(15).FontWeight(600)
				if manage == nil {
					heading.TextColor(t.TextMuted)
				}
			})
			if toggle.Clicked() {
				next := a.connectionGroups.WithServiceSectionCollapsed(key, expanded)
				if a.store == nil {
					a.connectionGroups = next
				} else {
					a.groupNotice = a.persistConnectionGroups(next)
				}
				expanded = !a.connectionGroups.CollapsedServiceSections[key]
				c.Invalidate()
			}
			if manage != nil {
				manage(c.Key("manage"), height)
			}
		})
		body := c.Key("contents")
		disclosureBody(body, expanded, progress, func() { content(body) })
	})
}

func (a *App) manageServiceButton(c *ui.Context, section Section, action string, height float32) {
	if connectionToolbarButton(c, iconSettings, a.T("Manage"), a.T(action), height).Clicked() {
		if section == SectionKnownHosts && a.mobile != nil {
			a.showMobilePage(mobileHosts)
		} else {
			a.Section = section
		}
		_ = a.persist()
		c.Invalidate()
	}
}

func (a *App) serviceEmptyState(c *ui.Context, label string) {
	ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted).Padding(0, 0, 4, 0)
}
