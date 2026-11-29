<p align="center">
  <img src="public/icon.png" alt="NetDog" width="128" height="128">
</p>

<h1 align="center">NetDog</h1>

<p align="center">
  A native Go SSH manager and terminal workspace, built with
  <a href="https://github.com/egoist/mygo">MyGo</a>.
</p>

---

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja-JP.md)

On desktop, MyGo draws windows on the GPU, and terminal sessions use Ghostty's
terminal engine through `plugins/terminal`.
Development, tests and packaging use Go directly, without Node.js, npm or an
Electron runtime.

## Project origin and changes

NetDog is an independently maintained derivative of Netcatty, originally
developed by binaricat and the Netcatty contributors. It is based on upstream
commit `3096f8688`. [Upstream repository](https://github.com/binaricat/Netcatty) ·
[Base commit](https://github.com/binaricat/Netcatty/commit/3096f86889a34f1a96aaf9732e3a15bba1b2a06e)

On November 14, 2026, the project switched from Electron to a native Go and
MyGo implementation. Later changes added Android, iOS and iPadOS support, a
sandboxed WASM plugin system, and native file and database workspaces.

## Current native support

- native window, menus, vault navigation and host search
- local terminal tabs with Ghostty, title updates and clean shutdown
- SSH PTY sessions with password, private key or SSH agent authentication
- native [VNC, RDP and Proxmox QEMU consoles](docs/features/remote-desktop.md)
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
- installable sandboxed WASM plugins, explicit permissions, private storage and
  host-rendered native panels; bundled FFmpeg progress and Markdown preview
  plugins also run as WASM
- SSH monitoring panel for load, memory, disk and processes
- `netdog://` deep links and tray integration
- token-protected local CLI for live hosts, terminals and SFTP
- MCP stdio adapter over the same local control bridge
- MyGo bundles, installers, update manifests and local cross-platform packaging
- versioned JSON state with atomic writes
- NetDog vault export import
- host create/edit/delete plus keychain, snippets, known hosts, forwards and settings
- light and dark NetDog themes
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

Import an existing NetDog or Netcatty vault export:

```sh
go run -tags mygo_nowebview . -import /path/to/netdog-export.json
```

State is written to `native/vault.json` under the MyGo user-data directory. Credentials
are encrypted for this machine, and the key follows `NETDOG_SECRET` when set.

New vaults start empty, without demo hosts or sample keys. See
the first launch guide for desktop profile migration, backups and legacy demo
cleanup. [First launch and upgrades](docs/features/first-launch.md)

## Build

```sh
go build -tags mygo_nowebview -o netdog-native .
```

Builds use `mygo_nowebview`, and Linux packages set `linux.webview: false`.
The application requires neither WebView2 nor WebKitGTK.

Build installers:

```sh
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netdog-maint package
```

This command checks native architecture and enables `mygo_nowebview` before
calling `mygo build`. It accepts MyGo options, for example
`go run ./cmd/netdog-maint package -platform linux/amd64 -o /tmp/netdog-dist`.
Checks and releases run locally. Release builds can be configured to publish
signed update manifests. See the [release signing guide](docs/features/release-signing.md).

Use the local packager to build the desktop targets supported by your host.
Linux builds Windows ZIPs, AppImages and Flatpaks for x86_64 and ARM64.
macOS builds Windows ZIPs and macOS app bundles for both architectures.

```sh
go run ./cmd/netdog-build
```

Artifacts and SHA-256 checksums are written to `dist/cross/<version>/`.
The **Build Desktop Packages** GitHub Actions workflow also builds these desktop
packages on demand. See the [cross-build guide](docs/features/local-cross-build.md)
for local build tools, target selection and workflow downloads.

## Test

```sh
go run ./cmd/netdog-maint check-native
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
- `internal/theme`: NetDog design tokens
- `internal/transport`: SSH, SFTP, Telnet, serial and external clients
- `internal/cli`, `internal/mcp`: native control integrations
- `internal/i18n`: embedded English and Simplified Chinese MyGo catalogs
- `internal/plugins`, `sdk/plugin`: WASM runtime and guest SDK
- `internal/maintenance`, `cmd/netdog-maint`: local repository commands
- `internal/release`, `cmd/netdog-build`: cross-compilation and packaging

See [`AGENTS.md`](AGENTS.md) for contribution rules and the
[documentation index](docs/README.md) for current guides. Older Electron
designs and acceptance reports are available in Git history.

## License

This project is licensed under the GNU General Public License, version 3 or any
later version (`GPL-3.0-or-later`). The original copyright and license notices
continue to apply. [Full license text](LICENSE)

When distributing binaries, give recipients access to the complete
corresponding source under the GPL, including the build scripts. For a
downloadable release, you can provide the matching source archive alongside
the packages at no extra charge.
