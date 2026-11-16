package plugins

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"netcatty/internal/domain"
	"netcatty/internal/plugins/builtin"
	"netcatty/internal/store"
)

const (
	maxWASMBytes    = 16 << 20
	maxPackageBytes = 32 << 20
)

type pluginPackage struct {
	manifest domain.Plugin
	files    map[string][]byte
}

// InspectPackage validates without installing or executing any plugin code.
func InspectPackage(filename string) (domain.Plugin, error) {
	p, err := readPackage(filename)
	if err != nil {
		return domain.Plugin{}, err
	}
	return p.manifest, nil
}

func readPackage(filename string) (*pluginPackage, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxPackageBytes {
		return nil, fmt.Errorf("plugin package must be a regular file of at most 32 MiB")
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, fmt.Errorf("open plugin ZIP: %w", err)
	}
	if len(z.File) > 128 {
		return nil, fmt.Errorf("plugin package has more than 128 entries")
	}
	p := &pluginPackage{files: map[string][]byte{}}
	seen, total := map[string]bool{}, 0
	for _, file := range z.File {
		name := strings.TrimSuffix(file.Name, "/")
		if !safeArchivePath(name) || seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("invalid or duplicate package path %q", file.Name)
		}
		seen[strings.ToLower(name)] = true
		if file.Mode().IsDir() {
			continue
		}
		if !file.Mode().IsRegular() || file.UncompressedSize64 > maxWASMBytes {
			return nil, fmt.Errorf("invalid package entry %q", file.Name)
		}
		r, err := file.Open()
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(r, maxWASMBytes+1))
		_ = r.Close()
		if readErr != nil {
			return nil, readErr
		}
		total += len(data)
		if len(data) > maxWASMBytes || total > maxPackageBytes {
			return nil, fmt.Errorf("expanded plugin package exceeds size limits")
		}
		p.files[name] = data
	}
	raw := p.files[manifestName]
	if len(raw) == 0 || len(raw) > 64<<10 {
		return nil, fmt.Errorf("package needs a root plugin.json of at most 64 KiB")
	}
	if err := json.Unmarshal(raw, &p.manifest); err != nil {
		return nil, fmt.Errorf("invalid plugin manifest: %w", err)
	}
	if p.manifest.Runtime != domain.PluginRuntimeWASM {
		return nil, fmt.Errorf("installable community packages must use the wasm runtime")
	}
	if err := p.manifest.Validate(); err != nil {
		return nil, err
	}
	if err := verifyWASM(p.manifest, p.files[p.manifest.Entrypoint]); err != nil {
		return nil, err
	}
	p.manifest.Enabled = false
	return p, nil
}

func safeArchivePath(name string) bool {
	if name == "" || path.Clean(name) != name || strings.HasPrefix(name, "/") ||
		strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "." || part == ".." || strings.HasPrefix(part, ".") || strings.TrimRight(part, ". ") != part {
			return false
		}
		base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" ||
			(len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9') {
			return false
		}
	}
	return true
}

func verifyWASM(p domain.Plugin, code []byte) error {
	if len(code) < 8 || !bytes.Equal(code[:8], []byte{0, 'a', 's', 'm', 1, 0, 0, 0}) {
		return fmt.Errorf("entrypoint is not a WebAssembly core module")
	}
	digest := sha256.Sum256(code)
	if !strings.EqualFold(p.SHA256, hex.EncodeToString(digest[:])) {
		return fmt.Errorf("WASM checksum mismatch")
	}
	return nil
}

// readPrivateFile refuses symlinks anywhere beneath an installed plugin root.
func readPrivateFile(dir, relative string, limit int64) ([]byte, error) {
	if !safeArchivePath(relative) {
		return nil, fmt.Errorf("invalid plugin file path")
	}
	current := dir
	for _, part := range append([]string{""}, strings.Split(relative, "/")...) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("plugin files cannot be symlinks")
		}
	}
	f, err := os.Open(current)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("plugin file exceeds size limit or is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = fmt.Errorf("plugin file exceeds size limit")
	}
	return data, err
}

// Install validates and atomically publishes a new, disabled WASM installation.
// Existing IDs are never overwritten; uninstall first to replace a package.
func (m *Manager) Install(filename string) (domain.Plugin, error) {
	return m.install(filename, nil)
}

// InstallReviewed rejects a package whose manifest or WASM checksum changed
// after the user inspected it in the installation preview.
func (m *Manager) InstallReviewed(filename string, reviewed domain.Plugin) (domain.Plugin, error) {
	return m.install(filename, &reviewed)
}

func (m *Manager) install(filename string, reviewed *domain.Plugin) (domain.Plugin, error) {
	m.ops.Lock()
	defer m.ops.Unlock()
	p, err := readPackage(filename)
	if err != nil {
		return domain.Plugin{}, err
	}
	if reviewed != nil {
		want, _ := json.Marshal(reviewed)
		got, _ := json.Marshal(p.manifest)
		if !bytes.Equal(want, got) {
			return domain.Plugin{}, fmt.Errorf("plugin package changed since preview; select it again")
		}
	}
	m.mu.Lock()
	_, exists := m.loaded[p.manifest.ID]
	m.mu.Unlock()
	if exists {
		return domain.Plugin{}, fmt.Errorf("plugin %q is already installed; uninstall it before replacing it", p.manifest.ID)
	}
	if builtin.Reserved(p.manifest.ID) {
		return domain.Plugin{}, fmt.Errorf("plugin ID is reserved for an application default")
	}
	target := filepath.Join(m.root, p.manifest.ID)
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		return domain.Plugin{}, fmt.Errorf("plugin destination already exists or is inaccessible")
	}
	stage, err := os.MkdirTemp(m.root, ".install-*")
	if err != nil {
		return domain.Plugin{}, err
	}
	defer os.RemoveAll(stage)
	p.files[manifestName], err = json.MarshalIndent(p.manifest, "", "  ")
	if err != nil {
		return domain.Plugin{}, err
	}
	for name, data := range p.files {
		dest := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return domain.Plugin{}, err
		}
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			return domain.Plugin{}, err
		}
	}
	m.mu.Lock()
	err = m.savePreferences(p.manifest.ID, store.PluginPreferences{})
	m.mu.Unlock()
	if err != nil {
		return domain.Plugin{}, err
	}
	if err := os.Rename(stage, target); err != nil {
		return domain.Plugin{}, err
	}
	m.mu.Lock()
	m.loaded[p.manifest.ID], m.paths[p.manifest.ID] = p.manifest, target
	m.states[p.manifest.ID] = "stopped"
	m.mu.Unlock()
	return p.manifest, nil
}

// Uninstall removes executable files and grants. Plugin-owned data is retained
// so a deliberate reinstall can recover it after the user grants storage again.
func (m *Manager) Uninstall(id string) error {
	m.ops.Lock()
	defer m.ops.Unlock()
	m.mu.Lock()
	p, ok := m.loaded[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q is not installed", id)
	}
	run := m.running[id]
	m.stopLocked(id)
	if p.RuntimeKind() == domain.PluginRuntimeBuiltin {
		err := m.savePreferences(id, store.PluginPreferences{Removed: true})
		if err == nil {
			delete(m.loaded, id)
			delete(m.logs, id)
		}
		m.mu.Unlock()
		return err
	}
	dir := m.paths[id]
	if err := m.savePreferences(id, store.PluginPreferences{}); err != nil {
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()
	// Release the runtime before moving its executable directory. In particular,
	// Windows keeps a running process's executable open until the process exits.
	if run != nil {
		<-run.ready
		if run.engine != nil {
			run.engine.close()
		}
		if process, ok := run.engine.(*processRuntime); ok {
			<-process.done
		}
	}
	// Rename before deleting so a failed removal never leaves a half-installation
	// discoverable on restart.
	trash, err := os.MkdirTemp(m.root, ".remove-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(trash)
	if err := os.Rename(dir, filepath.Join(trash, "plugin")); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.loaded, id)
	delete(m.paths, id)
	delete(m.logs, id)
	m.mu.Unlock()
	return nil
}
