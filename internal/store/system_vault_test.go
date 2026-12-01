package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"netdog/internal/domain"
	"netdog/internal/testutil/keytest"
)

var errTestKeyNotFound = errors.New("test credential not found")

type testSecretStore struct {
	data   []byte
	setErr error
	sets   int
}

func (m *testSecretStore) Get(string) ([]byte, error) {
	if m.data == nil {
		return nil, errTestKeyNotFound
	}
	return bytes.Clone(m.data), nil
}

func (m *testSecretStore) Set(_ string, data []byte) error {
	m.sets++
	if m.setErr != nil {
		return m.setErr
	}
	m.data = bytes.Clone(data)
	return nil
}

func TestSystemVaultMigratesVaultAndLocalFiles(t *testing.T) {
	t.Setenv("NETDOG_SECRET", "old explicit vault key")
	dir := t.TempDir()
	old, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fixture := keytest.New(t)
	state := State{
		Hosts: []domain.Host{{Hostname: "host", Password: "secret", PrivateKey: "enc:v1:opaque"}},
		Keys:  []domain.SSHKey{{ID: "key", PrivateKey: fixture.Encrypted, Passphrase: fixture.Passphrase}},
	}
	if err := old.Save(state); err != nil {
		t.Fatal(err)
	}
	backupName := fileName + demoBackupSuffix
	if err := old.backupBeforeDemoCleanup(readSystemVaultFile(t, dir, fileName)); err != nil {
		t.Fatal(err)
	}
	originals := make(map[string][]byte)
	for _, name := range []string{databaseConnectionsFile, proxmoxConnectionsFile, connectionGroupsFile, recentConnectionsFile} {
		if err := old.saveLocalConnections(name, []string{"test connection metadata"}); err != nil {
			t.Fatal(err)
		}
		originals[name] = readSystemVaultFile(t, dir, name)
	}
	secrets := &testSecretStore{}
	s, err := OpenSystemVault(dir, secrets, errTestKeyNotFound)
	if err != nil {
		t.Fatal(err)
	}
	if len(secrets.data) != 32 || bytes.Equal(secrets.data, secretKey()) || secrets.sets != 1 {
		t.Fatal("expected a fresh 32-byte system key")
	}
	if backup := readSystemVaultFile(t, dir, backupName); bytes.Contains(backup, []byte(encryptedPrefix)) || !bytes.Contains(backup, []byte(systemEncryptedPrefix)) {
		t.Fatal("the pre-upgrade recovery copy still uses the old key")
	}
	t.Setenv("NETDOG_SECRET", "unrelated key")
	appState, found, err := s.LoadForApp()
	if err != nil || !found {
		t.Fatalf("load migrated vault: %v", err)
	}
	key := appState.Keys[0]
	if appState.Hosts[0].Password != "secret" || appState.Hosts[0].PrivateKey != "enc:v1:opaque" ||
		!strings.HasPrefix(key.PrivateKey, systemEncryptedPrefix) || !strings.HasPrefix(key.Passphrase, systemEncryptedPrefix) || key.PublicKey != fixture.Public {
		t.Fatal("migration did not preserve credentials and populate public metadata while sealing the private key")
	}
	if plain, err := s.OpenSSHSecret(key.PrivateKey); err != nil || plain != fixture.Encrypted {
		t.Fatal("private key was not preserved", err)
	}
	for name := range originals {
		var got []string
		err := s.loadLocalConnections(name, &got)
		if err != nil || len(got) != 1 || got[0] != "test connection metadata" || !bytes.HasPrefix(readSystemVaultFile(t, dir, name), []byte(systemEncryptedPrefix)) {
			t.Fatalf("%s did not migrate: %v", name, err)
		}
	}

	// A crash between two atomic replaces can leave one file on the old key.
	t.Setenv("NETDOG_SECRET", "old explicit vault key")
	if err := os.WriteFile(filepath.Join(dir, proxmoxConnectionsFile), originals[proxmoxConnectionsFile], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, systemVaultCheckFile)); err != nil {
		t.Fatal(err)
	}
	before := readSystemVaultFile(t, dir, fileName)
	if _, err := OpenSystemVault(dir, secrets, errTestKeyNotFound); err != nil {
		t.Fatal(err)
	}
	if secrets.sets != 1 || !bytes.Equal(before, readSystemVaultFile(t, dir, fileName)) ||
		!bytes.HasPrefix(readSystemVaultFile(t, dir, proxmoxConnectionsFile), []byte(systemEncryptedPrefix)) {
		t.Fatal("mixed generations were not resumed without replacing the key")
	}
	for _, unavailable := range []*testSecretStore{{}, {data: make([]byte, 32)}} {
		if _, err := OpenSystemVault(dir, unavailable, errTestKeyNotFound); err == nil || unavailable.sets != 0 ||
			!bytes.Equal(before, readSystemVaultFile(t, dir, fileName)) {
			t.Fatal("missing or wrong system key changed the vault")
		}
	}
}

func TestSystemVaultLeavesOldDataWhenPreflightOrSecretWriteFails(t *testing.T) {
	dir := t.TempDir()
	old, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Save(State{Hosts: []domain.Host{{Password: "old password"}}}); err != nil {
		t.Fatal(err)
	}
	before := readSystemVaultFile(t, dir, fileName)
	aux := filepath.Join(dir, databaseConnectionsFile)
	if err := os.WriteFile(aux, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := &testSecretStore{setErr: errors.ErrUnsupported}
	if _, err := OpenSystemVault(dir, secrets, errTestKeyNotFound); err == nil || secrets.sets != 0 {
		t.Fatal("migration should preflight all files")
	}
	if err := os.Remove(aux); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSystemVault(dir, secrets, errTestKeyNotFound); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("want credential service error, got %v", err)
	}
	if !bytes.Equal(before, readSystemVaultFile(t, dir, fileName)) {
		t.Fatal("old vault changed before a system key was saved")
	}
}

func readSystemVaultFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
