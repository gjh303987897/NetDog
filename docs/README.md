# Netcatty documentation

Netcatty is a native Go + MyGo application. Development, tests and packaging use
Go commands directly. Go modules and `mygo.json` define the toolchain and
application metadata; there is no Node/npm build step or Electron runtime.

## Current guides

- [Contributor setup and checks](../CONTRIBUTING.md)
- [Agent and architecture rules](../AGENTS.md)
- [Native UI architecture](features/native-ui-migration.md)
- [Implemented capabilities and release validation](features/remaining-native-migration.md)
- [First launch, imports and legacy demo cleanup](features/first-launch.md)
- [Custom title bar and platform differences](features/title-bar.md)
- [English and Simplified Chinese localization](features/i18n.md)
- [WASM plugin installation, permissions and guest SDK](features/wasm-plugins.md)
- [Trusted local process plugin compatibility](features/plugins.md)
- [Local CLI and MCP stdio bridge](features/cli.md)
- [Local cross-compilation, AppImage and Flatpak](features/local-cross-build.md)
- [Release signing and updates](features/release-signing.md)

Run from the repository root:

```sh
go run -tags mygo_nowebview .
```

Check and build:

```sh
go run ./cmd/netcatty-maint check-native
go test ./...
go test -race ./...
go vet ./...
gofmt -l .
go build -tags mygo_nowebview -o netcatty-native .
```

`gofmt -l .` must produce no output. Packaging uses
`go run ./cmd/netcatty-maint package` with the pinned MyGo CLI installed, or
`go run ./cmd/netcatty-build` for local cross-platform distribution packages.
GitHub Actions workflows have been removed; run checks locally.

## Historical records

`archive/`, `designs/`, `plans/`, `plugin-platform/`, `research/`, `superpowers/`,
the older top-level validation/feature reports and
`features/external-mcp-privacy.md` describe the previous Electron implementation.
Their old code paths, npm commands, plugin APIs, screenshots and acceptance
results do not describe the current Go application.

Keep them as historical evidence when comparing behavior or planning a feature.
Use the current guides above and the Go source to determine what is implemented
and tested now. Legacy vault import and credential decryption remain supported
by Go compatibility code and require no Electron installation.
