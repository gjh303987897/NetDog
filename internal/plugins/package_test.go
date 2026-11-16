package plugins

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tetratelabs/wabin/binary"
)

func TestPackageInstallationUninstallAndReinstall(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code := binary.EncodeModule(fixtureModule(`{"result":true}`, false, false))
	p := manifestFor(code)
	filename := writePackage(t, p, code, nil)
	preview, err := InspectPackage(filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.InstallReviewed(filename, preview); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Install(filename); err == nil {
		t.Fatal("installation overwrote an existing ID")
	}
	if err := m.SetGrants(p.ID, p.Permissions); err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := m.Uninstall(p.ID); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 0 || len(m.Grants(p.ID)) != 0 {
		t.Fatal("uninstall left executable or grants")
	}
	if _, err := os.Stat(filepath.Join(m.root, p.ID)); !os.IsNotExist(err) {
		t.Fatal("installation still exists")
	}
	if _, err := m.Install(filename); err != nil {
		t.Fatal(err)
	}
	if m.List()[0].Enabled || len(m.Grants(p.ID)) != 0 {
		t.Fatal("reinstallation inherited privileges")
	}
	preview.Author = "Changed publisher"
	if _, err := m.InstallReviewed(filename, preview); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("package review mismatch accepted")
	}
}

func TestUninstallManuallyDeployedWASMPlugin(t *testing.T) {
	root := t.TempDir()
	// Directory names of manually deployed plugins need not equal manifest IDs.
	dir := filepath.Join(root, "local-extension")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	code := binary.EncodeModule(fixtureModule(`{"result":true}`, false, false))
	p := manifestFor(code)
	p.ID, p.Enabled = "org.example.local", true
	raw, _ := json.Marshal(p)
	if err := os.WriteFile(filepath.Join(dir, manifestName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, p.Entrypoint), code, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	if err := m.Uninstall("org.example.local"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("WASM plugin directory remains")
	}
	if len(m.List()) != 0 {
		t.Fatal("WASM plugin remains in installed list")
	}
	if err := m.Reload(); err != nil || len(m.List()) != 0 {
		t.Fatalf("removed WASM plugin returned on reload: %v", err)
	}
	// Re-deploying the old enabled manifest must not restore execution approval.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, manifestName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, p.Entrypoint), code, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.StopAll()
	if len(reopened.List()) != 1 || reopened.List()[0].Enabled {
		t.Fatal("redeployed WASM plugin inherited enable state")
	}
	if err := m.Uninstall("missing"); err == nil {
		t.Fatal("uninstall of unknown ID succeeded")
	}
}

func TestPackageRejectsTraversalAndInvalidManifests(t *testing.T) {
	code := binary.EncodeModule(fixtureModule(`{"result":true}`, false, false))
	for name, extra := range map[string]map[string][]byte{
		"parent":   {"../escape": []byte("bad")},
		"absolute": {"/escape": []byte("bad")},
		"windows":  {`C:\escape`: []byte("bad")},
		"state":    {".state/plugins.json": []byte("{}")},
		"case":     {"PLUGIN.JSON": []byte("{}")},
		"device":   {"CON": []byte("bad")},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := InspectPackage(writePackage(t, manifestFor(code), code, extra)); err == nil {
				t.Fatal("unsafe path accepted")
			}
		})
	}
	for _, kind := range []string{"process", "hash", "api", "missing"} {
		t.Run(kind, func(t *testing.T) {
			p := manifestFor(code)
			switch kind {
			case "process":
				p.Runtime, p.Command = "process", "shell"
			case "hash":
				p.SHA256 = strings.Repeat("0", 64)
			case "api":
				p.APIVersion = 100
			case "missing":
				code = nil
			}
			if _, err := InspectPackage(writePackage(t, p, code, nil)); err == nil {
				t.Fatal("invalid package accepted")
			}
		})
	}
}

func TestPackageRejectsSymlinksAndOversizedEntries(t *testing.T) {
	for _, kind := range []string{"symlink", "size", "count"} {
		t.Run(kind, func(t *testing.T) {
			var buf bytes.Buffer
			z := zip.NewWriter(&buf)
			header := &zip.FileHeader{Name: "link", Method: zip.Deflate}
			if kind == "symlink" {
				header.SetMode(os.ModeSymlink | 0o777)
			}
			w, err := z.CreateHeader(header)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "size" {
				_, err = w.Write(bytes.Repeat([]byte("x"), maxWASMBytes+1))
			} else {
				_, err = w.Write([]byte("../target"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if kind == "count" {
				for i := range 129 {
					if _, err := z.Create(strings.Repeat("x", i+1)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			filename := filepath.Join(t.TempDir(), "bad.zip")
			if err := os.WriteFile(filename, buf.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := InspectPackage(filename); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
}

func TestReloadRejectsSymlinkAndDuplicateIDs(t *testing.T) {
	root := t.TempDir()
	code := binary.EncodeModule(fixtureModule(`{"result":true}`, false, false))
	p := manifestFor(code)
	p.ID = "same"
	raw, _ := json.Marshal(p)
	for _, name := range []string{"one", "two"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, manifestName), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Open(root); err == nil {
		t.Fatal("ambiguous IDs accepted")
	}
	if err := os.RemoveAll(filepath.Join(root, "two")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "plugin.wasm")
	if err := os.WriteFile(target, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "one", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := readPrivateFile(filepath.Join(root, "one"), "link", 1024); err == nil {
		t.Fatal("symlink read escaped root")
	}
}
