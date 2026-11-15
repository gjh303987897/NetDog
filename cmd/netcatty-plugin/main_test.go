package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"netcatty/internal/domain"
	"netcatty/internal/plugins"
)

func TestPackProducesInstallableChecksummedPackage(t *testing.T) {
	root := t.TempDir()
	p := domain.Plugin{ID: "test", Runtime: "wasm", APIVersion: 1, Entrypoint: "lib/plugin.wasm", Enabled: true}
	raw, _ := json.Marshal(p)
	manifest, code, output := filepath.Join(root, "plugin.json"), filepath.Join(root, "plugin.wasm"), filepath.Join(root, "out", "test.netcatty-plugin")
	if err := os.WriteFile(manifest, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(code, []byte("\x00asm\x01\x00\x00\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pack(manifest, code, output); err != nil {
		t.Fatal(err)
	}
	got, err := plugins.InspectPackage(output)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || len(got.SHA256) != 64 || got.Entrypoint != p.Entrypoint {
		t.Fatalf("package manifest: %+v", got)
	}
	if err := os.WriteFile(code, []byte("not wasm"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pack(manifest, code, output); err == nil {
		t.Fatal("non-WASM package produced")
	}
	if _, err := plugins.InspectPackage(output); err != nil {
		t.Fatal("failed build damaged previous output")
	}
}
