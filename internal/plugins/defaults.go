package plugins

import (
	"fmt"

	"netcatty/internal/domain"
	"netcatty/internal/plugins/builtin"
	"netcatty/internal/store"
)

// OpenWithDefaults registers the embedded default WASM packages. Only their
// origin and initial UI-only startup policy differ from installed packages.
func OpenWithDefaults(root string) (*Manager, error) {
	m, err := Open(root)
	if err != nil {
		return nil, err
	}
	m.defaults = true
	if err := m.Reload(); err != nil {
		m.StopAll()
		return nil, err
	}
	return m, nil
}

func (m *Manager) HasDefaults() bool { return m.defaults }

func (m *Manager) DefaultActive(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded[id].Bundled && m.loaded[id].Enabled && m.states[id] == "running"
}

func (m *Manager) DefaultEpoch(id string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run := m.running[id]; run != nil && m.loaded[id].Bundled {
		return run.epoch
	}
	return 0
}

func (m *Manager) addDefaults(loaded map[string]domain.Plugin) error {
	if !m.defaults {
		return nil
	}
	catalog, err := builtin.Catalog()
	if err != nil {
		return err
	}
	for _, p := range catalog {
		if prefs, ok := m.prefs.Plugins[p.ID]; ok {
			if prefs.Removed {
				continue
			}
			p.Enabled = prefs.Enabled
		}
		loaded[p.ID] = p
	}
	return nil
}

// RestoreDefaults is an explicit user action. It preserves disabled choices for
// present modules; removed modules return enabled with fresh in-memory state.
func (m *Manager) RestoreDefaults() error {
	m.ops.Lock()
	defer m.ops.Unlock()
	if !m.defaults {
		return fmt.Errorf("default plugins are not registered")
	}
	catalog, err := builtin.Catalog()
	if err != nil {
		return err
	}
	for _, p := range catalog {
		m.mu.Lock()
		if _, exists := m.loaded[p.ID]; exists {
			m.mu.Unlock()
			continue
		}
		if err := m.savePreferences(p.ID, store.PluginPreferences{Enabled: true}); err != nil {
			m.mu.Unlock()
			return err
		}
		m.loaded[p.ID] = p
		m.mu.Unlock()
		if err := m.start(p.ID); err != nil {
			return err
		}
	}
	return nil
}
