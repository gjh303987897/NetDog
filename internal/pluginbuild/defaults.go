// Package pluginbuild regenerates and checks the embedded default WASM modules.
// It can bootstrap missing assets without importing the plugin runtime.
package pluginbuild

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"netcatty/internal/buildguard"
	"netcatty/internal/domain"
)

var names = []string{"ffmpeg-log", "markdown-preview", "git-status", "docker-ps"}

const outputDir = "internal/plugins/builtin/modules"
const rebuild = "go run ./cmd/netcatty-plugin build-defaults"

func sourceDigest(root string) (string, error) {
	files := []string{"go.mod", "go.sum"}
	dirs := []string{"sdk/plugin", "internal/pluginbuild"}
	for _, name := range names {
		dirs = append(dirs, "plugins/"+name)
	}
	for _, dir := range dirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if ext := filepath.Ext(path); ext == ".go" || ext == ".json" {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	slices.Sort(files)
	sum := sha256.New()
	fmt.Fprintln(sum, runtime.Version())
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(sum, "%d:%s:%d:", len(file), file, len(data))
		_, _ = sum.Write(data)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Check rejects stale guest code and damaged generated manifests/modules.
func Check(root string) error {
	digest, err := sourceDigest(root)
	if err != nil {
		return err
	}
	stamp, err := os.ReadFile(filepath.Join(root, outputDir, "sources.sha256"))
	if err != nil || strings.TrimSpace(string(stamp)) != digest {
		return fmt.Errorf("default WASM modules are missing or stale; run %s", rebuild)
	}
	for _, name := range names {
		dir := filepath.Join(root, outputDir, name)
		raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
		if err != nil {
			return err
		}
		var p domain.Plugin
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		if err := p.Validate(); err != nil {
			return err
		}
		code, err := os.ReadFile(filepath.Join(dir, p.Entrypoint))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(code)
		if p.ID != "netcatty."+name || !bytes.HasPrefix(code, []byte{0, 'a', 's', 'm', 1, 0, 0, 0}) ||
			len(code) > 16<<20 || p.SHA256 != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("invalid bundled module %s; run %s", name, rebuild)
		}
	}
	return nil
}

// Build uses the project's Go toolchain, independent of the desktop target.
func Build(ctx context.Context, root string, log io.Writer) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	digest, err := sourceDigest(root)
	if err != nil {
		return err
	}
	limits, err := buildguard.FromEnv()
	if err != nil {
		return err
	}
	ctx, finish, err := limits.Start(ctx, root)
	if err != nil {
		return err
	}
	defer finish()
	work, err := buildguard.Temp(root)
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	type artifact struct {
		name string
		data []byte
	}
	var artifacts []artifact
	for _, name := range names {
		filename := filepath.Join(work, name+".wasm")
		cmd := buildguard.Command(ctx, "go", "build", "-trimpath", "-buildvcs=false",
			"-buildmode=c-shared", "-ldflags=-s -w", "-o", filename, "./plugins/"+name+"/guest")
		cmd.Dir = root
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			switch strings.ToUpper(key) {
			case "GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS":
				continue
			}
			cmd.Env = append(cmd.Env, entry)
		}
		cmd.Env = limits.Env(append(cmd.Env, "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0"), "", work)
		cmd.Stdout, cmd.Stderr = log, log
		if err := buildguard.Result(ctx, cmd.Run()); err != nil {
			return fmt.Errorf("build %s: %w", name, err)
		}
		code, err := os.ReadFile(filename)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(root, "plugins", name, "plugin.json"))
		if err != nil {
			return err
		}
		var p domain.Plugin
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		sum := sha256.Sum256(code)
		p.SHA256, p.Enabled = hex.EncodeToString(sum[:]), false
		if err := p.Validate(); err != nil {
			return err
		}
		if p.ID != "netcatty."+name || p.Entrypoint != "plugin.wasm" {
			return fmt.Errorf("unexpected default manifest for %s", name)
		}
		raw, err = json.MarshalIndent(p, "", "  ")
		if err != nil {
			return err
		}
		artifacts = append(artifacts, artifact{name + "/" + p.Entrypoint, code},
			artifact{name + "/plugin.json", append(raw, '\n')})
		fmt.Fprintf(log, "%s: %d bytes · SHA-256 %s\n", name, len(code), p.SHA256)
	}
	artifacts = append(artifacts, artifact{"sources.sha256", []byte(digest + "\n")})
	for _, a := range artifacts {
		filename := filepath.Join(root, outputDir, filepath.FromSlash(a.name))
		if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filename, a.data, 0o644); err != nil {
			return err
		}
	}
	return Check(root)
}
