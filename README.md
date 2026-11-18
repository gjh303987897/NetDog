<p align="center">
  <img src="public/icon.png" alt="Netcatty" width="128" height="128">
</p>

<h1 align="center">Netcatty</h1>

<p align="center">
  A native Go SSH manager and terminal workspace, built with
  <a href="https://github.com/egoist/mygo">MyGo</a>.
</p>

---

Netcatty is a native Go desktop application. MyGo draws windows on the GPU, and
terminal sessions use Ghostty's terminal engine through `plugins/terminal`.
Development, tests and packaging use Go directly, without Node.js, npm or an
Electron runtime.

## Current native support

- native window, menus, vault navigation and host search
- local terminal tabs with Ghostty, title updates and clean shutdown
- SSH PTY sessions with password, private key or SSH agent authentication
- Telnet sessions, configurable serial devices, Mosh and ET
- native split panes with drag/keyboard resizing, saved proportions and close/collapse
- native SFTP directory browsing and file preview
- SFTP upload/download with overwrite confirmation
- resumable SFTP transfer queue and directory transfer
- real local port-forward tunnels over SSH
- host-key approval prompts and a dedicated known_hosts file
- credentials encrypted at rest with AES-GCM
- migration of legacy Electron `enc:v1` credentials
- private GitHub Gist sync with three-way merge, local credential preservation and revision restore
- OpenAI-compatible AI agent with terminal, host and SFTP tools
- streaming AI responses with terminal-write approval
- installable sandboxed WASM plugins, explicit permissions, private storage and
  host-rendered native panels; bundled FFmpeg progress and Markdown preview
  plugins also run as WASM
- SSH monitoring panel for load, memory, disk and processes
- `netcatty://` deep links, tray integration and signed updates
- token-protected local CLI for live hosts, terminals and SFTP
- MCP stdio adapter over the same local control bridge
- MyGo bundles, installers, update manifests and local cross-platform packaging
- versioned JSON state with atomic writes
- Netcatty vault export import
- host create/edit/delete plus keychain, snippets, known hosts, forwards and settings
- light and dark Netcatty themes
- English and Simplified Chinese, with instant switching and system language detection
- accessibility and view tests through `ui.NewTester`

See the [WASM plugin guide](docs/features/wasm-plugins.md) for installation and development.
Choose **Settings → Language → 简体中文** for Chinese.
See [internationalization](docs/features/i18n.md) for translation development.
The mobile build guides cover [Android](docs/features/android.md) and
[iOS and iPadOS](docs/features/ios.md).

Mosh/ET require system clients. Plugin views currently support rows, columns,
text and buttons. Platform signing, clean-machine installation and update
rollbacks still require release-environment validation. See
[`docs/features/remaining-native-migration.md`](docs/features/remaining-native-migration.md).

## Requirements

- Go 1.27.4 or newer
- macOS 13+, Windows 10 1809+, or Linux with GTK 3 and glibc 2.28+
- x64 or arm64

The terminal plugin downloads `libghostty-vt` once during development. Packaged
builds must bundle it through the MyGo CLI.

## Development

```sh
go run -tags mygo_nowebview .
```

Open a local terminal from the toolbar or with `CmdOrCtrl+N`.

Import an existing Netcatty vault export:

```sh
go run -tags mygo_nowebview . -import /path/to/netcatty-export.json
```

State is written to `native/vault.json` under the MyGo user-data directory. Credentials
are encrypted for this machine, and the key follows `NETCATTY_SECRET` when set.

New vaults start empty, without demo hosts or sample keys. See
[first launch and legacy demo cleanup](docs/features/first-launch.md) for
the one-time upgrade, backup and data preservation rules.

## Build

```sh
go build -tags mygo_nowebview -o netcatty-native .
```

Builds use `mygo_nowebview`, and Linux packages set `linux.webview: false`.
The application requires neither WebView2 nor WebKitGTK.

Build installers and update manifests:

```sh
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netcatty-maint package
```

This command checks native architecture and enables `mygo_nowebview` before
calling `mygo build`. It accepts MyGo options, for example
`go run ./cmd/netcatty-maint package -platform linux/amd64 -o /tmp/netcatty-dist`.
Keep `mygo-update.key` secret and set `MYGO_UPDATER_PRIVATE_KEY` in the release
environment. GitHub Actions workflows have been removed; checks and releases run
locally. See
[`release-signing.md`](docs/features/release-signing.md) for release verification.

Cross-compile local Windows/macOS packages for x86_64 and ARM64, plus Linux
AppImage and Flatpak packages for both architectures, from a Linux host:

```sh
go run ./cmd/netcatty-build
```

Artifacts and SHA-256 checksums are written to `dist/cross/<version>/`.
See the [local cross-build guide](docs/features/local-cross-build.md) for
packaging tools, target selection and platform limitations.

## Test

```sh
go run ./cmd/netcatty-maint check-native
go test ./...
go test -race ./...
go vet ./...
test -z "$(gofmt -l .)"
```

Native views are tested without a window. Visual snapshots live in
`internal/app/testdata/`.

## Architecture

- `internal/domain`: pure models and logic
- `internal/store`: persistence and import
- `internal/app`: state, commands and native frames
- `internal/theme`: Netcatty design tokens
- `internal/transport`: SSH, SFTP, Telnet, serial and external clients
- `internal/cli`, `internal/mcp`: native control integrations
- `internal/i18n`: embedded English and Simplified Chinese MyGo catalogs
- `internal/plugins`, `sdk/plugin`: WASM runtime and guest SDK
- `internal/maintenance`, `cmd/netcatty-maint`: local repository commands
- `internal/release`, `cmd/netcatty-build`: cross-compilation and packaging

See [`AGENTS.md`](AGENTS.md) for contribution rules and the
[documentation index](docs/README.md) for current guides. Older Electron
designs and acceptance reports are available in Git history.

## License

GPL-3.0-or-later.
