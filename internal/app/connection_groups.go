package app

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

type savedConnection struct {
	domain.ConnectionGroupMember
	section      Section
	name, detail string
	protocol     string
	host         *domain.Host
	database     *domain.DatabaseConnection
	proxmox      *domain.ProxmoxConnection
}

func hostConnectionRef(host domain.Host) domain.ConnectionRef {
	return domain.ConnectionRef{Kind: domain.HostConnection, ID: host.ID}
}

func databaseConnectionRef(id string) domain.ConnectionRef {
	return domain.ConnectionRef{Kind: domain.DatabaseConnectionKind, ID: id}
}

func proxmoxConnectionRef(id string) domain.ConnectionRef {
	return domain.ConnectionRef{Kind: domain.ProxmoxConnectionKind, ID: id}
}

func savedHostSection(host domain.Host) Section {
	if host.Protocol == domain.ProtocolVNC {
		return SectionVNC
	}
	return SectionKnownHosts
}

func (a *App) connectionCatalog() []savedConnection {
	return a.savedConnections(false)
}

func (a *App) savedConnections(includeDesktopOnly bool) []savedConnection {
	a.loadProxmoxConnections()
	a.loadDatabaseConnections()
	var catalog []savedConnection
	for i := range a.Hosts {
		host := &a.Hosts[i]
		if !includeDesktopOnly && a.mobile != nil && host.Protocol != domain.ProtocolSSH && !host.Protocol.IsRemoteDesktop() {
			continue
		}
		catalog = append(catalog, savedConnection{
			ConnectionGroupMember: domain.ConnectionGroupMember{Ref: hostConnectionRef(*host), Imported: host.Group},
			section:               savedHostSection(*host), name: host.Label, detail: host.Address(), protocol: strings.ToUpper(string(host.Protocol)), host: host,
		})
	}
	for i := range a.proxmox.connections {
		catalog = append(catalog, savedProxmoxConnection(&a.proxmox.connections[i]))
	}
	for i := range a.database.connections {
		catalog = append(catalog, savedDatabaseConnection(&a.database.connections[i]))
	}
	return catalog
}

func savedProxmoxConnection(config *domain.ProxmoxConnection) savedConnection {
	return savedConnection{
		ConnectionGroupMember: domain.ConnectionGroupMember{Ref: proxmoxConnectionRef(config.ID)},
		section:               SectionProxmox, name: config.Name, detail: config.Endpoint, protocol: "Proxmox VE", proxmox: config,
	}
}

func savedDatabaseConnection(config *domain.DatabaseConnection) savedConnection {
	name, location := config.Name, config.Address()
	if config.File != "" {
		location = config.File
		if name == "" {
			name = filepath.Base(config.File)
		}
	} else if config.Database != "" {
		location += " / " + config.Database
	}
	return savedConnection{
		ConnectionGroupMember: domain.ConnectionGroupMember{Ref: databaseConnectionRef(config.ID)},
		section:               SectionDatabase, name: name, detail: location, protocol: string(config.Engine), database: config,
	}
}

func (a *App) connectionGroupName(conn savedConnection) string {
	return a.connectionGroups.Name(conn.Ref, conn.Imported)
}

func (a *App) matchesConnection(conn savedConnection, query string) bool {
	for _, field := range []string{conn.name, conn.detail, conn.protocol, a.connectionGroupName(conn)} {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	if conn.host != nil {
		host := *conn.host
		host.Group = a.connectionGroupName(conn)
		return host.Matches(query)
	}
	return false
}

type connectionGroupDialog struct {
	section  Section
	selected map[domain.ConnectionRef]bool
	query    string
	name     string
	ungroup  bool
	pending  []domain.ConnectionGroupMove
	err      i18n.Message
}

func (a *App) openConnectionGroupDialog(section Section, selected domain.ConnectionRef) {
	dialog := &connectionGroupDialog{section: section, selected: make(map[domain.ConnectionRef]bool)}
	if selected.ID != "" {
		dialog.selected[selected] = true
	}
	a.connectionGroupEdit = dialog
}

func (a *App) saveConnectionGroup(dialog *connectionGroupDialog, catalog []savedConnection, now time.Time) {
	var members []domain.ConnectionGroupMember
	for _, conn := range catalog {
		if dialog.selected[conn.Ref] {
			members = append(members, conn.ConnectionGroupMember)
		}
	}
	if len(members) == 0 || len(members) != len(dialog.selected) {
		clear(dialog.selected)
		for _, member := range members {
			dialog.selected[member.Ref] = true
		}
		dialog.pending = nil
		dialog.err = i18n.M("A selected connection is no longer available. Review your selection.")
		return
	}
	target := strings.TrimSpace(dialog.name)
	if dialog.ungroup {
		target = ""
	} else if target == "" {
		return
	} else {
		// Use the spelling of an existing group if the user types its name.
		for _, conn := range catalog {
			if name := a.connectionGroupName(conn); domain.ConnectionGroupKey(name) == domain.ConnectionGroupKey(target) {
				target = name
				break
			}
		}
		dialog.name = target
	}
	changed := make(map[domain.ConnectionRef]bool)
	for _, member := range members {
		if domain.ConnectionGroupKey(a.connectionGroups.Name(member.Ref, member.Imported)) != domain.ConnectionGroupKey(target) {
			changed[member.Ref] = true
		}
	}
	updated, moves := a.connectionGroups.Assign(members, target)
	dialog.err = i18n.Message{}
	if len(moves) != 0 && !slices.Equal(moves, dialog.pending) {
		dialog.pending = moves
		return
	}
	next := a.connectionGroups
	next.ConnectionGroups = updated
	if dialog.err = a.persistConnectionGroups(next); dialog.err.Empty() {
		a.showGroupMove(target, changed, now)
		a.connectionGroupEdit = nil
	}
}

func (a *App) persistConnectionGroups(next domain.ConnectionGroupState) i18n.Message {
	if a.store == nil || a.connectionGroupError != nil {
		return i18n.M("Connection groups are unavailable.")
	}
	if err := a.store.SaveConnectionGroups(next); err != nil {
		return i18n.M("Could not save connection groups: %s", err)
	}
	a.connectionGroups = next
	a.groupNotice = i18n.Message{}
	return i18n.Message{}
}
