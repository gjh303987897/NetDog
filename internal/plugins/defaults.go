package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"netcatty/internal/domain"
	"netcatty/internal/plugins/builtin"
	"netcatty/internal/store"
)

// OpenWithDefaults registers application-owned modules. Files/manifests cannot
// register native code, obtain this trust or replace the reserved module IDs.
func OpenWithDefaults(root string) (*Manager, error) {
	m, err := Open(root)
	if err != nil {
		return nil, err
	}
	m.defaults = true
	if err := m.Reload(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) HasDefaults() bool { return m.defaults }

func (m *Manager) BuiltinActive(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded[id].RuntimeKind() == domain.PluginRuntimeBuiltin && m.loaded[id].Enabled && m.states[id] == "running"
}

func (m *Manager) BuiltinEpoch(id string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run := m.running[id]; run != nil && m.loaded[id].RuntimeKind() == domain.PluginRuntimeBuiltin {
		return run.epoch
	}
	return 0
}

func (m *Manager) addDefaults(loaded map[string]domain.Plugin) {
	if !m.defaults {
		return
	}
	for _, p := range builtin.Catalog() {
		if prefs, ok := m.prefs.Plugins[p.ID]; ok {
			if prefs.Removed {
				continue
			}
			p.Enabled = prefs.Enabled
		}
		loaded[p.ID] = p
	}
}

// Caller holds m.mu. Native modules initialize without I/O or external code.
func (m *Manager) startBuiltin(id string) error {
	if m.running[id] != nil {
		return nil
	}
	engine, err := builtin.New(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	close(ready)
	m.nextBuiltinEpoch++
	m.running[id] = &instance{ctx: ctx, cancel: cancel, ready: ready, engine: &builtinRuntime{engine: engine}, epoch: m.nextBuiltinEpoch}
	m.states[id] = "running"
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
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range builtin.Catalog() {
		if _, exists := m.loaded[p.ID]; exists {
			continue
		}
		if err := m.savePreferences(p.ID, store.PluginPreferences{Enabled: true}); err != nil {
			return err
		}
		m.loaded[p.ID] = p
		if err := m.startBuiltin(p.ID); err != nil {
			return err
		}
	}
	return nil
}

type builtinRuntime struct {
	mu     sync.Mutex
	engine builtin.Engine
	closed bool
}

func (r *builtinRuntime) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, fmt.Errorf("built-in plugin is stopped")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := r.engine.Call(ctx, method, params)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(result)
	if len(data) > maxMessageBytes {
		return nil, fmt.Errorf("plugin response exceeds 1 MiB")
	}
	return data, err
}

func (r *builtinRuntime) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	r.engine = nil
}
