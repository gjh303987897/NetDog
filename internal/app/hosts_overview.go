package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/theme"
)

func (a *App) savedConnectionGroups(c *ui.Context, colors theme.Palette) {
	a.loadProxmoxConnections()
	a.loadDatabaseConnections()
	query := strings.ToLower(strings.TrimSpace(a.Query))
	matches := func(fields ...string) bool {
		for _, field := range fields {
			if strings.Contains(strings.ToLower(field), query) {
				return true
			}
		}
		return false
	}
	heading := func(label string) {
		ui.Text(c, a.T(label)).Padding(6, 4, 0, 4).FontSize(12).FontWeight(600).TextColor(c.Theme().TextMuted)
	}
	if hosts := a.visibleHosts(true); len(hosts) > 0 {
		heading("Saved VNC connections")
		for _, host := range hosts {
			if a.mobile != nil {
				a.mobileHostRow(c, host)
			} else {
				a.hostRow(c, colors, host)
			}
		}
	}
	if a.proxmox.loadError != nil {
		ui.Text(c, a.T("Could not load saved Proxmox connections.")).TextColor(c.Theme().Danger)
	}
	type connectionKey struct {
		section Section
		id      string
	}
	shown := false
	for _, config := range a.proxmox.connections {
		if !matches(config.Name, config.Endpoint) {
			continue
		}
		if !shown {
			heading("Saved Proxmox connections")
			shown = true
		}
		if savedConnectionRow(c.Key(connectionKey{SectionProxmox, config.ID}), colors, iconHosts, config.Name, config.Endpoint, true) {
			a.connectProxmox(config)
			c.Invalidate()
		}
	}
	if a.database.loadError != nil {
		ui.Text(c, a.T("Could not load saved database connections.")).TextColor(c.Theme().Danger)
	}
	shown = false
	for _, config := range a.database.connections {
		engine := string(config.Engine)
		if !matches(config.Name, engine, config.Address(), config.Database, config.File) {
			continue
		}
		if !shown {
			heading("Saved database connections")
			shown = true
		}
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
		if savedConnectionRow(c.Key(connectionKey{SectionDatabase, config.ID}), colors, iconDatabase, name, detail, supported) {
			a.connectDatabase(config, "")
			c.Invalidate()
		}
	}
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
