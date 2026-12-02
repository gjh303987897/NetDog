package app

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

type recentConnectionState struct {
	history    domain.RecentConnections
	pending    map[string]domain.ConnectionRef
	loadError  error
	saveFailed bool
}

func (a *App) trackRecentConnection(id string, ref domain.ConnectionRef) {
	if ref.ID == "" {
		return
	}
	if a.recent.pending == nil {
		a.recent.pending = make(map[string]domain.ConnectionRef)
	}
	a.recent.pending[id] = ref
}

func (a *App) recordRecentConnection(id string) {
	ref, tracked := a.recent.pending[id]
	if !tracked {
		return
	}
	delete(a.recent.pending, id)
	a.rememberRecentConnection(ref)
}

func (a *App) rememberRecentConnection(ref domain.ConnectionRef) {
	if !a.hasRecentProfile(ref) {
		return
	}
	history := a.recent.history.Remember(ref)
	if slices.Equal(history, a.recent.history) && !a.recent.saveFailed {
		return
	}
	a.recent.history = history
	if a.store != nil && a.recent.loadError == nil {
		a.recent.saveFailed = a.store.SaveRecentConnections(history) != nil
	}
}

func (a *App) hasRecentProfile(ref domain.ConnectionRef) bool {
	switch ref.Kind {
	case domain.HostConnection:
		return slices.ContainsFunc(a.Hosts, func(host domain.Host) bool { return host.ID == ref.ID })
	case domain.DatabaseConnectionKind:
		return slices.ContainsFunc(a.database.connections, func(config domain.DatabaseConnection) bool { return config.ID == ref.ID })
	case domain.ProxmoxConnectionKind:
		return slices.ContainsFunc(a.proxmox.connections, func(config domain.ProxmoxConnection) bool { return config.ID == ref.ID })
	case domain.SQLiteFileConnection:
		return filepath.IsAbs(ref.ID)
	default:
		return false
	}
}

func (a *App) recentConnectionsView(c *ui.Context, colors theme.Palette, catalog []savedConnection, query string) {
	references := make(map[domain.ConnectionRef]savedConnection, len(catalog))
	for _, conn := range catalog {
		references[conn.Ref] = conn
	}
	section := c.Key("recent-connections")
	ui.Column(section).FillWidth().MinWidth(0).Gap(8).Children(func() {
		ui.Row(section).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(section, iconClock).FontSize(16).TextColor(c.Theme().TextMuted).Role(ui.RoleNone)
			ui.Text(section, a.T("Recent connections")).FontSize(15).FontWeight(600).TextColor(c.Theme().TextMuted)
		})
		var visible []savedConnection
		hasRecent := false
		for _, ref := range a.recent.history {
			conn, found := references[ref]
			if !found {
				if ref.Kind != domain.SQLiteFileConnection || !filepath.IsAbs(ref.ID) {
					continue
				}
				config := domain.DatabaseConnection{Engine: domain.SQLite, File: ref.ID, AllowEdits: a.database.editFiles}
				conn = savedDatabaseConnection(&config)
				conn.Ref = ref
			}
			hasRecent = true
			if a.matchesConnection(conn, query) {
				visible = append(visible, conn)
			}
		}
		connectionCards(section, visible, func(c *ui.Context, conn savedConnection) {
			a.overviewConnectionCard(c, colors, conn)
		})
		if a.recent.loadError != nil {
			ui.Text(section, a.T("Could not load recent connections.")).TextColor(c.Theme().Danger)
		} else if len(visible) == 0 {
			label := "No recent connections."
			if query != "" && hasRecent {
				label = "No matching connections."
			}
			a.serviceEmptyState(section, label)
		}
		if a.recent.saveFailed {
			ui.Text(section, a.T("Could not save recent connections.")).TextColor(c.Theme().Danger)
		}
	})
}
