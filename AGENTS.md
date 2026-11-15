# Netcatty Agents Guide

Netcatty is a native Go desktop SSH manager built with
[MyGo](https://github.com/egoist/mygo). Go modules (`go.mod` / `go.sum`) and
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
- `internal/transport/telnet`, `serial`, `external`: Telnet, serial and Mosh/ET.
- `internal/ai`: OpenAI-compatible chat client.
- `internal/sync`: GitHub Gist transport.
- `internal/plugins`: sandboxed Extism/WASM runtime, package installation and
  trusted local process plugin compatibility.
- `sdk/plugin`, `examples/plugins`, `cmd/netcatty-plugin`: Go WASM guest SDK,
  example and package builder.
- `internal/cli`: token-protected live control client.
- `internal/mcp`: MCP stdio adapter over the native control bridge.
- `internal/maintenance`, `cmd/netcatty-maint`: local repository checks and helpers.
- `internal/release`, `cmd/netcatty-build`: local cross-compilation, portable
  archives, AppImage and Flatpak packaging.
- `internal/theme/`: Netcatty design tokens over MyGo's accessible theme.
- `internal/i18n/`: embedded English and Simplified Chinese MyGo catalogs.
- `main.go`: process lifecycle, window, menus and state attachment.

Dependencies flow inward: app -> store/domain; domain imports no app code.
View code may read domain models, but transport and persistence stay outside it.

## Native UI rules

- Build frames with `ui.View`. Built-in and plugin views must stay native;
  do not use `ui.WebView`, HTML, DOM or browser-rendered controls.
- Never keep `ui.Element` values in app state. Store durable identity in the model,
  `ui.Handle` or `ui.ListState`.
- Use `plugins/terminal` for terminal panes. Do not reintroduce xterm.js.
- Marshal background changes through `mygo.RunOnMain`, `Window.Update` or
  `Window.Invalidate`.
- Cache theme identities; rebuilding a `ui.Theme` every frame forces terminals to
  reapply colors.
- Release terminals on tab close and window close.
- Plugin views use the host's declarative native UI protocol. Community packages
  must use WASM; never execute a downloaded manifest's process command.
- WASM plugin grants are host-owned. Installation never enables or grants
  permissions; do not expose vault credentials, directories or network by default.
- Translate host-owned text through `App.T` / `internal/i18n` and update both
  catalogs. Preserve user text, remote output and plugin-provided content.
- Use the fixed MyGo custom title bar and keep platform window-control placement
  and reserved areas intact; see `docs/features/title-bar.md`.

## Persistence

- Native state lives in `native/vault.json` under `mygo.PathUserData`.
- Writes are atomic in `internal/store`. Keep backward compatibility when changing
  the versioned schema.
- Netcatty export import accepts the `hosts` array and preserves encrypted
  `enc:v1:` placeholders until the Go credential layer decrypts them.
- New credentials are encrypted with AES-GCM (`enc:go:v1:`). The key comes from
  `NETCATTY_SECRET` or machine/user identity; never log plaintext secrets.
- Keep imported fields that the UI does not yet show.

## Development and validation

Use the Go version in `go.mod` and the MyGo version pinned there. No npm install,
frontend dev server or JavaScript build step is needed.

```sh
go run -tags mygo_nowebview .
```

Run repository checks directly:

```sh
go run ./cmd/netcatty-maint check-native
go test ./...
go test -race ./...
go vet ./...
gofmt -l .
go build -tags mygo_nowebview -o netcatty-native .
```

- `gofmt -l .` must produce no output; use `gofmt -w` on changed Go files.
- Use `ui.NewTester` for interactions.
- Snapshot outputs live in `internal/app/testdata/`.
- Domain and store tests are mandatory for state changes.
- Install the MyGo CLI at the version pinned in `go.mod`, then package with
  `go run ./cmd/netcatty-maint package`. Keep `linux.webview: false` in
  `mygo.json` and build with `mygo_nowebview`.
- Local cross-platform archives, AppImage and Flatpak use
  `go run ./cmd/netcatty-build`; see `docs/features/local-cross-build.md`.
- GitHub Actions workflows have been removed. Do not assume automated checks or
  releases exist; run local checks and report the actual validation performed.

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
CLI, MCP stdio adapter and token-protected local bridge are first-party Netcatty
integration APIs unless a task explicitly defines a public contract.
