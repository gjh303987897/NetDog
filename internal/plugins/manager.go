package plugins

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"netcatty/internal/domain"
)

const manifestName = "plugin.json"

// Manager loads and runs process plugins from one directory.
type Manager struct {
	root string

	mu      sync.Mutex
	loaded  map[string]domain.Plugin
	paths   map[string]string
	running map[string]*runtime
	states  map[string]string
	logs    map[string][]string
}

type runtime struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	nextID  int64
	pending map[int64]chan response
	mu      sync.Mutex
}

type request struct {
	Type   string         `json:"type"`
	ID     int64          `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

type response struct {
	Type   string          `json:"type"`
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Open creates a plugin manager.
func Open(root string) (*Manager, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	m := &Manager{
		root:    root,
		loaded:  map[string]domain.Plugin{},
		paths:   map[string]string{},
		running: map[string]*runtime{},
		states:  map[string]string{},
		logs:    map[string][]string{},
	}
	if err := m.Reload(); err != nil {
		return nil, err
	}
	return m, nil
}

// Reload reads manifests from disk.
func (m *Manager) Reload() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return err
	}
	loaded := map[string]domain.Plugin{}
	paths := map[string]string{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(m.root, entry.Name(), manifestName)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var plugin domain.Plugin
		if err := json.Unmarshal(data, &plugin); err != nil || plugin.ID == "" || plugin.Command == "" {
			continue
		}
		loaded[plugin.ID] = plugin
		paths[plugin.ID] = filepath.Dir(path)
	}
	m.loaded = loaded
	m.paths = paths
	return nil
}

// List returns plugins sorted by name.
func (m *Manager) List() []domain.Plugin {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Plugin, 0, len(m.loaded))
	for _, plugin := range m.loaded {
		out = append(out, plugin)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DisplayName() < out[j].DisplayName() })
	return out
}

// State returns a plugin's runtime state.
func (m *Manager) State(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state := m.states[id]; state != "" {
		return state
	}
	return "stopped"
}

// Logs returns recent plugin stderr lines.
func (m *Manager) Logs(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.logs[id]...)
}

// SetEnabled persists the enabled flag.
func (m *Manager) SetEnabled(id string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	plugin, ok := m.loaded[id]
	if !ok {
		return fmt.Errorf("plugin %q is not installed", id)
	}
	plugin.Enabled = enabled
	data, err := json.MarshalIndent(plugin, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(m.paths[id], manifestName), data, 0o644); err != nil {
		return err
	}
	m.loaded[id] = plugin
	return nil
}

// Start launches a plugin.
func (m *Manager) Start(id string) error {
	m.mu.Lock()
	plugin, ok := m.loaded[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q is not installed", id)
	}
	if m.running[id] != nil {
		m.mu.Unlock()
		return nil
	}
	dir := m.paths[id]
	command := plugin.Command
	if !filepath.IsAbs(command) && !strings.ContainsRune(command, filepath.Separator) {
		command = filepath.Join(dir, command)
	}
	cmd := exec.Command(command, plugin.Args...)
	cmd.Dir = dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return err
	}
	run := &runtime{cmd: cmd, stdin: stdin, pending: map[int64]chan response{}}
	m.running[id] = run
	m.states[id] = "running"
	m.logs[id] = nil
	m.mu.Unlock()

	go m.readStdout(id, run, stdout)
	go m.readStderr(id, stderr)
	go func() {
		_ = cmd.Wait()
		m.mu.Lock()
		if m.running[id] == run {
			delete(m.running, id)
			m.states[id] = "stopped"
		}
		m.mu.Unlock()
		run.failPending("plugin exited")
	}()
	return nil
}

// Stop terminates a plugin.
func (m *Manager) Stop(id string) {
	m.mu.Lock()
	run := m.running[id]
	delete(m.running, id)
	m.states[id] = "stopped"
	m.mu.Unlock()
	if run != nil {
		_ = run.cmd.Process.Kill()
		run.failPending("plugin stopped")
	}
}

// StopAll terminates every running plugin.
func (m *Manager) StopAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.running))
	for id := range m.running {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Stop(id)
	}
}

// Call sends a JSON-RPC request and waits for its response.
func (m *Manager) Call(id, method string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
	m.mu.Lock()
	run := m.running[id]
	m.mu.Unlock()
	if run == nil {
		return nil, fmt.Errorf("plugin %q is not running", id)
	}
	return run.call(method, params, timeout)
}

func (r *runtime) call(method string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
	r.mu.Lock()
	r.nextID++
	id := r.nextID
	ch := make(chan response, 1)
	r.pending[id] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pending, id)
		r.mu.Unlock()
	}()
	data, err := json.Marshal(request{Type: "request", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	if _, err := r.stdin.Write(append(data, '\n')); err != nil {
		return nil, err
	}
	select {
	case reply := <-ch:
		if reply.Error != "" {
			return nil, errors.New(reply.Error)
		}
		return reply.Result, nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("plugin call %q timed out", method)
	}
}

func (r *runtime) failPending(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, ch := range r.pending {
		ch <- response{ID: id, Error: reason}
		delete(r.pending, id)
	}
}

func (m *Manager) readStdout(id string, run *runtime, reader io.Reader) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	for scanner.Scan() {
		var reply response
		if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
			m.appendLog(id, "invalid response: "+scanner.Text())
			continue
		}
		run.mu.Lock()
		ch := run.pending[reply.ID]
		run.mu.Unlock()
		if ch != nil {
			ch <- reply
		}
	}
}

func (m *Manager) readStderr(id string, reader io.Reader) {
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		m.appendLog(id, scanner.Text())
	}
}

func (m *Manager) appendLog(id, line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs[id] = append(m.logs[id], line)
	if len(m.logs[id]) > 100 {
		m.logs[id] = m.logs[id][len(m.logs[id])-100:]
	}
}
