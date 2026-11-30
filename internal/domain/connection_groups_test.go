package domain

import (
	"maps"
	"slices"
	"testing"
)

func TestConnectionGroupAssignment(t *testing.T) {
	host := ConnectionRef{Kind: HostConnection, ID: "same"}
	db := ConnectionRef{Kind: DatabaseConnectionKind, ID: "same"}
	pve := ConnectionRef{Kind: ProxmoxConnectionKind, ID: "same"}
	groups := ConnectionGroups{db.Key(): "Production"}
	members := []ConnectionGroupMember{{host, " Lab "}, {db, ""}, {pve, ""}}
	updated, moves := groups.Assign(members, " production ")
	if !slices.Equal(moves, []ConnectionGroupMove{{host, "Lab"}}) {
		t.Fatalf("moves = %+v, want only the imported host", moves)
	}
	if !maps.Equal(groups, ConnectionGroups{db.Key(): "Production"}) ||
		!maps.Equal(updated, ConnectionGroups{host.Key(): "production", db.Key(): "production", pve.Key(): "production"}) {
		t.Fatalf("assignment changed the original or collided across types: %v -> %v", groups, updated)
	}
	cleared, moves := updated.Assign(members[:2], "")
	if len(moves) != 2 || cleared.Name(host, "Lab") != "" || cleared.Name(db, "") != "" || cleared.Name(pve, "") != "production" {
		t.Fatalf("ungrouping did not override the imported group and preserve unrelated members: %v, %v", cleared, moves)
	}
}
