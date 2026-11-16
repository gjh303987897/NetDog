package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"netcatty/internal/domain"
)

// PluginPreferences are host-owned. A downloaded manifest cannot enable itself
// or grant its own permissions.
type PluginPreferences struct {
	Enabled bool     `json:"enabled"`
	Grants  []string `json:"grants,omitempty"`
	Removed bool     `json:"removed,omitempty"`
}

// PluginState is separate from the vault and never contains vault credentials.
type PluginState struct {
	Version int                          `json:"version"`
	Plugins map[string]PluginPreferences `json:"plugins"`
}

func LoadPluginState(root string) (PluginState, error) {
	state := PluginState{Version: 1, Plugins: map[string]PluginPreferences{}}
	data, err := os.ReadFile(filepath.Join(root, ".state", "plugins.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("decode plugin preferences: %w", err)
	}
	if state.Version != 1 {
		return state, fmt.Errorf("unsupported plugin preferences version %d", state.Version)
	}
	if state.Plugins == nil {
		state.Plugins = map[string]PluginPreferences{}
	}
	return state, nil
}

func SavePluginState(root string, state PluginState) error {
	state.Version = 1
	return writePluginJSON(filepath.Join(root, ".state", "plugins.json"), state)
}

func LoadPluginData(root, id string) (map[string]json.RawMessage, error) {
	if !domain.ValidPluginID(id) {
		return nil, fmt.Errorf("invalid plugin ID")
	}
	var data map[string]json.RawMessage
	raw, err := os.ReadFile(filepath.Join(root, ".state", "data", id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 1<<20 {
		return nil, fmt.Errorf("plugin storage exceeds 1 MiB")
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	if data == nil {
		data = map[string]json.RawMessage{}
	}
	return data, nil
}

func SavePluginData(root, id string, data map[string]json.RawMessage) error {
	if !domain.ValidPluginID(id) {
		return fmt.Errorf("invalid plugin ID")
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return fmt.Errorf("plugin storage exceeds 1 MiB")
	}
	return writePluginJSON(filepath.Join(root, ".state", "data", id+".json"), data)
}

func writePluginJSON(target string, value any) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(target), ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), target)
}
