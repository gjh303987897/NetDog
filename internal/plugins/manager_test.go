//go:build !windows

package plugins

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPluginLifecycle(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "echo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
while IFS= read -r line; do
  echo '{"type":"response","id":1,"result":{"ok":true}}'
done
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"echo","name":"Echo","command":"plugin.sh","enabled":true}`
	if err := os.WriteFile(filepath.Join(dir, manifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	manager, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	if list := manager.List(); len(list) != 1 || list[0].ID != "echo" {
		t.Fatalf("list = %+v", list)
	}
	if err := manager.Start("echo"); err != nil {
		t.Fatal(err)
	}
	result, err := manager.Call("echo", "ping", nil, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != `{"ok":true}` {
		t.Fatalf("result = %s", result)
	}
	manager.Stop("echo")
	if manager.State("echo") != "stopped" {
		t.Fatalf("state = %q", manager.State("echo"))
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
