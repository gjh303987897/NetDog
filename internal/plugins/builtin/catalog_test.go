package builtin

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"netcatty/internal/domain"
	"netcatty/internal/pluginbuild"
)

func TestEmbeddedWASMMatchesSources(t *testing.T) {
	if err := pluginbuild.Check("../../.."); err != nil {
		t.Fatal(err)
	}
	catalog, err := Catalog()
	if err != nil || len(catalog) != 4 {
		t.Fatalf("catalog=%v err=%v", catalog, err)
	}
	for _, manifest := range catalog {
		p, code, err := Module(manifest.ID)
		if err != nil || p.Validate() != nil || !p.Bundled || p.Runtime != domain.PluginRuntimeWASM {
			t.Fatalf("invalid default WASM: %+v %v", p, err)
		}
		sum := sha256.Sum256(code)
		if p.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatal("embedded module checksum mismatch")
		}
	}
}
