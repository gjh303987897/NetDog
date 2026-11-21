// netcatty-build cross-compiles and packages local desktop distributions.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"netcatty/internal/release"
)

func main() {
	var opts release.Options
	flag.StringVar(&opts.Root, "root", ".", "project root")
	flag.StringVar(&opts.Out, "out", "dist/cross", "output directory (a version subdirectory is created)")
	flag.StringVar(&opts.Version, "version", "", "package version, defaults to mygo.json; does not edit the source")
	flag.StringVar(&opts.Targets, "targets", release.DefaultTargets, "comma-separated GOOS/GOARCH targets (amd64=x86_64, arm64=ARM64)")
	flag.StringVar(&opts.LinuxFormats, "linux-formats", "appimage,flatpak", "comma-separated Linux formats: appimage,flatpak")
	flag.StringVar(&opts.AppImageTool, "appimagetool", "appimagetool", "path to the host's appimagetool executable or AppImage")
	flag.StringVar(&opts.AppImageRuntimeDir, "appimage-runtime-dir", "", "optional directory containing runtime-x86_64 and runtime-aarch64 for offline AppImage packaging")
	flag.StringVar(&opts.Flatpak, "flatpak", "flatpak", "path to the host's flatpak executable")
	flag.StringVar(&opts.RuntimeVersion, "flatpak-runtime-version", "25.08", "org.freedesktop.Platform runtime branch")
	flag.BoolVar(&opts.DuckDB, "duckdb", false, "include DuckDB using cgo and the target C toolchain")
	flag.BoolVar(&opts.DryRun, "dry-run", false, "print the build plan without building or writing files")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected arguments:", flag.Args())
		os.Exit(2)
	}
	if err := release.Build(context.Background(), opts, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Build failed:", err)
		os.Exit(1)
	}
}
