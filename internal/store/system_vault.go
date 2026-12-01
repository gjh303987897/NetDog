package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type SecretStore interface {
	Get(string) ([]byte, error)
	Set(string, []byte) error
}

const (
	desktopVaultKey       = "desktop-vault-encryption-key"
	systemVaultCheckFile  = ".system-vault-check"
	systemVaultCheckValue = "NetDog desktop vault key"
)

// OpenSystemVault verifies every file before publishing any changes. A key
// is committed to the system first, so interrupted upgrades can read both
// generations and resume. Never recreate a missing key for existing v2 data.
func OpenSystemVault(dir string, secrets SecretStore, notFound error) (*Store, error) {
	s, err := Open(dir)
	if err != nil {
		return nil, err
	}
	lock, err := lockVaultMigration(dir)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	saved, err := secrets.Get(desktopVaultKey)
	defer clear(saved)
	create := errors.Is(err, notFound)
	var key [32]byte
	switch {
	case create:
		rand.Read(key[:])
	case err != nil:
		return nil, fmt.Errorf("read system vault key: %w", err)
	case len(saved) != len(key):
		return nil, errors.New("invalid system vault key length")
	default:
		copy(key[:], saved)
	}
	s.systemKey = true
	s.credentialKey = &key
	checkPath := filepath.Join(dir, systemVaultCheckFile)
	check, err := os.ReadFile(checkPath)
	verified := err == nil
	switch {
	case verified:
		if create {
			return nil, errors.New("system vault key is missing")
		}
		plain, err := s.decryptSecret(string(check))
		if err != nil {
			return nil, err
		}
		if plain != systemVaultCheckValue || !strings.HasPrefix(string(check), systemEncryptedPrefix) {
			return nil, errors.New("invalid system vault key check")
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	updates, err := s.prepareSystemMigration(verified)
	if err != nil {
		return nil, err
	}
	if create {
		if err := secrets.Set(desktopVaultKey, key[:]); err != nil {
			return nil, fmt.Errorf("save system vault key: %w", err)
		}
	}
	for _, update := range updates {
		if err := replacePrivateFile(update.path, update.data); err != nil {
			return nil, fmt.Errorf("publish migrated %s: %w", filepath.Base(update.path), err)
		}
	}
	if !verified {
		check, err := s.encryptSecret(systemVaultCheckValue)
		if err != nil {
			return nil, err
		}
		if err := replacePrivateFile(checkPath, []byte(check)); err != nil {
			return nil, err
		}
	}
	return s, nil
}

type vaultUpdate struct {
	path string
	data []byte
}

func (s *Store) prepareSystemMigration(verified bool) ([]vaultUpdate, error) {
	var updates []vaultUpdate
	for _, name := range []string{fileName, fileName + demoBackupSuffix, databaseConnectionsFile, proxmoxConnectionsFile, connectionGroupsFile, recentConnectionsFile} {
		path := filepath.Join(filepath.Dir(s.path), name)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var next []byte
		if name == fileName || name == fileName+demoBackupSuffix {
			next, err = s.rekeyVaultJSON(data, verified)
		} else {
			next, err = s.rekeyConnections(data, verified)
		}
		if err != nil {
			return nil, fmt.Errorf("verify %s for system vault: %w", name, err)
		}
		if next != nil {
			updates = append(updates, vaultUpdate{path, next})
		}
	}
	return updates, nil
}

func (s *Store) rekeyConnections(data []byte, verified bool) ([]byte, error) {
	value := string(data)
	if !nativeCiphertext(value) {
		return nil, errors.New("unrecognized connections file")
	}
	if verified && strings.HasPrefix(value, systemEncryptedPrefix) {
		return nil, nil
	}
	plain, err := s.decryptSecret(value)
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(plain)) {
		return nil, errors.New("invalid connections file")
	}
	if strings.HasPrefix(value, systemEncryptedPrefix) {
		return nil, nil
	}
	next, err := s.encryptPlaintext(plain)
	return []byte(next), err
}

func (s *Store) rekeyVaultJSON(data []byte, verified bool) ([]byte, error) {
	// Decode the state for schema validation, but rewrite only credential fields
	// so properties from old imports survive the encryption upgrade.
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, err
	}
	if state.Version > currentVersion {
		return nil, errors.New("unsupported vault version")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errors.New("invalid vault object")
	}
	changed := false
	rekey := func(record map[string]json.RawMessage, fields ...string) error {
		for _, field := range fields {
			if record[field] == nil {
				continue
			}
			var value string
			if err := json.Unmarshal(record[field], &value); err != nil {
				return err
			}
			if verified && strings.HasPrefix(value, systemEncryptedPrefix) {
				continue
			}
			plain, err := s.OpenSSHSecret(value)
			if err != nil {
				return err
			}
			if plain == "" || strings.HasPrefix(value, systemEncryptedPrefix) ||
				(strings.HasPrefix(value, legacyPrefix) && plain == value) {
				continue
			}
			next, err := s.encryptPlaintext(plain)
			if err != nil {
				return err
			}
			if next != value {
				record[field], _ = json.Marshal(next)
				changed = true
			}
		}
		return nil
	}
	if raw := root["settings"]; raw != nil {
		var settings map[string]json.RawMessage
		if err := json.Unmarshal(raw, &settings); err != nil {
			return nil, err
		}
		if err := rekey(settings, "syncToken"); err != nil {
			return nil, err
		}
		root["settings"], _ = json.Marshal(settings)
	}
	for _, name := range []string{"hosts", "keys"} {
		if root[name] == nil {
			continue
		}
		var records []map[string]json.RawMessage
		if err := json.Unmarshal(root[name], &records); err != nil {
			return nil, err
		}
		for _, record := range records {
			if err := rekey(record, "password", "privateKey", "passphrase"); err != nil {
				return nil, err
			}
		}
		root[name], _ = json.Marshal(records)
	}
	if !changed {
		return nil, nil
	}
	return json.MarshalIndent(root, "", "  ")
}
