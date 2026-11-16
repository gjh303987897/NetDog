package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"netcatty/internal/domain"
	"netcatty/internal/testutil/keytest"
)

func TestSSHKeyFileImportAndEncryptedVault(t *testing.T) {
	fixture := keytest.New(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(path, []byte(fixture.Encrypted), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := ReadSSHKeyFile(path)
	if err != nil || !file.Encrypted {
		t.Fatal("extensionless encrypted private key was not imported")
	}
	key, err := domain.PrepareSSHKey(domain.SSHKey{ID: "identity", Label: "Deploy",
		PrivateKey: file.PrivateKey, Passphrase: fixture.Passphrase})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(State{Keys: []domain.SSHKey{key}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "BEGIN OPENSSH PRIVATE KEY") ||
		strings.Contains(string(raw), fixture.Passphrase) || !strings.Contains(string(raw), encryptedPrefix) {
		t.Fatal("keychain private material or passphrase was not encrypted at rest")
	}
	saved, found, err := s.Load()
	if err != nil || !found || len(saved.Keys) != 1 || saved.Keys[0] != key {
		t.Fatal("keychain credentials did not survive relaunch")
	}
	for _, path := range []string{dir, filepath.Join(dir, "missing")} {
		if _, err := ReadSSHKeyFile(path); err == nil {
			t.Fatal("directory or missing file accepted as a key")
		}
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", domain.MaxSSHKeyFileSize+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSSHKeyFile(path); err == nil {
		t.Fatal("oversized key file accepted")
	}
	if err := os.WriteFile(path, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSSHKeyFile(path); err == nil {
		t.Fatal("non-key file accepted")
	}
}
