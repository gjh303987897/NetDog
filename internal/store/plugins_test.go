package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginStateAndIsolatedData(t *testing.T) {
	root := t.TempDir()
	state, err := LoadPluginState(root)
	if err != nil || len(state.Plugins) != 0 {
		t.Fatalf("initial state: %v %v", state, err)
	}
	state.Plugins["counter"] = PluginPreferences{Enabled: true, Grants: []string{"ui"}}
	state.Plugins["netcatty.markdown-preview"] = PluginPreferences{Removed: true}
	if err := SavePluginState(root, state); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPluginState(root)
	if err != nil || !got.Plugins["counter"].Enabled || len(got.Plugins["counter"].Grants) != 1 {
		t.Fatalf("restored: %v %v", got, err)
	}
	if !got.Plugins["netcatty.markdown-preview"].Removed {
		t.Fatal("removed default marker was lost")
	}
	data := map[string]json.RawMessage{"count": json.RawMessage(`42`)}
	if err := SavePluginData(root, "counter", data); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPluginData(root, "counter")
	if err != nil || string(loaded["count"]) != "42" {
		t.Fatalf("storage: %v %v", loaded, err)
	}
	other, err := LoadPluginData(root, "other")
	if err != nil || len(other) != 0 {
		t.Fatal("plugin data leaked across identities")
	}
	if err := SavePluginData(root, "plugins", map[string]json.RawMessage{"test": json.RawMessage(`true`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPluginState(root); err != nil {
		t.Fatal("plugin data overwrote host preferences")
	}
	if err := SavePluginData(root, "../escape", data); err == nil {
		t.Fatal("storage accepted traversal")
	}
	data["large"] = json.RawMessage(`"` + strings.Repeat("x", 1<<20) + `"`)
	if err := SavePluginData(root, "counter", data); err == nil {
		t.Fatal("unbounded storage accepted")
	}
	loaded, _ = LoadPluginData(root, "counter")
	if string(loaded["count"]) != "42" || len(loaded) != 1 {
		t.Fatal("failed write changed stored data")
	}
	if err := os.WriteFile(filepath.Join(root, ".state", "plugins.json"), []byte(`{"version":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPluginState(root); err == nil {
		t.Fatal("future schema accepted")
	}
}
