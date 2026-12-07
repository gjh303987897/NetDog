package domain

import (
	"maps"
	"strings"
)

// ConnectionRef identifies a saved connection within its storage namespace.
// Host IDs are shared by SSH, VNC, RDP and the other saved-host protocols.
type ConnectionRef struct {
	Kind string
	ID   string
}

const (
	HostConnection         = "host"
	DatabaseConnectionKind = "database"
	ProxmoxConnectionKind  = "proxmox"
)

func (r ConnectionRef) Key() string { return r.Kind + ":" + r.ID }

func ConnectionGroupKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// ConnectionGroups stores overrides for the group imported with a saved host.
// An explicit empty override moves an imported host to Ungrouped.
type ConnectionGroups map[string]string

// ConnectionGroupState is the device-local directory layout and memberships.
type ConnectionGroupState struct {
	ConnectionGroups         `json:"memberships,omitempty"`
	Collapsed                map[string]bool `json:"collapsed,omitempty"`
	CollapsedServiceSections map[string]bool `json:"collapsedServiceSections,omitempty"`
}

func (s ConnectionGroupState) WithCollapsed(key string, collapsed bool) ConnectionGroupState {
	s.Collapsed = withCollapsed(s.Collapsed, key, collapsed)
	return s
}

func (s ConnectionGroupState) WithServiceSectionCollapsed(key string, collapsed bool) ConnectionGroupState {
	s.CollapsedServiceSections = withCollapsed(s.CollapsedServiceSections, key, collapsed)
	return s
}

func withCollapsed(current map[string]bool, key string, collapsed bool) map[string]bool {
	next := make(map[string]bool, len(current)+1)
	maps.Copy(next, current)
	if collapsed {
		next[key] = true
	} else {
		delete(next, key)
	}
	return next
}

// ReassignGroup moves all supplied members of source to target. Renaming
// carries the source layout along; merging keeps the target layout.
func (s ConnectionGroupState) ReassignGroup(members []ConnectionGroupMember, source, target string, merging bool) ConnectionGroupState {
	s.ConnectionGroups, _ = s.Assign(members, target)
	targetKey := ConnectionGroupKey(target)
	if source == targetKey {
		return s
	}
	if targetKey != "" && !merging {
		s = s.WithCollapsed(targetKey, s.Collapsed[source])
	}
	return s.WithCollapsed(source, false)
}

func (g ConnectionGroups) Name(ref ConnectionRef, imported string) string {
	if name, ok := g[ref.Key()]; ok {
		return name
	}
	return strings.TrimSpace(imported)
}

type ConnectionGroupMember struct {
	Ref      ConnectionRef
	Imported string
}

type ConnectionGroupMove struct {
	Ref  ConnectionRef
	From string
}

// Assign plans a batch on a copy so callers can confirm moves and save them
// before changing the active groups.
func (g ConnectionGroups) Assign(members []ConnectionGroupMember, target string) (ConnectionGroups, []ConnectionGroupMove) {
	target = strings.TrimSpace(target)
	updated := make(ConnectionGroups, len(g)+len(members))
	maps.Copy(updated, g)
	var moves []ConnectionGroupMove
	for _, member := range members {
		previous := g.Name(member.Ref, member.Imported)
		if previous != "" && ConnectionGroupKey(previous) != ConnectionGroupKey(target) {
			moves = append(moves, ConnectionGroupMove{Ref: member.Ref, From: previous})
		}
		if target == strings.TrimSpace(member.Imported) {
			delete(updated, member.Ref.Key())
		} else {
			updated[member.Ref.Key()] = target
		}
	}
	return updated, moves
}
