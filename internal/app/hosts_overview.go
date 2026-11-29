package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/theme"
)

func (a *App) servicesPage(c *ui.Context, colors theme.Palette) {
	ui.Column(c.Key("services-page")).Fill().MinWidth(0).MinHeight(0).Background(colors.Panel).Children(func() {
		if a.mobile == nil {
			a.pageHeader(c, "Services", "", "New Local Terminal", func() { a.OpenLocalTerminal() })
		} else {
			ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Services")).FontSize(24).Bold().Grow(1).MinWidth(0)
				if ui.Button(c, a.T("Persistent sessions")).Height(44).Clicked() {
					a.Section = SectionPersistentSSH
				}
			})
			ui.Row(c).FillWidth().Padding(0, 12, 8, 12).Children(func() { a.serviceSearch(c) })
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
	a.loadProxmoxConnections()
	a.loadDatabaseConnections()
	query := strings.ToLower(strings.TrimSpace(a.serviceQuery))
	matches := func(fields ...string) bool {
		for _, field := range fields {
			if strings.Contains(strings.ToLower(field), query) {
				return true
			}
		}
		return false
	}
	empty := func(label string) {
		if query != "" {
			label = "No matching connections."
		}
		ui.Text(c, a.T(label)).Padding(2, 4, 6, 4).TextColor(c.Theme().TextMuted)
	}
	a.serviceGroup(c, SectionVNC, "Saved VNC connections", "Manage VNC", func() {
		hosts := a.filterHosts(true, query)
		if len(hosts) == 0 {
			empty("No VNC connections saved.")
		}
		for _, host := range hosts {
			if a.mobile != nil {
				a.mobileHostRow(c, host)
			} else {
				a.hostRow(c, colors, host)
			}
		}
	})
	a.serviceGroup(c, SectionProxmox, "Saved Proxmox connections", "Manage Proxmox VE", func() {
		if a.proxmox.loadError != nil {
			ui.Text(c, a.T("Could not load saved Proxmox connections.")).TextColor(c.Theme().Danger)
			return
		}
		shown := false
		for _, config := range a.proxmox.connections {
			if !matches(config.Name, config.Endpoint) {
				continue
			}
			shown = true
			if savedConnectionRow(c.Key(config.ID), colors, iconHosts, config.Name, config.Endpoint, true) {
				a.connectProxmox(config)
				c.Invalidate()
			}
		}
		if !shown {
			empty("No Proxmox connections saved.")
		}
	})
	a.serviceGroup(c, SectionDatabase, "Saved database connections", "Manage databases", func() {
		if a.database.loadError != nil {
			ui.Text(c, a.T("Could not load saved database connections.")).TextColor(c.Theme().Danger)
			return
		}
		shown := false
		for _, config := range a.database.connections {
			engine := string(config.Engine)
			if !matches(config.Name, engine, config.Address(), config.Database, config.File) {
				continue
			}
			shown = true
			name, location := config.Name, config.Address()
			if config.File != "" {
				location = config.File
				if name == "" {
					name = filepath.Base(config.File)
				}
			} else if config.Database != "" {
				location += " / " + config.Database
			}
			supported := config.Engine.Supported()
			detail := engine + " · " + location
			if !supported {
				detail = engine + " · " + a.T("This database engine is no longer supported.")
			}
			if savedConnectionRow(c.Key(config.ID), colors, iconDatabase, name, detail, supported) {
				a.connectDatabase(config, "")
				c.Invalidate()
			}
		}
		if !shown {
			empty("No database connections saved.")
		}
	})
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

func savedConnectionRow(c *ui.Context, colors theme.Palette, icon *ui.SVG, name, detail string, enabled bool) bool {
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
	}).Clicked()
}
