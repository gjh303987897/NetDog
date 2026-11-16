package plugins

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetratelabs/wabin/binary"
)

func TestPluginLifecycle(t *testing.T) {
	manager, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	code := binary.EncodeModule(fixtureModule(`{"result":{"ok":true}}`, false, false))
	p := installAndStart(t, manager, code, nil)
	result, err := manager.Call(p.ID, "ping", nil, time.Second)
	if err != nil || string(result) != `{"ok":true}` {
		t.Fatalf("result=%s err=%v", result, err)
	}
	manager.Stop(p.ID)
	if manager.State(p.ID) != "stopped" {
		t.Fatal("stop failed")
	}
	if err := manager.Start(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetEnabled(p.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Call(p.ID, "ping", nil, time.Second); err == nil {
		t.Fatal("disabled plugin executed")
	}
	if err := manager.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(p.ID); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	engine := manager.running[p.ID].engine
	manager.mu.Unlock()
	if err := manager.Uninstall(p.ID); err != nil {
		t.Fatal(err)
	}
	if len(manager.List()) != 0 || manager.State(p.ID) != "stopped" {
		t.Fatal("uninstall did not remove the plugin")
	}
	if _, err := engine.call(context.Background(), "ping", nil); err == nil {
		t.Fatal("uninstall returned before releasing WASM")
	}
}

func TestProcessAndNativeManifestsCannotExecute(t *testing.T) {
	root := t.TempDir()
	for _, kind := range []string{"", "process", "builtin"} {
		dir := filepath.Join(root, "legacy-"+kind)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		manifest := fmt.Sprintf(`{"id":"legacy%s","runtime":%q,"command":"must-not-execute","enabled":true}`, kind, kind)
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manager, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	if len(manager.List()) != 0 {
		t.Fatal("non-WASM manifest was registered")
	}
	if err := manager.Start("legacyprocess"); err == nil {
		t.Fatal("process plugin was executable")
	}
}

func TestReloadSkipsInvalidManifest(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "bad")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, manifestName), []byte(`{"id":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	manager, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(manager.List()) != 0 {
		t.Fatal("invalid manifest was loaded")
	}
}
