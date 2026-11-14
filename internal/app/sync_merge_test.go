package app

import (
	"testing"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

func TestMergeSyncedStateThreeWay(t *testing.T) {
	base := store.State{Hosts: []domain.Host{{ID: "a", Label: "A", Hostname: "a"}, {ID: "b", Label: "B", Hostname: "b"}}}
	local := store.State{Hosts: []domain.Host{{ID: "a", Label: "Local", Hostname: "a"}, {ID: "b", Label: "B", Hostname: "b"}}}
	remote := store.State{Hosts: []domain.Host{{ID: "a", Label: "A", Hostname: "a"}, {ID: "b", Label: "Remote", Hostname: "b"}}}
	merged, conflicts := mergeSyncedState(base, local, remote, false)
	if len(conflicts) != 0 {
		t.Fatalf("conflicts = %+v", conflicts)
	}
	if merged.Hosts[0].Label != "Local" || merged.Hosts[1].Label != "Remote" {
		t.Fatalf("merged = %+v", merged.Hosts)
	}
}

func TestMergeSyncedStateConflictPreference(t *testing.T) {
	base := store.State{Hosts: []domain.Host{{ID: "a", Label: "A", Hostname: "a"}}}
	local := store.State{Hosts: []domain.Host{{ID: "a", Label: "Local", Hostname: "a"}}}
	remote := store.State{Hosts: []domain.Host{{ID: "a", Label: "Remote", Hostname: "a"}}}
	merged, conflicts := mergeSyncedState(base, local, remote, true)
	if len(conflicts) != 1 || merged.Hosts[0].Label != "Remote" {
		t.Fatalf("merged=%+v conflicts=%+v", merged.Hosts, conflicts)
	}
}

func TestMergeSyncedStateRemoteDeletion(t *testing.T) {
	base := store.State{Hosts: []domain.Host{{ID: "a", Label: "A", Hostname: "a"}}}
	local := store.State{Hosts: []domain.Host{{ID: "a", Label: "A", Hostname: "a"}}}
	merged, conflicts := mergeSyncedState(base, local, store.State{}, false)
	if len(conflicts) != 0 || len(merged.Hosts) != 0 {
		t.Fatalf("merged=%+v conflicts=%+v", merged.Hosts, conflicts)
	}
}
