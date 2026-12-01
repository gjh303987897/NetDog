package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"netdog/internal/domain"
)

// Revision is a saved sync snapshot.
type Revision struct {
	Name string
	Time time.Time
}

const (
	currentVersion = 4
	fileName       = "vault.json"
)

// State is the native shell data persisted between launches.
type State struct {
	Version       int                           `json:"version"`
	Section       string                        `json:"section"`
	Selected      string                        `json:"selected,omitempty"`
	Hosts         []domain.Host                 `json:"hosts"`
	Settings      domain.Settings               `json:"settings"`
	Keys          []domain.SSHKey               `json:"keys,omitempty"`
	Snippets      []domain.Snippet              `json:"snippets,omitempty"`
	Known         []domain.KnownHost            `json:"knownHosts,omitempty"`
	Ports         []domain.PortForward          `json:"portForwards,omitempty"`
	OpenTabs      []domain.Session              `json:"openTabs,omitempty"`
	Layouts       map[string]*domain.Pane       `json:"layouts,omitempty"`
	PersistentSSH []domain.PersistentSSHSession `json:"persistentSSH,omitempty"`
}

// Store writes one state snapshot to a private application directory.
type Store struct {
	path          string
	credentialKey *[32]byte
	systemKey     bool
}

// Open creates the state directory and returns its store.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create native state directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "revisions"), 0o700); err != nil {
		return nil, err
	}
	return &Store{path: filepath.Join(dir, fileName)}, nil
}

// OpenWithKey uses an application-provided AES-256 key for credentials.
// The caller owns secure storage of the key. The vault format is unchanged.
func OpenWithKey(dir string, key [32]byte) (*Store, error) {
	s, err := Open(dir)
	if err != nil {
		return nil, err
	}
	s.credentialKey = &key
	return s, nil
}

// SaveRevision keeps a bounded history of sync snapshots.
func (s *Store) SaveRevision(state State) error {
	state.Version = currentVersion
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	dir := filepath.Join(filepath.Dir(s.path), "revisions")
	name := time.Now().UTC().Format("20060102T150405.000000000") + ".json"
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		return err
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) > 20 {
		for _, entry := range entries[:len(entries)-20] {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
	return nil
}

// Revisions lists saved snapshots newest first.
func (s *Store) Revisions() ([]Revision, error) {
	dir := filepath.Join(filepath.Dir(s.path), "revisions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Revision, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, Revision{Name: entry.Name(), Time: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out, nil
}

// LoadRevision reads a saved snapshot.
func (s *Store) LoadRevision(name string) (State, error) {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(s.path), "revisions", filepath.Base(name)))
	if err != nil {
		return State{}, err
	}
	var state State
	return state, json.Unmarshal(data, &state)
}

// Path returns the state file path.
func (s *Store) Path() string {
	return s.path
}

// SaveSyncBase writes the last synced metadata baseline.
func (s *Store) SaveSyncBase(state State) error {
	state.Version = currentVersion
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	path := s.path + ".sync-base"
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// LoadSyncBase reads the last synced metadata baseline.
func (s *Store) LoadSyncBase() (State, error) {
	data, err := os.ReadFile(s.path + ".sync-base")
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	var state State
	return state, json.Unmarshal(data, &state)
}

// Load reads the current state. A missing file is not an error.
func (s *Store) Load() (State, bool, error) { return s.load(false) }

// LoadForApp keeps private keys and their passphrases sealed in the application model.
func (s *Store) LoadForApp() (State, bool, error) { return s.load(true) }

func (s *Store) load(sealedSSH bool) (State, bool, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, fmt.Errorf("read native state: %w", err)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, false, fmt.Errorf("decode native state: %w", err)
	}
	if state.Version > currentVersion {
		return State{}, false, fmt.Errorf("native state version %d is newer than %d", state.Version, currentVersion)
	}
	if state.Version < 3 {
		state.Settings.RestoreSessions = true
	}
	migrated, err := s.decryptState(&state, sealedSSH)
	if err != nil {
		return State{}, false, err
	}
	for i := range state.Hosts {
		state.Hosts[i] = domain.NormalizeHost(state.Hosts[i])
	}
	state.Settings = domain.NormalizeSettings(state.Settings)
	for id, layout := range state.Layouts {
		normalized := domain.NormalizePane(layout)
		if normalized == nil || normalized.Leaf() {
			delete(state.Layouts, id)
		} else {
			state.Layouts[id] = normalized
		}
	}
	if state.Version < 4 {
		if removeLegacyDemo(&state) {
			if err := s.backupBeforeDemoCleanup(data); err != nil {
				return State{}, false, fmt.Errorf("back up vault before demo cleanup: %w", err)
			}
		}
		state.Version = currentVersion
		migrated = true
	}
	if migrated {
		if err := s.Save(state); err != nil {
			return State{}, false, fmt.Errorf("rewrite migrated native state: %w", err)
		}
	}
	return state, true, nil
}

// Save atomically replaces the state file.
func (s *Store) Save(state State) error {
	state.Version = currentVersion
	state.Hosts = append([]domain.Host(nil), state.Hosts...)
	state.Keys = append([]domain.SSHKey(nil), state.Keys...)
	if err := s.encryptState(&state); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode native state: %w", err)
	}
	return replacePrivateFile(s.path, data)
}

func (s *Store) encryptState(state *State) error {
	var err error
	if state.Settings.SyncToken, err = s.encryptSecret(state.Settings.SyncToken); err != nil {
		return err
	}
	for i := range state.Hosts {
		host := &state.Hosts[i]
		if host.Password, err = s.encryptSecret(host.Password); err != nil {
			return err
		}
		if host.PrivateKey, err = s.encryptSecret(host.PrivateKey); err != nil {
			return err
		}
		if host.Passphrase, err = s.encryptSecret(host.Passphrase); err != nil {
			return err
		}
	}
	for i := range state.Keys {
		key := &state.Keys[i]
		var err error
		if key.PrivateKey, err = s.encryptSecret(key.PrivateKey); err != nil {
			return err
		}
		if key.Passphrase, err = s.encryptSecret(key.Passphrase); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) decryptState(state *State, sealedSSH bool) (bool, error) {
	migrated := false
	if changed, err := s.decryptField(&state.Settings.SyncToken); err != nil {
		return false, err
	} else {
		migrated = migrated || changed
	}
	for i := range state.Hosts {
		host := &state.Hosts[i]
		changed, err := s.decryptField(&host.Password)
		if err != nil {
			return false, err
		}
		migrated = migrated || changed
		changed, err = s.loadSSHFields(&host.PrivateKey, &host.Passphrase, &host.KeyEncryption, nil, sealedSSH)
		if err != nil {
			return false, err
		}
		migrated = migrated || changed
	}
	for i := range state.Keys {
		key := &state.Keys[i]
		changed, err := s.loadSSHFields(&key.PrivateKey, &key.Passphrase, &key.Encryption, &key.PublicKey, sealedSSH)
		if err != nil {
			return false, err
		}
		migrated = migrated || changed
	}
	return migrated, nil
}

func (s *Store) decryptField(field *string) (bool, error) {
	decrypted, err := s.decryptSecret(*field)
	if err != nil {
		return false, err
	}
	if decrypted != *field {
		*field = decrypted
	}
	if legacy, ok := decryptLegacySecret(decrypted); ok {
		*field = legacy
		return true, nil
	}
	return false, nil
}

// ImportVault replaces the host list from a NetDog or Netcatty vault export.
// Unknown fields are retained by the model where it knows them and ignored
// otherwise; encrypted credential placeholders stay untouched.
func (s *Store) ImportVault(source string) (int, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return 0, fmt.Errorf("read vault export: %w", err)
	}
	var payload struct {
		Hosts []domain.Host `json:"hosts"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return 0, fmt.Errorf("decode vault export: %w", err)
	}
	if len(payload.Hosts) == 0 {
		return 0, errors.New("vault export contains no hosts")
	}
	state, _, err := s.LoadForApp()
	if err != nil {
		return 0, err
	}
	for i := range payload.Hosts {
		payload.Hosts[i] = domain.NormalizeHost(payload.Hosts[i])
	}
	state.Section = "hosts"
	state.Selected = ""
	state.Hosts = payload.Hosts
	if err := s.Save(state); err != nil {
		return 0, err
	}
	return len(payload.Hosts), nil
}
