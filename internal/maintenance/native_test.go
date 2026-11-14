package maintenance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositoryStaysNative(t *testing.T) {
	if err := CheckNative(filepath.Join("..", "..")); err != nil {
		t.Fatal(err)
	}
}

func nativeFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, data := range map[string]string{
		"mygo.json":    `{"name":"Native","main":".","linux":{"webview":false}}`,
		"package.json": `{"scripts":{"build":"go build -tags mygo_nowebview ."}}`,
		"main.go":      `package main; import "github.com/egoist/mygo/ui"; var _ = ui.View`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestNativeGuardRejectsWebSurfacesAndMissingScripts(t *testing.T) {
	for _, tc := range []struct {
		name, file, data string
	}{
		{"webview alias", "main.go", `package main; import u "github.com/egoist/mygo/ui"; var _ = u.WebView`},
		{"HTML window", "main.go", `package main; import m "github.com/egoist/mygo"; var _ = m.WindowOptions{HTML:"<h1>Hello</h1>"}`},
		{"React view", "src/App.tsx", `export const App = () => <div/>`},
		{"web build", "mygo.json", `{"frontendDist":"frontend/dist"}`},
		{"implicit WebKit dependency", "mygo.json", `{"name":"Native"}`},
		{"Node dependencies", "package.json", `{"devDependencies":{"vite":"1.0.0"}}`},
		{"missing script", ".github/workflows/test.yml", "run: node scripts/missing.cjs\n"},
		{"Electron builder", ".github/workflows/build.yml", "run: electron-builder\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := nativeFixture(t)
			path := filepath.Join(root, tc.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := CheckNative(root); err == nil {
				t.Fatal("invalid native repository accepted")
			}
		})
	}
}

func TestNativeGuardAllowsHistoricalDocsAndExistingHelpers(t *testing.T) {
	root := nativeFixture(t)
	for name, data := range map[string]string{
		"docs/demo.html":                   "<html>Historical research</html>",
		".github/scripts/helper.cjs":       "// GitHub API adapter",
		".github/workflows/validation.yml": "run: node .github/scripts/helper.cjs\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckNative(root); err != nil {
		t.Fatal(err)
	}
}

func TestNativePackagingFlags(t *testing.T) {
	got := NativeGoFlags("-trimpath -tags=custom,another")
	if !strings.Contains(got, "-trimpath") || !strings.Contains(got, "-tags=custom,another,mygo_nowebview") {
		t.Fatalf("flags = %q", got)
	}
}
