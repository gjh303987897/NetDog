package store

import (
	"bytes"
	"os"
	"testing"

	"netcatty/internal/domain"
)

func TestVaultUsesProvidedCredentialKey(t *testing.T) {
	dir := t.TempDir()
	key := [32]byte{1, 2, 3}
	s, err := OpenWithKey(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	state := State{Hosts: []domain.Host{{Hostname: "server.example.net", Password: "keyed-vault-test-secret"}}}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(state.Hosts[0].Password)) || !bytes.Contains(data, []byte(encryptedPrefix)) {
		t.Fatal("vault did not encrypt the password with the existing format")
	}
	reopened, err := OpenWithKey(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	loaded, found, err := reopened.Load()
	if err != nil || !found || loaded.Hosts[0].Password != state.Hosts[0].Password {
		t.Fatalf("reopen the vault with the original key: found=%t error=%v", found, err)
	}
	wrong, err := OpenWithKey(dir, [32]byte{4, 5, 6})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := wrong.Load(); err == nil {
		t.Fatal("the incorrect key opened the vault")
	}
}
