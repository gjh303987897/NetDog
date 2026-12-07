package store

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"netdog/internal/domain"
)

func TestConnectionGroupsPersistWithoutChangingVault(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	host := domain.Host{ID: "server", Hostname: "example.com", Group: "Imported"}
	if err := s.Save(State{Hosts: []domain.Host{host}}); err != nil {
		t.Fatal(err)
	}
	groups, err := s.LoadConnectionGroups()
	if err != nil || len(groups.ConnectionGroups) != 0 || len(groups.Collapsed) != 0 || len(groups.CollapsedServiceSections) != 0 {
		t.Fatalf("old vault returned groups %v, %v", groups, err)
	}
	memberships := domain.ConnectionGroups{"host:server": "", "database:server": "Data center"}
	if err := s.saveLocalConnections(connectionGroupsFile, memberships); err != nil {
		t.Fatal(err)
	}
	legacy, err := s.LoadConnectionGroups()
	if err != nil || !maps.Equal(legacy.ConnectionGroups, memberships) || len(legacy.Collapsed) != 0 || len(legacy.CollapsedServiceSections) != 0 {
		t.Fatalf("previous group format loaded as %v, %v", legacy, err)
	}
	want := legacy.WithCollapsed("data center", true).WithServiceSectionCollapsed("recent-connections", true)
	if err := s.SaveConnectionGroups(want); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.LoadConnectionGroups()
	if err != nil || !maps.Equal(got.ConnectionGroups, want.ConnectionGroups) || !maps.Equal(got.Collapsed, want.Collapsed) ||
		!maps.Equal(got.CollapsedServiceSections, want.CollapsedServiceSections) {
		t.Fatalf("reopened groups = %v, %v", got, err)
	}
	state, found, err := reopened.Load()
	if err != nil || !found || len(state.Hosts) != 1 || state.Hosts[0].Group != host.Group {
		t.Fatalf("group save altered the vault: %+v, found = %v, err = %v", state.Hosts, found, err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(s.Path()), connectionGroupsFile), []byte("corrupted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.LoadConnectionGroups(); err == nil {
		t.Fatal("corruption was treated as a missing group file")
	}
}
