// Package release builds local desktop artifacts without changing the source
// configuration or requiring publishing credentials.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"netdog/internal/brand"
	"netdog/internal/buildguard"
	"netdog/internal/maintenance"
)

const DefaultTargets = "windows/amd64,windows/arm64,darwin/amd64,darwin/arm64,linux/amd64,linux/arm64"

type Options struct {
	Root, Out, Version, Targets, LinuxFormats string
	AppImageTool, AppImageRuntimeDir, Flatpak string
	RuntimeVersion                            string
	DryRun, DuckDB                            bool
}

type target struct{ OS, Arch string }

func (t target) String() string { return t.OS + "/" + t.Arch }
func (t target) dir() string    { return t.OS + "-" + t.Arch }
func (t target) linuxArch() string {
	if t.Arch == "arm64" {
		return "aarch64"
	}
	return "x86_64"
}

type config struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Identifier string `json:"identifier"`
	Version    string `json:"version"`
	Icon       string `json:"icon"`
}

type artifact struct {
	File   string `json:"file"`
	Target string `json:"target"`
	Format string `json:"format"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type builder struct {
	limits    buildguard.Limits
	buildTemp string
	opts      Options
	cfg       config
	targets   []target
	formats   []string
	root      string
	work      string
	source    string
	stage     string
	log       io.Writer
	artifacts []artifact
}

var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
var branchPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Build publishes a complete version directory only after every selected target
// has succeeded. Failed builds leave earlier artifacts intact.
func Build(ctx context.Context, opts Options, log io.Writer) error {
	b, err := plan(opts, log)
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "%s %s → %s\n", b.cfg.Name, b.cfg.Version, filepath.Join(b.opts.Out, b.cfg.Version))
	fmt.Fprintf(log, "Build targets run in sequence. Go jobs: %d. Time limit: %s.\n", b.limits.Jobs, b.limits.Timeout)
	for _, t := range b.targets {
		formats := "zip"
		if t.OS == "darwin" {
			formats = ".app in tar.gz"
		} else if t.OS == "linux" {
			formats = strings.Join(b.formats, ", ")
		}
		if opts.DuckDB {
			formats += " (with DuckDB)"
		}
		fmt.Fprintf(log, "  %-14s %s\n", t, formats)
	}
	if opts.DryRun {
		return nil
	}
	ctx, finish, err := b.limits.Start(ctx, b.root)
	if err != nil {
		return err
	}
	defer finish()
	if err := b.preflight(); err != nil {
		return err
	}
	if err := os.MkdirAll(b.opts.Out, 0o755); err != nil {
		return err
	}
	b.work, err = os.MkdirTemp(b.opts.Out, ".work-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(b.work)
	b.buildTemp, err = buildguard.Temp(b.root)
	if err != nil {
		return err
	}
	defer os.RemoveAll(b.buildTemp)
	b.source, b.stage = filepath.Join(b.work, "source"), filepath.Join(b.work, "artifacts")
	if err := b.snapshot(); err != nil {
		return err
	}
	if err := os.MkdirAll(b.stage, 0o755); err != nil {
		return err
	}
	// Resolve the CLI from the project's dependency, never a floating @latest
	// or a globally installed version.
	output, err := b.output(ctx, b.source, "go", "list", "-m", "-f", "{{.Version}}", "github.com/egoist/mygo")
	if err != nil {
		return err
	}
	mygoVersion := strings.TrimSpace(string(output))
	if !strings.HasPrefix(mygoVersion, "v") {
		return fmt.Errorf("expected a released MyGo dependency, got %q", mygoVersion)
	}
	packages := filepath.Join(b.work, "packages")
	for i, t := range b.targets {
		if err := buildguard.Result(ctx, nil); err != nil {
			return err
		}
		fmt.Fprintf(log, "\n[%d/%d] Building %s\n", i+1, len(b.targets), t)
		args := []string{"run", "github.com/egoist/mygo/cmd/mygo@" + mygoVersion, "build",
			"-platform", t.String(), "-o", packages,
			"-skip-dmg", "-skip-notarize", "-skip-installer", "-sign", "-"}
		var buildEnv []string
		if opts.DuckDB {
			buildEnv = []string{"CGO_ENABLED=1"}
			if compiler := duckDBCompiler(t); compiler != "" {
				buildEnv = append(buildEnv, "CC="+compiler)
			}
		}
		if err := b.run(ctx, b.source, buildEnv, "go", args...); err != nil {
			return fmt.Errorf("build %s: %w", t, err)
		}
		fmt.Fprintf(log, "[%d/%d] Packaging %s\n", i+1, len(b.targets), t)
		packageDir := filepath.Join(packages, t.dir())
		if err := b.packageTarget(ctx, t, packageDir); err != nil {
			return fmt.Errorf("package %s: %w", t, buildguard.Result(ctx, err))
		}
		if err := os.RemoveAll(packageDir); err != nil {
			return err
		}
	}
	if err := b.writeManifest(); err != nil {
		return err
	}
	if err := buildguard.Result(ctx, nil); err != nil {
		return err
	}
	final := filepath.Join(b.opts.Out, b.cfg.Version)
	if err := publish(b.stage, final, filepath.Join(b.work, "previous")); err != nil {
		return err
	}
	fmt.Fprintf(log, "\nCreated %d artifacts in %s\n", len(b.artifacts), final)
	return nil
}

func plan(opts Options, log io.Writer) (*builder, error) {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, err
	}
	if err := maintenance.CheckNative(root); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(root, "mygo.json"))
	if err != nil {
		return nil, err
	}
	limits, err := buildguard.FromEnv()
	if err != nil {
		return nil, err
	}
	b := &builder{opts: opts, root: root, log: log, limits: limits}
	if err := json.Unmarshal(raw, &b.cfg); err != nil {
		return nil, err
	}
	if opts.Version != "" {
		b.cfg.Version = strings.TrimPrefix(opts.Version, "v")
	}
	if !versionPattern.MatchString(b.cfg.Version) {
		return nil, fmt.Errorf("invalid package version %q", b.cfg.Version)
	}
	// These are also used in generated file names, shell launchers and metadata.
	if b.cfg.Name != brand.Name || b.cfg.Slug != brand.Slug || b.cfg.Identifier != brand.Identifier {
		return nil, fmt.Errorf("this packager expects NetDog's name, slug and application identifier")
	}
	for _, value := range strings.Split(opts.Targets, ",") {
		osName, arch, ok := strings.Cut(strings.TrimSpace(value), "/")
		t := target{osName, arch}
		if !ok || !slices.Contains([]string{"windows", "darwin", "linux"}, osName) || !slices.Contains([]string{"amd64", "arm64"}, arch) {
			return nil, fmt.Errorf("unsupported target %q: use windows/darwin/linux with amd64 or arm64 (32-bit x86/ARM is not supported by MyGo)", value)
		}
		if slices.Contains(b.targets, t) {
			return nil, fmt.Errorf("duplicate target %q", value)
		}
		if opts.DuckDB && t.OS == "windows" && t.Arch == "arm64" {
			return nil, fmt.Errorf("DuckDB does not have a bundled Go library for %s; package this target without -duckdb", t)
		}
		b.targets = append(b.targets, t)
	}
	for _, value := range strings.Split(opts.LinuxFormats, ",") {
		value = strings.TrimSpace(value)
		if !slices.Contains([]string{"appimage", "flatpak"}, value) || slices.Contains(b.formats, value) {
			return nil, fmt.Errorf("invalid or duplicate Linux format %q: use appimage,flatpak", value)
		}
		b.formats = append(b.formats, value)
	}
	if !branchPattern.MatchString(opts.RuntimeVersion) {
		return nil, fmt.Errorf("invalid Flatpak runtime branch %q", opts.RuntimeVersion)
	}
	// Resolve relative output paths against the project root, not a temporary
	// build directory.
	if !filepath.IsAbs(opts.Out) {
		opts.Out = filepath.Join(root, opts.Out)
	}
	b.opts.Out, err = filepath.Abs(opts.Out)
	if err != nil {
		return nil, err
	}
	for _, path := range []*string{&b.opts.AppImageTool, &b.opts.Flatpak, &b.opts.AppImageRuntimeDir} {
		if *path != "" && (strings.ContainsAny(*path, `/\`) || path == &b.opts.AppImageRuntimeDir) {
			*path, err = filepath.Abs(*path)
			if err != nil {
				return nil, err
			}
		}
	}
	return b, nil
}

func (b *builder) preflight() error {
	for _, t := range b.targets {
		if b.opts.DuckDB && (t.OS != runtime.GOOS || t.Arch != runtime.GOARCH) && duckDBCompiler(t) == "" {
			return fmt.Errorf("DuckDB needs a C compiler for %s: set %s or CC", t, duckDBCompilerEnv(t))
		}
		if t.OS != "linux" {
			continue
		}
		if runtime.GOOS != "linux" {
			return fmt.Errorf("AppImage/Flatpak packaging requires a Linux build host; use -targets windows/amd64,windows/arm64,darwin/amd64,darwin/arm64 on this host")
		}
		for _, format := range b.formats {
			tool := b.opts.Flatpak
			if format == "appimage" {
				tool = b.opts.AppImageTool
				for _, helper := range []string{"mksquashfs", "file", "desktop-file-validate"} {
					if _, err := exec.LookPath(helper); err != nil {
						return fmt.Errorf("AppImage packaging needs %s; install squashfs-tools, file and desktop-file-utils", helper)
					}
				}
				if b.opts.AppImageRuntimeDir != "" {
					if _, err := os.Stat(filepath.Join(b.opts.AppImageRuntimeDir, "runtime-"+t.linuxArch())); err != nil {
						return fmt.Errorf("AppImage runtime for %s: %w", t, err)
					}
				}
			}
			if _, err := exec.LookPath(tool); err != nil {
				return fmt.Errorf("%s packaging tool %q is missing; see docs/features/local-cross-build.md", format, tool)
			}
		}
	}
	return nil
}

func duckDBCompilerEnv(t target) string {
	return "NETDOG_DUCKDB_CC_" + strings.ToUpper(t.OS+"_"+t.Arch)
}

func duckDBCompiler(t target) string {
	if compiler := brand.Env("DUCKDB_CC_" + strings.ToUpper(t.OS+"_"+t.Arch)); compiler != "" {
		return compiler
	}
	return os.Getenv("CC")
}

// snapshot intentionally copies source directories, not arbitrary repository
// files: local vaults, signing keys, .env and earlier builds never enter packages.
func (b *builder) snapshot() error {
	if err := os.MkdirAll(b.source, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(b.root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && (strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum" || name == "LICENSE") {
			if err := copyTree(filepath.Join(b.root, name), filepath.Join(b.source, name)); err != nil {
				return err
			}
		}
	}
	for _, name := range []string{"internal", "public", "sdk", "cmd", "examples", "resources"} {
		src := filepath.Join(b.root, name)
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		}
		if err := copyTree(src, filepath.Join(b.source, name)); err != nil {
			return err
		}
	}
	var cfg map[string]any
	data, err := os.ReadFile(filepath.Join(b.root, "mygo.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	cfg["version"] = b.cfg.Version
	// Local distribution packages do not publish, read signing keys, or create
	// delta updates. Flatpak updates belong to its package manager.
	delete(cfg, "updates")
	if settings, ok := cfg["linux"].(map[string]any); ok {
		// The cross builder packages the staging directory itself.
		settings["formats"] = []string{}
	}
	for platform, keys := range map[string][]string{
		"macos":   {"signingIdentity", "notarize", "provisioningProfile"},
		"windows": {"certificate", "certificatePassword", "signCommand"},
	} {
		if settings, ok := cfg[platform].(map[string]any); ok {
			for _, key := range keys {
				delete(settings, key)
			}
		}
	}
	data, err = json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(b.source, "mygo.json"), append(data, '\n'), 0o644)
}

func (b *builder) env(extra []string) []string {
	var env []string
	overrides := []string{"GOOS", "GOARCH", "GOAMD64", "GOARM64", "CGO_ENABLED", "GOFLAGS", "MYGO_INSPECTOR", "TMPDIR", "TMP", "TEMP"}
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if !slices.Contains(overrides, strings.ToUpper(key)) {
			env = append(env, value)
		}
	}
	env = append(env, "CGO_ENABLED=0", "GOAMD64=v1", "GOARM64=v8.0", "MYGO_INSPECTOR=0")
	return b.limits.Env(append(env, extra...), "-tags=mygo_nowebview", b.buildTemp)
}

func (b *builder) run(ctx context.Context, dir string, env []string, tool string, args ...string) error {
	fmt.Fprintf(b.log, "\n> %s %s\n", filepath.Base(tool), strings.Join(args, " "))
	cmd := buildguard.Command(ctx, tool, args...)
	cmd.Dir, cmd.Env = dir, b.env(env)
	cmd.Stdout, cmd.Stderr = b.log, b.log
	if err := buildguard.Result(ctx, cmd.Run()); err != nil {
		return fmt.Errorf("%s: %w", tool, err)
	}
	return nil
}

func (b *builder) output(ctx context.Context, dir, tool string, args ...string) ([]byte, error) {
	cmd := buildguard.Command(ctx, tool, args...)
	cmd.Dir, cmd.Env = dir, b.env(nil)
	output, err := cmd.CombinedOutput()
	if err := buildguard.Result(ctx, err); err != nil {
		return nil, fmt.Errorf("%s: %w\n%s", tool, err, output)
	}
	return output, nil
}

func (b *builder) record(t target, format, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	if err != nil {
		return err
	}
	b.artifacts = append(b.artifacts, artifact{filepath.Base(file), t.String(), format, hex.EncodeToString(hash.Sum(nil)), size})
	return nil
}

func (b *builder) writeManifest() error {
	slices.SortFunc(b.artifacts, func(a, c artifact) int { return strings.Compare(a.File, c.File) })
	var sums strings.Builder
	for _, a := range b.artifacts {
		fmt.Fprintf(&sums, "%s  %s\n", a.SHA256, a.File)
	}
	data, err := json.MarshalIndent(struct {
		Version   string     `json:"version"`
		Artifacts []artifact `json:"artifacts"`
	}{b.cfg.Version, b.artifacts}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(b.stage, "manifest.json"), append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(b.stage, "SHA256SUMS"), []byte(sums.String()), 0o644)
}

func publish(stage, final, backup string) error {
	if _, err := os.Lstat(final); err == nil {
		if err := os.Rename(final, backup); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, final); err != nil {
		if _, statErr := os.Lstat(backup); statErr == nil {
			if restoreErr := os.Rename(backup, final); restoreErr != nil {
				return fmt.Errorf("publish: %v; restoring previous artifacts: %w", err, restoreErr)
			}
		}
		return err
	}
	return nil
}
