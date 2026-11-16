package plugins

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetratelabs/wabin/binary"

	"netcatty/internal/domain"
	"netcatty/internal/plugins/builtin"
)

func TestDefaultPluginLifecycleAndPersistentChoices(t *testing.T) {
	root := t.TempDir()
	m, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	if len(m.List()) != 2 || !m.BuiltinActive(builtin.FFmpegID) || !m.BuiltinActive(builtin.MarkdownID) {
		t.Fatal("application defaults were not registered and started")
	}
	if err := m.SetEnabled(builtin.FFmpegID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Call(builtin.FFmpegID, "view.get", nil, time.Second); err == nil {
		t.Fatal("disabled default executed")
	}
	if err := m.Uninstall(builtin.MarkdownID); err != nil {
		t.Fatal(err)
	}
	if err := m.Reload(); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 1 || m.BuiltinActive(builtin.FFmpegID) || m.BuiltinActive(builtin.MarkdownID) {
		t.Fatal("reload reset user choices")
	}
	reopened, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.StopAll()
	if len(reopened.List()) != 1 || reopened.List()[0].Enabled {
		t.Fatal("restart reset disabled/removed defaults")
	}
	if err := reopened.RestoreDefaults(); err != nil {
		t.Fatal(err)
	}
	if !reopened.BuiltinActive(builtin.MarkdownID) || reopened.BuiltinActive(builtin.FFmpegID) {
		t.Fatal("restore failed or reset a disabled existing default")
	}
	if err := reopened.SetEnabled(builtin.FFmpegID, true); err != nil {
		t.Fatal(err)
	}
	if !reopened.BuiltinActive(builtin.FFmpegID) {
		t.Fatal("enabled default did not start")
	}
	if _, err := reopened.Call(builtin.MarkdownID, "document.preview", map[string]any{"text": "# Heading"}, time.Second); err != nil {
		t.Fatal(err)
	}
	epoch := reopened.BuiltinEpoch(builtin.FFmpegID)
	if err := reopened.RestoreDefaults(); err != nil || reopened.BuiltinEpoch(builtin.FFmpegID) != epoch {
		t.Fatal("restoring defaults restarted an existing plugin")
	}
}

func TestDefaultPluginsCannotBeReplacedByPackagesOrManifests(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "fake")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"),
		[]byte(`{"id":"netcatty.markdown-preview","runtime":"process","command":"must-not-execute","enabled":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	for _, p := range m.List() {
		if p.RuntimeKind() != domain.PluginRuntimeBuiltin {
			t.Fatal("disk manifest replaced compiled default")
		}
	}
	code := binary.EncodeModule(fixtureModule(`{"result":true}`, false, false))
	p := manifestFor(code)
	p.ID = builtin.FFmpegID
	if err := m.Uninstall(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Install(writePackage(t, p, code, nil)); err == nil {
		t.Fatal("removed default ID was hijacked by a package")
	}
	fake := domain.Plugin{ID: "fake", Runtime: domain.PluginRuntimeBuiltin, Enabled: true}
	if err := fake.Validate(); err == nil {
		t.Fatal("manifest was allowed to register native code")
	}
}
