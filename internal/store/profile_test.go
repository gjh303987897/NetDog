package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"netdog/internal/brand"
	"netdog/internal/domain"
)

func TestMigrateDesktopProfile(t *testing.T) {
	t.Setenv("NETDOG_SECRET", "")
	t.Setenv("NETCATTY_SECRET", "previous-encryption-key")
	base := t.TempDir()
	previous := filepath.Join(base, "netcatty-native")
	vault, err := Open(filepath.Join(previous, "native"))
	if err != nil {
		t.Fatal(err)
	}
	state := State{Hosts: []domain.Host{{ID: "edge-1", Hostname: "edge.example.com", Password: "saved-password"}}}
	if err := vault.Save(state); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(vault.Path())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"native/vault.json.sync-base":          `{"version":4}`,
		"native/revisions/earlier.json":        `{"version":4}`,
		"native/sftp-transfers.json":           `[]`,
		"plugins/.state/plugins.json":          `{"version":1,"plugins":{}}`,
		"plugins/community.test/plugin.json":   `{"id":"community.test"}`,
		"plugins/community.test/plugin.wasm":   "\x00asm",
		"known_hosts":                          "example.com ssh-ed25519 example",
		"bridge.json":                          `{"token":"old-live-token"}`,
		"native/vault.json.tmp":                "interrupted write",
		"plugins/.install-staging/plugin.json": "{}",
	}
	for name, content := range files {
		path := filepath.Join(previous, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := MigrateDesktopProfile(base); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NETDOG_SECRET", "previous-encryption-key")
	t.Setenv("NETCATTY_SECRET", "")
	current := filepath.Join(base, brand.Name)
	migrated, err := Open(filepath.Join(current, "native"))
	if err != nil {
		t.Fatal(err)
	}
	loaded, found, err := migrated.Load()
	if err != nil || !found || len(loaded.Hosts) != 1 || loaded.Hosts[0].Password != "saved-password" {
		t.Fatal("previous profile's encrypted host was not restored")
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(current, name))
		switch name {
		case "bridge.json", "native/vault.json.tmp", "plugins/.install-staging/plugin.json",
			"plugins/.state/plugins.json", "plugins/community.test/plugin.json", "plugins/community.test/plugin.wasm":
			if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("unexpected copied transient file %s", name)
			}
		default:
			if err != nil || string(got) != want {
				t.Errorf("missing or changed copied file %s: %v", name, err)
			}
		}
	}
	if err := migrated.Save(State{}); err != nil {
		t.Fatal(err)
	}
	if err := MigrateDesktopProfile(base); err != nil {
		t.Fatal(err)
	}
	loaded, found, err = migrated.Load()
	if err != nil || !found || len(loaded.Hosts) != 0 {
		t.Fatal("starting again replaced the NetDog profile")
	}
	if after, err := os.ReadFile(vault.Path()); err != nil || !bytes.Equal(after, original) {
		t.Fatal("migration changed the previous profile")
	}
}
