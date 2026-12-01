package release

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const allDesktopTargets = "windows/amd64,windows/arm64,darwin/amd64,darwin/arm64,linux/amd64,linux/arm64"

func fixture(t *testing.T) (Options, string) {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		"mygo.json":       `{"name":"NetDog","slug":"netdog","identifier":"app.netdog.desktop","version":"1.2.3","icon":"public/icon.png","linux":{"webview":false},"updates":{"privateKey":"mygo-update.key"}}`,
		"go.mod":          "module example\n\ngo 1.27.4\n",
		"go.sum":          "",
		"main.go":         "package main\nfunc main() {}\n",
		"LICENSE":         "license",
		"public/icon.png": "icon",
		"internal/x.go":   "package internal\n",
		".env":            "PRIVATE=value",
		"mygo-update.key": "private key",
		"dist/old.zip":    "old artifact",
	} {
		if err := writeFile(filepath.Join(root, filepath.FromSlash(name)), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return Options{Root: root, Out: "dist/cross", Targets: allDesktopTargets, LinuxFormats: "appimage,flatpak",
		AppImageTool: "appimagetool", Flatpak: "flatpak", RuntimeVersion: "25.08"}, root
}

func TestPlanAndDryRun(t *testing.T) {
	opts, root := fixture(t)
	opts.Version, opts.DryRun = "v2.3.4", true
	var log strings.Builder
	if err := Build(context.Background(), opts, &log); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2.3.4", "windows/arm64", "darwin/amd64", "linux/arm64", "appimage, flatpak"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("plan missing %q: %s", want, log.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "dist/cross")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote output")
	}
	for _, invalid := range []string{"", "windows/386", "linux/arm", "darwin/universal", "linux/amd64,linux/amd64", "linux/amd64,invalid"} {
		opts.Targets = invalid
		if _, err := plan(opts, io.Discard); err == nil {
			t.Errorf("accepted invalid targets %q", invalid)
		}
	}
	opts.Targets = allDesktopTargets
	for _, invalid := range []string{"../escape", "1.2.3/../../escape", "invalid"} {
		opts.Version = invalid
		if _, err := plan(opts, io.Discard); err == nil {
			t.Errorf("accepted invalid version %q", invalid)
		}
	}
}

func TestSnapshotLeavesSourceAndSecretsAlone(t *testing.T) {
	opts, root := fixture(t)
	opts.Version = "4.5.6"
	before, err := os.ReadFile(filepath.Join(root, "mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := plan(opts, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	b.source = filepath.Join(t.TempDir(), "source")
	if err := b.snapshot(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "mygo.json"))
	if string(before) != string(after) {
		t.Fatal("source configuration changed")
	}
	var cfg map[string]any
	snapshot, err := os.ReadFile(filepath.Join(b.source, "mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(snapshot, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["version"] != "4.5.6" || cfg["updates"] != nil {
		t.Fatalf("incorrect build configuration: %s", snapshot)
	}
	for _, excluded := range []string{".env", "mygo-update.key", "dist"} {
		if _, err := os.Stat(filepath.Join(b.source, excluded)); !os.IsNotExist(err) {
			t.Errorf("snapshot included %s", excluded)
		}
	}
	if _, err := os.Stat(filepath.Join(b.source, "internal/x.go")); err != nil {
		t.Fatal("source file was not copied:", err)
	}
}

func TestArchivesPreserveExecutablesAndBundleLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows test hosts may not permit symlinks")
	}
	src := t.TempDir()
	if err := writeFile(filepath.Join(src, "NetDog.app/Contents/MacOS/NetDog"), "binary", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("MacOS/NetDog", filepath.Join(src, "NetDog.app/Contents/executable")); err != nil {
		t.Fatal(err)
	}
	for _, zipFormat := range []bool{true, false} {
		dst := filepath.Join(t.TempDir(), "artifact")
		if err := archive(t.Context(), src, dst, zipFormat); err != nil {
			t.Fatal(err)
		}
		seenBinary, seenLink := false, false
		if zipFormat {
			z, err := zip.OpenReader(dst)
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range z.File {
				if strings.HasSuffix(file.Name, "/MacOS/NetDog") {
					seenBinary = file.Mode()&0o111 != 0
				}
				if strings.HasSuffix(file.Name, "/executable") {
					r, err := file.Open()
					if err != nil {
						t.Fatal(err)
					}
					content, err := io.ReadAll(r)
					r.Close()
					if err != nil {
						t.Fatal(err)
					}
					seenLink = file.Mode()&os.ModeSymlink != 0 && string(content) == "MacOS/NetDog"
				}
			}
			z.Close()
		} else {
			f, err := os.Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			g, err := gzip.NewReader(f)
			if err != nil {
				t.Fatal(err)
			}
			r := tar.NewReader(g)
			for {
				h, err := r.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if strings.HasSuffix(h.Name, "/MacOS/NetDog") {
					seenBinary = h.Mode&0o111 != 0
				}
				if strings.HasSuffix(h.Name, "/executable") {
					seenLink = h.Typeflag == tar.TypeSymlink && h.Linkname == "MacOS/NetDog"
				}
			}
			g.Close()
			f.Close()
		}
		if !seenBinary || !seenLink {
			t.Fatalf("zip=%v: executable=%v symlink=%v", zipFormat, seenBinary, seenLink)
		}
	}
}

func TestCopyRejectsEscapingLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows test hosts may not permit symlinks")
	}
	src := t.TempDir()
	if err := os.Symlink("../secret", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(src, filepath.Join(t.TempDir(), "out")); err == nil {
		t.Fatal("copied a link outside the source tree")
	}
}

func TestPublishRestoresPreviousArtifactsOnFailure(t *testing.T) {
	root := t.TempDir()
	final, backup := filepath.Join(root, "final"), filepath.Join(root, "backup")
	if err := writeFile(filepath.Join(final, "old"), "previous", 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publish(filepath.Join(root, "missing"), final, backup); err == nil {
		t.Fatal("publish succeeded without new artifacts")
	}
	got, err := os.ReadFile(filepath.Join(final, "old"))
	if err != nil || string(got) != "previous" {
		t.Fatalf("previous artifacts lost: %q %v", got, err)
	}
}

func TestFlatpakPermissions(t *testing.T) {
	permissions := flatpakPermissions()
	for _, needed := range []string{"--share=network", "--socket=wayland", "--socket=fallback-x11", "--socket=ssh-auth", "--filesystem=home", "--talk-name=org.freedesktop.secrets"} {
		if !slices.Contains(permissions, needed) {
			t.Errorf("missing permission for native SSH manager: %s", needed)
		}
	}
	for _, broad := range []string{"--filesystem=host", "--device=all", "--socket=session-bus", "--talk-name=org.freedesktop.Flatpak"} {
		if slices.Contains(permissions, broad) {
			t.Errorf("unexpected permission: %s", broad)
		}
	}
}

func TestArtifactManifestMatchesFileContent(t *testing.T) {
	b := &builder{cfg: config{Version: "1.2.3"}, stage: t.TempDir()}
	content := []byte("release archive")
	file := filepath.Join(b.stage, "netdog-1.2.3-windows-arm64.zip")
	if err := os.WriteFile(file, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.record(target{"windows", "arm64"}, "zip", file); err != nil {
		t.Fatal(err)
	}
	if err := b.writeManifest(); err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Version   string     `json:"version"`
		Artifacts []artifact `json:"artifacts"`
	}
	data, err := os.ReadFile(filepath.Join(b.stage, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != "1.2.3" || len(manifest.Artifacts) != 1 {
		t.Fatalf("incorrect manifest: %s", data)
	}
	a := manifest.Artifacts[0]
	hash := sha256.Sum256(content)
	want := fmt.Sprintf("%x", hash)
	if a.Target != "windows/arm64" || a.Size != int64(len(content)) || a.SHA256 != want {
		t.Fatalf("incorrect artifact: %+v", a)
	}
	sums, err := os.ReadFile(filepath.Join(b.stage, "SHA256SUMS"))
	if err != nil || string(sums) != want+"  "+filepath.Base(file)+"\n" {
		t.Fatalf("incorrect SHA256SUMS: %q %v", sums, err)
	}
}

func TestBuildPackagesEachTargetBeforeStartingNext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a Unix shell as a build tool fixture")
	}
	opts, root := fixture(t)
	opts.Targets = "windows/amd64,windows/arm64"
	t.Setenv("NETDOG_BUILD_JOBS", "1")
	t.Setenv("NETDOG_BUILD_TIMEOUT", "10s")
	tools := t.TempDir()
	// Stand in for the Go and MyGo invocations without rebuilding the app.
	// The second target checks that the first one is already in the staging area.
	script := `#!/bin/sh
set -eu
if [ "$1" = list ]; then
    printf 'v0.10.0\n'
    exit
fi
[ "$GOMAXPROCS" = 1 ]
[ "$GOFLAGS" = '-tags=mygo_nowebview -p=1' ]
[ "$TMPDIR" = "$GOTMPDIR" ]
case "$GOTMPDIR" in */.mygo/netdog-work-*) ;; *) exit 2;; esac
[ "$4" = -platform ]
[ "$6" = -o ]
case "$5" in
    windows/amd64) target=windows-amd64 ;;
    windows/arm64)
        target=windows-arm64
        [ -f "$7/../artifacts/netdog-1.2.3-windows-amd64.zip" ]
        [ ! -e "$7/windows-amd64" ] ;;
    *) exit 3 ;;
esac
mkdir -p "$7/$target"
printf 'program' > "$7/$target/NetDog.exe"
printf 'library' > "$7/$target/ghostty-vt.dll"
`
	if err := writeFile(filepath.Join(tools, "go"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	var log strings.Builder
	if err := Build(t.Context(), opts, &log); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	out := filepath.Join(root, "dist", "cross", "1.2.3")
	for _, name := range []string{"netdog-1.2.3-windows-amd64.zip", "netdog-1.2.3-windows-arm64.zip", "SHA256SUMS", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatal(err)
		}
	}
}
