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

func TestReassignConnectionGroupPreservesLayoutAndImportedMembership(t *testing.T) {
	host := ConnectionRef{Kind: HostConnection, ID: "same"}
	db := ConnectionRef{Kind: DatabaseConnectionKind, ID: "same"}
	members := []ConnectionGroupMember{{Ref: host, Imported: "Lab"}, {Ref: db}}
	original := ConnectionGroupState{
		ConnectionGroups: ConnectionGroups{db.Key(): "LAB"},
		Collapsed:        map[string]bool{"lab": true, "other": true},
	}
	withSection := original.WithServiceSectionCollapsed("lab", true)
	if !withSection.WithCollapsed("lab", false).CollapsedServiceSections["lab"] ||
		!withSection.WithServiceSectionCollapsed("lab", false).Collapsed["lab"] ||
		len(original.CollapsedServiceSections) != 0 {
		t.Fatal("service section and custom group layouts are not independent")
	}
	renamed := original.ReassignGroup(members, "lab", "Office", false)
	if renamed.Name(host, "Lab") != "Office" || renamed.Name(db, "") != "Office" ||
		!maps.Equal(renamed.Collapsed, map[string]bool{"office": true, "other": true}) {
		t.Fatalf("rename did not move both memberships with their layout: %+v", renamed)
	}
	merged := renamed.ReassignGroup(members, "office", "Production", true)
	if merged.Name(host, "Lab") != "Production" || merged.Name(db, "") != "Production" ||
		!maps.Equal(merged.Collapsed, map[string]bool{"other": true}) {
		t.Fatalf("merge replaced the destination layout: %+v", merged)
	}
	disbanded := merged.WithCollapsed("production", true).ReassignGroup(members, "production", "", false)
	if disbanded.Name(host, "Lab") != "" || disbanded.Name(db, "") != "" ||
		!maps.Equal(disbanded.Collapsed, map[string]bool{"other": true}) {
		t.Fatalf("disband restored an imported group or retained its layout: %+v", disbanded)
	}
	if original.Name(host, "Lab") != "Lab" || original.Name(db, "") != "LAB" ||
		!maps.Equal(original.Collapsed, map[string]bool{"lab": true, "other": true}) {
		t.Fatalf("planning a change mutated the original state: %+v", original)
	}
}
