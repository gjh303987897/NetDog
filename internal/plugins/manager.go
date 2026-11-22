package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"netdog/internal/domain"
	"netdog/internal/plugins/builtin"
	"netdog/internal/store"
)

const (
	manifestName    = "plugin.json"
	maxMessageBytes = 1 << 20
	maxCallDuration = 5 * time.Second
)

type instance struct {
	ctx    context.Context
	cancel context.CancelFunc
	engine *wasmRuntime
	ready  chan struct{}
	epoch  uint64
}

// Manager owns the WASM-only plugin lifetimes, grants and installation.
type Manager struct {
	root string
	// Mutations are serialized independently of calls and UI reads.
	ops       sync.Mutex
	mu        sync.Mutex
	cleanups  sync.WaitGroup
	loaded    map[string]domain.Plugin
	paths     map[string]string
	running   map[string]*instance
	states    map[string]string
	logs      map[string][]string
	prefs     store.PluginState
	defaults  bool
	nextEpoch uint64
}

func Open(root string) (*Manager, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	prefs, err := store.LoadPluginState(root)
	if err != nil {
		return nil, err
	}
	for id, preference := range prefs.Plugins {
		if renamed := builtin.RenamedID(id); renamed != "" {
			if _, exists := prefs.Plugins[renamed]; !exists {
				prefs.Plugins[renamed] = preference
			}
			delete(prefs.Plugins, id)
		}
	}
	m := &Manager{root: root, loaded: map[string]domain.Plugin{}, paths: map[string]string{},
		running: map[string]*instance{}, states: map[string]string{}, logs: map[string][]string{}, prefs: prefs}
	if err := m.Reload(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) Reload() error {
	m.ops.Lock()
	defer m.ops.Unlock()
	return m.reload()
}

func (m *Manager) reload() error {
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return err
	}
	loaded, paths := map[string]domain.Plugin{}, map[string]string{}
	if err := m.addDefaults(loaded); err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name()[0] == '.' {
			continue
		}
		data, err := readPrivateFile(filepath.Join(m.root, entry.Name()), manifestName, 64<<10)
		if err != nil {
			continue
		}
		var plugin domain.Plugin
		if err := json.Unmarshal(data, &plugin); err != nil || plugin.Validate() != nil {
			continue
		}
		if builtin.Reserved(plugin.ID) {
			continue
		}
		if _, duplicate := loaded[plugin.ID]; duplicate {
			return fmt.Errorf("duplicate installed plugin ID %q", plugin.ID)
		}
		if prefs, ok := m.prefs.Plugins[plugin.ID]; ok {
			plugin.Enabled = prefs.Enabled
		} else if plugin.RuntimeKind() == domain.PluginRuntimeWASM {
			plugin.Enabled = false
		}
		loaded[plugin.ID], paths[plugin.ID] = plugin, filepath.Join(m.root, entry.Name())
	}
	// Reload stops old instances so changed manifests cannot bypass new grants
	// or keep running after the corresponding installation disappeared.
	m.stopAll()
	m.mu.Lock()
	m.loaded, m.paths = loaded, paths
	m.mu.Unlock()
	for id, p := range loaded {
		if p.Bundled && p.Enabled {
			if err := m.start(id); err != nil {
				m.stopAll()
				return err
			}
		}
	}
	return nil
}

func (m *Manager) List() []domain.Plugin {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Plugin, 0, len(m.loaded))
	for _, p := range m.loaded {
		p.Permissions, p.Args = slices.Clone(p.Permissions), slices.Clone(p.Args)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DisplayName() < out[j].DisplayName() })
	return out
}

func (m *Manager) State(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state := m.states[id]; state != "" {
		return state
	}
	return "stopped"
}

func (m *Manager) Logs(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.logs[id])
}

func (m *Manager) Grants(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.grantsLocked(id)
}

// Caller holds m.mu. Bundled defaults have a fixed UI-only host policy.
func (m *Manager) grantsLocked(id string) []string {
	if m.loaded[id].Bundled {
		return []string{domain.PluginPermissionUI}
	}
	return slices.Clone(m.prefs.Plugins[id].Grants)
}

func (m *Manager) SetEnabled(id string, enabled bool) error {
	m.ops.Lock()
	defer m.ops.Unlock()
	m.mu.Lock()
	p, ok := m.loaded[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q is not installed", id)
	}
	prefs := m.prefs.Plugins[id]
	prefs.Enabled = enabled
	if err := m.savePreferences(id, prefs); err != nil {
		m.mu.Unlock()
		return err
	}
	p.Enabled = enabled
	m.loaded[id] = p
	if !enabled {
		m.stopLocked(id)
	}
	m.mu.Unlock()
	if enabled && p.Bundled {
		return m.start(id)
	}
	return nil
}

// SetGrants records explicit user approval. A permission change stops the old
// instance immediately; a new instance receives only the new grant snapshot.
func (m *Manager) SetGrants(id string, grants []string) error {
	m.ops.Lock()
	defer m.ops.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.loaded[id]
	if !ok || p.RuntimeKind() != domain.PluginRuntimeWASM {
		return fmt.Errorf("WASM plugin %q is not installed", id)
	}
	if p.Bundled {
		return fmt.Errorf("default plugin grants are managed by the application")
	}
	for _, grant := range grants {
		if !slices.Contains(p.Permissions, grant) {
			return fmt.Errorf("permission %q was not requested by this plugin", grant)
		}
	}
	prefs := m.prefs.Plugins[id]
	prefs.Grants = slices.Clone(grants)
	if err := m.savePreferences(id, prefs); err != nil {
		return err
	}
	m.stopLocked(id)
	return nil
}

// Caller holds m.mu and m.ops.
func (m *Manager) savePreferences(id string, prefs store.PluginPreferences) error {
	next := store.PluginState{Version: 1, Plugins: make(map[string]store.PluginPreferences)}
	for key, value := range m.prefs.Plugins {
		next.Plugins[key] = value
	}
	next.Plugins[id] = prefs
	if err := store.SavePluginState(m.root, next); err != nil {
		return err
	}
	m.prefs = next
	return nil
}

func (m *Manager) Start(id string) error {
	m.ops.Lock()
	defer m.ops.Unlock()
	return m.start(id)
}

// Caller holds m.ops. Compilation happens outside m.mu so UI reads remain live.
func (m *Manager) start(id string) error {
	m.mu.Lock()
	p, ok := m.loaded[id]
	if !ok || !p.Enabled {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q is not installed or is disabled", id)
	}
	if m.running[id] != nil {
		m.mu.Unlock()
		return nil
	}
	if err := p.Validate(); err != nil {
		m.mu.Unlock()
		return err
	}
	grants := m.grantsLocked(id)
	for _, permission := range p.Permissions {
		if !slices.Contains(grants, permission) {
			m.mu.Unlock()
			return fmt.Errorf("permission %q needs approval", permission)
		}
	}
	dir := m.paths[id]
	ctx, cancel := context.WithCancel(context.Background())
	m.nextEpoch++
	run := &instance{ctx: ctx, cancel: cancel, ready: make(chan struct{}), epoch: m.nextEpoch}
	m.running[id], m.states[id], m.logs[id] = run, "starting", nil
	m.mu.Unlock()

	var engine *wasmRuntime
	var err error
	startCtx, startCancel := context.WithTimeout(ctx, 10*time.Second)
	defer startCancel()
	if p.Bundled {
		var code []byte
		_, code, err = builtin.Module(id)
		if err == nil {
			engine, err = newWASMBytes(startCtx, p, code, m.root, grants, func(line string) { m.appendLog(id, line) })
		}
	} else {
		engine, err = newWASM(startCtx, p, dir, m.root, grants, func(line string) { m.appendLog(id, line) })
	}
	m.mu.Lock()
	run.engine = engine
	close(run.ready)
	if err != nil || ctx.Err() != nil || m.running[id] != run {
		if m.running[id] == run {
			delete(m.running, id)
			m.states[id] = "error"
		}
		m.mu.Unlock()
		cancel()
		if engine != nil {
			engine.close()
		}
		if err == nil {
			err = fmt.Errorf("plugin stopped during startup")
		}
		m.appendLog(id, err.Error())
		return err
	}
	m.states[id] = "running"
	m.mu.Unlock()
	return nil
}

// Caller holds m.mu. Cleanup waits for startup/calls outside that lock.
func (m *Manager) stopLocked(id string) {
	run := m.running[id]
	delete(m.running, id)
	m.states[id] = "stopped"
	if run != nil {
		run.cancel()
		m.cleanups.Add(1)
		go func() {
			defer m.cleanups.Done()
			<-run.ready
			if run.engine != nil {
				run.engine.close()
			}
		}()
	}
}

func (m *Manager) Stop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked(id)
}

func (m *Manager) stopAll() {
	m.mu.Lock()
	for id := range m.running {
		m.stopLocked(id)
	}
	m.mu.Unlock()
	m.cleanups.Wait()
}

func (m *Manager) StopAll() {
	// Cancel startup before waiting for the mutation lock it currently owns.
	m.mu.Lock()
	for id := range m.running {
		m.stopLocked(id)
	}
	m.mu.Unlock()
	m.ops.Lock()
	defer m.ops.Unlock()
	m.stopAll()
}

func (m *Manager) Call(id, method string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
	m.mu.Lock()
	run, p := m.running[id], m.loaded[id]
	m.mu.Unlock()
	if run == nil {
		return nil, fmt.Errorf("plugin %q is not running", id)
	}
	if p.RuntimeKind() == domain.PluginRuntimeWASM && (method == "view.get" || method == "view.event") &&
		!slices.Contains(p.Permissions, domain.PluginPermissionUI) {
		return nil, fmt.Errorf("plugin did not request the ui permission")
	}
	if timeout <= 0 || timeout > maxCallDuration {
		timeout = maxCallDuration
	}
	ctx, cancel := context.WithTimeout(run.ctx, timeout)
	defer cancel()
	select {
	case <-run.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if run.engine == nil || ctx.Err() != nil {
		return nil, fmt.Errorf("plugin is stopped")
	}
	out, err := run.engine.call(ctx, method, params)
	var fatal *runtimeError
	if errors.As(err, &fatal) {
		m.mu.Lock()
		if m.running[id] == run {
			m.stopLocked(id)
			m.states[id] = "error"
		}
		m.mu.Unlock()
		m.appendLog(id, err.Error())
	}
	return out, err
}

type runtimeError struct{ error }

func (e *runtimeError) Unwrap() error { return e.error }

func (m *Manager) appendLog(id, line string) {
	if len(line) > 4096 {
		line = line[:4096]
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs[id] = append(m.logs[id], line)
	if len(m.logs[id]) > 100 {
		m.logs[id] = m.logs[id][len(m.logs[id])-100:]
	}
}
