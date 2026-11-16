package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"netcatty/internal/domain"
)

func TestJumpHostPersistenceAndImport(t *testing.T) {
	t.Setenv("NETCATTY_SECRET", "jump-host-test")
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "import.json")
	data := `{"hosts":[{"id":"jump","hostname":"gateway","username":"jump-user","password":"jump-secret"},{"id":"target","hostname":"device","username":"device-user","password":"device-secret","jumpHostId":"jump","proxyProfileId":"preserved"}]}`
	if err := os.WriteFile(source, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ImportNetcatty(source); err != nil || n != 2 {
		t.Fatalf("import: count=%d err=%v", n, err)
	}
	for range 2 {
		state, _, err := s.Load()
		if err != nil {
			t.Fatal(err)
		}
		route, err := domain.SSHRoute(state.Hosts[1], state.Hosts)
		if err != nil || len(route) != 2 || route[0].Password != "jump-secret" || route[1].Password != "device-secret" {
			t.Fatalf("route credentials or reference lost: %v", err)
		}
		if state.Hosts[1].ProxyProfileID != "preserved" {
			t.Fatal("unrelated imported field lost")
		}
		if err := s.Save(state); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(s.Path())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "jump-secret") || strings.Contains(string(raw), "device-secret") {
			t.Fatal("plaintext credential persisted")
		}
	}
}

func TestOldVaultWithoutJumpHostsStillConnectsDirectly(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"version":4,"hosts":[{"id":"old","hostname":"old.example.net"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	route, err := domain.SSHRoute(state.Hosts[0], state.Hosts)
	if err != nil || len(route) != 1 || route[0].JumpHostID != "" {
		t.Fatal("old direct connection changed")
	}
}
