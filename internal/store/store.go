package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"netcatty/internal/domain"
)

const (
	currentVersion = 2
	fileName       = "vault.json"
)

// State is the native shell data persisted between launches.
type State struct {
	Version  int                  `json:"version"`
	Section  string               `json:"section"`
	Selected string               `json:"selected,omitempty"`
	Hosts    []domain.Host        `json:"hosts"`
	Settings domain.Settings      `json:"settings"`
	Keys     []domain.SSHKey      `json:"keys,omitempty"`
	Snippets []domain.Snippet     `json:"snippets,omitempty"`
	Known    []domain.KnownHost   `json:"knownHosts,omitempty"`
	Ports    []domain.PortForward `json:"portForwards,omitempty"`
}

// Store writes one state snapshot to a private application directory.
type Store struct {
	path string
}

// Open creates the state directory and returns its store.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create native state directory: %w", err)
	}
	return &Store{path: filepath.Join(dir, fileName)}, nil
}

// Path returns the state file path.
func (s *Store) Path() string {
	return s.path
}

// Load reads the current state. A missing file is not an error.
func (s *Store) Load() (State, bool, error) {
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
	if err := decryptState(&state); err != nil {
		return State{}, false, err
	}
	for i := range state.Hosts {
		state.Hosts[i] = domain.NormalizeHost(state.Hosts[i])
	}
	state.Settings = domain.NormalizeSettings(state.Settings)
	return state, true, nil
}

// Save atomically replaces the state file.
func (s *Store) Save(state State) error {
	state.Version = currentVersion
	state.Hosts = append([]domain.Host(nil), state.Hosts...)
	state.Keys = append([]domain.SSHKey(nil), state.Keys...)
	if err := encryptState(&state); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode native state: %w", err)
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("write native state: %w", err)
	}
	if err := os.Rename(temp, s.path); err != nil {
		return fmt.Errorf("publish native state: %w", err)
	}
	return nil
}

func encryptState(state *State) error {
	for i := range state.Hosts {
		host := &state.Hosts[i]
		var err error
		if host.Password, err = encryptSecret(host.Password); err != nil {
			return err
		}
		if host.PrivateKey, err = encryptSecret(host.PrivateKey); err != nil {
			return err
		}
		if host.Passphrase, err = encryptSecret(host.Passphrase); err != nil {
			return err
		}
	}
	for i := range state.Keys {
		key := &state.Keys[i]
		var err error
		if key.PrivateKey, err = encryptSecret(key.PrivateKey); err != nil {
			return err
		}
		if key.Passphrase, err = encryptSecret(key.Passphrase); err != nil {
			return err
		}
	}
	return nil
}

func decryptState(state *State) error {
	for i := range state.Hosts {
		host := &state.Hosts[i]
		var err error
		if host.Password, err = decryptSecret(host.Password); err != nil {
			return err
		}
		if host.PrivateKey, err = decryptSecret(host.PrivateKey); err != nil {
			return err
		}
		if host.Passphrase, err = decryptSecret(host.Passphrase); err != nil {
			return err
		}
	}
	for i := range state.Keys {
		key := &state.Keys[i]
		var err error
		if key.PrivateKey, err = decryptSecret(key.PrivateKey); err != nil {
			return err
		}
		if key.Passphrase, err = decryptSecret(key.Passphrase); err != nil {
			return err
		}
	}
	return nil
}

// ImportNetcatty replaces the host list from a Netcatty vault export.
// Unknown fields are retained by the model where it knows them and ignored
// otherwise; encrypted credential placeholders stay untouched.
func (s *Store) ImportNetcatty(source string) (int, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return 0, fmt.Errorf("read Netcatty export: %w", err)
	}
	var payload struct {
		Hosts []domain.Host `json:"hosts"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return 0, fmt.Errorf("decode Netcatty export: %w", err)
	}
	if len(payload.Hosts) == 0 {
		return 0, errors.New("Netcatty export contains no hosts")
	}
	state, _, err := s.Load()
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
