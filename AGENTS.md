# NetDog Agents Guide

NetDog is a native Go SSH manager for desktop, Android, iOS and iPadOS built
with [MyGo](https://github.com/egoist/mygo). Go modules (`go.mod` / `go.sum`) and
`mygo.json` are the build and packaging sources of truth. Development, tests and
packaging use Go commands directly; Node.js and npm are not part of the toolchain.

Do not add Electron, React, Vite, xterm.js, a JavaScript frontend, npm manifests
or a web shell. Implement new application features in Go with MyGo native UI.
Legacy Electron data import and credential decryption are compatibility code,
not a dependency on the old runtime; preserve them when editing persistence.

## Architecture

- `internal/domain/`: pure models and helpers. No filesystem, window or UI state.
- `internal/store/`: persistence boundaries and migration/import code.
- `internal/app/`: application state, commands and MyGo frame builders.
- `internal/transport/ssh`: SSH client, host-key verification and PTY sessions.
- `internal/transport/sftp`: SFTP listing and transfers.
- `internal/transport/proxmox`: PVE inventory, task logs and short-lived QEMU
  console tickets. HTTPS verifies certificates and can route through saved SSH hosts.
- `internal/transport/vnc`, `rdp`, `remotedesktop`: native viewer protocol
  adapters and shared input/frame contract. Keep certificate verification and
  bounded frame sizes. See `docs/features/remote-desktop.md`.
- `internal/filemanager/`: built-in terminal file manager, Go filesystem and SFTP
  backends, bounded previews and desktop file staging. This is a core capability.
- `internal/transport/telnet`, `serial`, `external`: Telnet, serial and Mosh/ET.
- `internal/monitor/`: read-only system sampling for local and final SSH targets,
  with Linux, macOS and Windows adapters. Reuse the SSH transport and sample the
  final target instead of a jump host.
- `internal/sync`: GitHub Gist transport.
- `internal/terminaloutput`: native FFmpeg progress, Markdown, Git and Docker
  parsers for bounded terminal history.
- `internal/cli`: token-protected live control client.
- `internal/mcp`: MCP stdio adapter over the native control bridge.
- `internal/maintenance`, `cmd/netdog-maint`: local repository checks and helpers.
- `internal/release`, `cmd/netdog-build`: local cross-compilation, portable
  archives, AppImage and Flatpak packaging.
- `internal/theme/`: NetDog design tokens over MyGo's accessible theme.
- `internal/i18n/`: embedded English and Simplified Chinese MyGo catalogs.
- `main.go`: desktop lifecycle, window, menus and state attachment.
- `main_mobile.go`, `internal/mobileterm`: shared Android, iOS and iPadOS
  startup, and the Go VT terminal used by the mobile workspace.

Dependencies flow inward: app -> store/domain; domain imports no app code.
View code may read domain models, but transport and persistence stay outside it.

## Native UI rules

- Build frames with `ui.View`. Views must stay native.
  Do not use `ui.WebView`, HTML, DOM or browser-rendered controls.
- Never keep `ui.Element` values in app state. Store durable identity in the model,
  `ui.Handle` or `ui.ListState`.
- Use MyGo `plugins/terminal` for desktop panes and `internal/mobileterm` for
  mobile SSH sessions. Do not reintroduce xterm.js.
- Marshal background changes through `mygo.RunOnMain`, `Window.Update` or
  `Window.Invalidate`.
- Cache theme identities; rebuilding a `ui.Theme` every frame forces terminals to
  reapply colors.
- Release terminals on tab close and window close.
- Keep file-manager input/output separate from the original shell. File access
  uses Go or SFTP, never interpolated shell commands. Remote desktop opens use
  private local copies with no automatic write-back; see `docs/features/file-manager.md`.
- Route configurable terminal actions through the native shortcut registry.
  Preserve device-local overrides, terminal input, focus and binary split layouts;
  see `docs/features/keyboard-shortcuts.md`.
- Pane swaps keep session identities and transport connections. Animate native
  layout changes without live terminal exit copies or per-frame PTY resizing;
  honor reduced motion and keep divider drags immediate.
- Translate host-owned text through `App.T` / `internal/i18n` and update both
  catalogs. Preserve user text and remote output.
- Use the fixed MyGo custom title bar and keep platform window-control placement
  and reserved areas intact; see `docs/features/title-bar.md`.
- UI style is Auto / Classic / Liquid Glass, independent of light/dark mode.
  On desktop, Auto enables glass only on macOS with native glass support.
  Explicit glass works across desktop platforms. Keep content opaque, preserve
  accessibility fallbacks and cached themes. See `docs/features/macos-liquid-glass.md`.
- On iOS and iPadOS, `internal/iosglass` bridges to UIKit for navigation and
  primary action materials on OS 26 and later. Keep actions and keyboard focus
  in the MyGo tree, and honor Reduce Motion, Reduce Transparency and Increase
  Contrast. See `docs/features/ios.md`.

## Formatted terminal output

NetDog has no installable plugin system. Implement formatted command output in
Go with MyGo native views and respect the device-local setting. Observe bounded
terminal history and keep the original terminal stream, input and focus intact.

## Persistence

- Native state lives in `native/vault.json` under `mygo.PathUserData`.
- Writes are atomic in `internal/store`. Keep backward compatibility when changing
  the versioned schema.
- Vault import accepts the `hosts` array from NetDog and Netcatty exports and
  preserves encrypted `enc:v1:` placeholders until the Go credential layer
  decrypts them.
- Desktop credentials use AES-GCM (`enc:go:v2:`) with a random 32-byte key
  kept in MyGo `Secrets`. Desktop uses `NETDOG_SECRET` or machine/user identity
  to read and migrate old `enc:go:v1:` data. Mobile keeps its existing MyGo
  `Secrets` key. Preserve these formats and never log plaintext secrets.
- Keep SSH private keys sealed in application state and resolve them when the
  transport needs a signer. Keep run-only passphrases out of persisted state.
- Keep imported fields that the UI does not yet show.

## Development and validation

Use the Go version in `go.mod` and the MyGo version pinned there. No npm install,
frontend dev server or JavaScript build step is needed.

```sh
go run -p=1 -tags mygo_nowebview .
```

Run repository checks directly:

```sh
go run -p=1 ./cmd/netdog-maint check-native
go test -p=1 ./...
go test -p=1 -race ./...
go vet -p=1 ./...
gofmt -l .
go build -p=1 -tags mygo_nowebview -o netdog-native .
```

- `gofmt -l .` must produce no output; use `gofmt -w` on changed Go files.
- Use `ui.NewTester` for interactions.
- Snapshot outputs live in `internal/app/testdata/`.
- Domain and store tests are mandatory for state changes.
- Install the MyGo CLI at the version pinned in `go.mod`, then package with
  `go run -p=1 ./cmd/netdog-maint package`. Keep `linux.webview: false` in
  `mygo.json` and build with `mygo_nowebview`.
- Local cross-platform archives, AppImage and Flatpak use
  `go run -p=1 ./cmd/netdog-build`; see `docs/features/local-cross-build.md`.
- Build and package mobile targets from `main` with the same pinned MyGo CLI.
  See `docs/features/android.md` and `docs/features/ios.md` for platform tools.
- Run broad tests and cross builds one command at a time. On machines with a
  RAM-backed temporary directory, set `TMPDIR` and `GOTMPDIR` to a directory on
  disk before invoking Go. Local packaging commands apply their own limits.
- The **Build Desktop Packages** workflow runs only when manually dispatched.
  Run development checks locally and report the validation performed. See
  `docs/features/local-cross-build.md` for workflow and artifact instructions.

## Current documentation

Start with `docs/README.md` and `CONTRIBUTING.md`. Current implementation guides
live in `docs/features/`, as listed in the documentation index. Track platform
limitations and release validation in `docs/features/remaining-native-migration.md`.

Old Electron designs, research, acceptance records, archived skills and unused
web assets have been removed from the working tree. Consult Git history only
when historical behavior matters; do not treat those records as current
architecture, feature guarantees or instructions to restore the previous stack.
See `docs/AGENTS.md` for documentation rules and `public/README.md` for retained
application assets.

## Reporting Issues & PRs

- Issue title: `[Bug]`, `[Feature]` or `[Other]` plus a summary of at least four
  characters.
- Use the templates under `.github/ISSUE_TEMPLATE/`.
- Follow `.github/PULL_REQUEST_TEMPLATE.md`.
- Run all checks before requesting review.

## Review Boundaries

The former Electron CLI/MCP implementation has been removed. The current Go
CLI, MCP stdio adapter and token-protected local bridge are first-party NetDog
integration APIs unless a task explicitly defines a public contract.
