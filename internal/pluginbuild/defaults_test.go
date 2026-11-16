package pluginbuild

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"netcatty/internal/domain"
)

func TestCheckRejectsStaleSourcesAndDamagedModules(t *testing.T) {
	root := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte("module fixture"))
	write("go.sum", nil)
	write("sdk/plugin/view.go", []byte("package plugin"))
	write("internal/pluginbuild/build.go", []byte("package pluginbuild"))
	code := []byte{0, 'a', 's', 'm', 1, 0, 0, 0}
	sum := sha256.Sum256(code)
	for _, name := range names {
		p := domain.Plugin{ID: "netcatty." + name, Runtime: "wasm", APIVersion: 1,
			Entrypoint: "plugin.wasm", SHA256: hex.EncodeToString(sum[:])}
		raw, _ := json.Marshal(p)
		write("plugins/"+name+"/plugin.json", raw)
		write(outputDir+"/"+name+"/plugin.json", raw)
		write(outputDir+"/"+name+"/plugin.wasm", code)
	}
	digest, err := sourceDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	write(outputDir+"/sources.sha256", []byte(digest+"\n"))
	if err := Check(root); err != nil {
		t.Fatal(err)
	}
	write("sdk/plugin/view.go", []byte("package plugin\n// changed API"))
	if err := Check(root); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatal("SDK change did not require regenerating the WASM modules")
	}
	write("sdk/plugin/view.go", []byte("package plugin"))
	write(outputDir+"/ffmpeg-log/plugin.wasm", []byte("damaged"))
	if err := Check(root); err == nil {
		t.Fatal("damaged WASM accepted")
	}
}
