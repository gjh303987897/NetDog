# NetDog documentation

NetDog is a native Go + MyGo application. Development, tests and packaging use
Go commands directly. Go modules and `mygo.json` define the toolchain and
application metadata; there is no Node/npm build step or Electron runtime.

All existing and future NetDog plugins, including bundled defaults, MUST run
as WASM. See the [plugin architecture requirements](features/wasm-plugins.md#架构要求).

## Current guides

- [Contributor setup and checks](../CONTRIBUTING.md)
- [Agent and architecture rules](../AGENTS.md)
- [Android build and features](features/android.md)
- [iOS and iPadOS build, layout and keyboard shortcuts](features/ios.md)
- [Native UI architecture](features/native-ui-migration.md)
- [Implemented capabilities and release validation](features/remaining-native-migration.md)
- [First launch, imports and legacy demo cleanup](features/first-launch.md)
- [SSH jump hosts and multi-hop connections](features/ssh-jump-hosts.md)
- [Importing OpenSSH client configuration](features/ssh-config-import.md)
- [SSH reconnect settings and tmux session recovery](features/ssh-reconnect.md)
- [Built-in graphical and terminal file manager with native previews](features/file-manager.md)
- [Database workspace](features/databases.md)
- [Proxmox VE inventory, task logs and guest connections](features/proxmox.md)
- [Native VNC, Proxmox QEMU console and RDP](features/remote-desktop.md)
- [Custom keyboard shortcuts, directional splits, pane navigation and animated swaps](features/keyboard-shortcuts.md)
- [Terminal log highlights, command results and suggestions](features/terminal-hints.md)
- [Importing SSH key files and encrypted private keys](features/ssh-key-files.md)
- [Native system monitoring across local and SSH targets](features/system-monitor.md)
- [Custom title bar and platform differences](features/title-bar.md)
- [Automatic, Classic and Liquid Glass appearance](features/macos-liquid-glass.md)
- [English and Simplified Chinese localization](features/i18n.md)
- [WASM plugin installation, permissions and guest SDK](features/wasm-plugins.md)
- [Default FFmpeg progress and terminal Markdown plugins](features/default-plugins.md)
- [Plugin source layout](../plugins/README.md)
- [插件迁移：仅支持 WASM](features/plugins.md)
- [Local CLI and MCP stdio bridge](features/cli.md)
- [Local cross-compilation and manual GitHub Actions desktop builds](features/local-cross-build.md)
- [Release signing and updates](features/release-signing.md)

Run from the repository root:

```sh
go run -p=1 -tags mygo_nowebview .
```

Check and build:

```sh
go run -p=1 ./cmd/netdog-maint check-native
go test -p=1 ./...
go test -p=1 -race ./...
go vet -p=1 ./...
gofmt -l .
go build -p=1 -tags mygo_nowebview -o netdog-native .
```

`gofmt -l .` must produce no output. Packaging uses
`go run -p=1 ./cmd/netdog-maint package` with the pinned MyGo CLI installed, or
`go run -p=1 ./cmd/netdog-build` for local cross-platform distribution packages.
Run checks locally. Use **Build Desktop Packages** for manual GitHub Actions
builds of the desktop distribution packages.

## Assets and historical records

The former Electron designs, research, plugin-platform acceptance records,
archived skills, screenshots, HTML prototypes and old release notes have been
removed from the working tree. They remain available in Git history. Their old
code paths, npm commands, plugin APIs and acceptance results do not describe the
current Go application.

Use the current guides above and the Go source to determine what is implemented
and tested now. Legacy vault import and credential decryption remain supported
by Go compatibility code and require no Electron installation.

Application assets are listed in [`public/README.md`](../public/README.md).
Current native view test snapshots live in `internal/app/testdata/`.
