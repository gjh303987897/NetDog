# Netcatty Agents Guide

Netcatty is a native Go desktop SSH manager built with
[MyGo](https://github.com/egoist/mygo). There is no Electron, React, Vite,
xterm.js or HTML shell.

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
- `internal/maintenance`, `cmd/netcatty-maint`: repository checks and Go CI helpers.
- `internal/release`, `cmd/netcatty-build`: local cross-compilation, portable
  archives, AppImage and Flatpak packaging.
- `internal/theme/`: Netcatty design tokens over MyGo's accessible theme.
- `main.go`: process lifecycle, window, menus and state attachment.

Dependencies flow inward: app -> store/domain; domain imports no app code.
View code may read domain models, but transport and persistence stay outside it.

## Native UI rules

- Build frames with `ui.View`. The app must stay native-only; use
  `ui.WebView` only for an exceptional third-party surface.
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

## Persistence

- Native state lives in `native/vault.json` under `mygo.PathUserData`.
- Writes are atomic in `internal/store`. Keep backward compatibility when changing
  the versioned schema.
- Netcatty export import accepts the `hosts` array and preserves encrypted
  `enc:v1:` placeholders until the Go credential layer decrypts them.
- New credentials are encrypted with AES-GCM (`enc:go:v1:`). The key comes from
  `NETCATTY_SECRET` or machine/user identity; never log plaintext secrets.
- Keep imported fields that the UI does not yet show.

## Tests

```sh
npm run test
npm run test:race
npm run vet
npm run fmt:check
```

- Use `ui.NewTester` for interactions.
- Snapshot outputs live in `internal/app/testdata/`.
- Domain and store tests are mandatory for state changes.
- `npm run build` must pass with `mygo_nowebview`.
- Run `go run ./cmd/netcatty-maint check-native` and package with
  `go run ./cmd/netcatty-maint package`. Keep `linux.webview: false` in
  `mygo.json` so native Linux packages do not require WebKitGTK.

## Migration status

The Electron implementation has been removed. The Go app covers the native
shell, vault navigation/import, terminals, SSH/SFTP transfers, forwarding,
encrypted credentials, legacy ciphertext migration, sync, AI, plugins,
deep links, tray, updates and packaging. Track follow-ups in
`docs/features/remaining-native-migration.md`.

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
