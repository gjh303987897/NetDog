// netcatty-plugin builds a local WASM plugin package without Node or npm.
package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"netcatty/internal/domain"
	"netcatty/internal/pluginbuild"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "build-defaults" {
		flags := flag.NewFlagSet("build-defaults", flag.ExitOnError)
		root := flags.String("root", ".", "repository root")
		check := flags.Bool("check", false, "check embedded modules without rebuilding")
		_ = flags.Parse(os.Args[2:])
		var err error
		if *check {
			err = pluginbuild.Check(*root)
		} else {
			err = pluginbuild.Build(context.Background(), *root, os.Stdout)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	manifest := flag.String("manifest", "plugin.json", "path to the source manifest")
	wasm := flag.String("wasm", "plugin.wasm", "path to the compiled WASM module")
	output := flag.String("out", "plugin.netcatty-plugin", "output package")
	flag.Parse()
	if err := pack(*manifest, *wasm, *output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(*output)
}

func pack(manifestPath, wasmPath, output string) error {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var p domain.Plugin
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	code, err := os.ReadFile(wasmPath)
	if err != nil {
		return err
	}
	if len(code) < 8 || len(code) > 16<<20 || string(code[:8]) != "\x00asm\x01\x00\x00\x00" {
		return fmt.Errorf("input must be a WebAssembly core module of at most 16 MiB")
	}
	hash := sha256.Sum256(code)
	p.SHA256, p.Enabled = hex.EncodeToString(hash[:]), false
	if p.Runtime != domain.PluginRuntimeWASM {
		return fmt.Errorf("packages must explicitly declare runtime: wasm")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	raw, err = json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(output), ".pack-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	z := zip.NewWriter(f)
	for _, entry := range []struct {
		name string
		data []byte
	}{{"plugin.json", raw}, {p.Entrypoint, code}} {
		w, err := z.Create(entry.name)
		if err == nil {
			_, err = w.Write(entry.data)
		}
		if err != nil {
			_ = z.Close()
			_ = f.Close()
			return err
		}
	}
	zipErr := z.Close()
	closeErr := f.Close()
	if zipErr != nil {
		return zipErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), output)
}
