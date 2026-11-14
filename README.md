<p align="center">
  <img src="public/icon.png" alt="Netcatty" width="128" height="128">
</p>

<h1 align="center">Netcatty</h1>

<p align="center">
  A native Go SSH manager and terminal workspace, built with
  <a href="https://github.com/egoist/mygo">MyGo</a>.
</p>

---

Netcatty is being rebuilt as a native Go desktop application. The Electron and
React renderer has been removed; windows are drawn by MyGo on the GPU and remote
terminal sessions use Ghostty's terminal engine through `plugins/terminal`.

## Current native support

- native window, menus, vault navigation and host search
- local terminal tabs with Ghostty, title updates and clean shutdown
- SSH PTY sessions with password, private key or SSH agent authentication
- native SFTP directory browsing and file preview
- SFTP upload/download with overwrite confirmation
- real local port-forward tunnels over SSH
- host-key approval prompts and a dedicated known_hosts file
- credentials encrypted at rest with AES-GCM
- versioned JSON state with atomic writes
- Netcatty vault export import
- host create/edit/delete plus keychain, snippets, known hosts, forwards and settings
- light and dark Netcatty themes
- accessibility and view tests through `ui.NewTester`

Transfer queues/resume, legacy Netcatty ciphertext migration, sync, AI and
plugins are the remaining migration work. See
[`docs/features/native-ui-migration.md`](docs/features/native-ui-migration.md).

## Requirements

- Go 1.27.4 or newer
- macOS 13+, Windows 10 1809+, or Linux with GTK 3 and glibc 2.28+
- x64 or arm64

The terminal plugin downloads `libghostty-vt` once during development. Packaged
builds must bundle it through the MyGo CLI.

## Development

```sh
go run .
```

Open a local terminal from the toolbar or with `CmdOrCtrl+N`.

Import an existing Netcatty vault export:

```sh
go run . -import /path/to/netcatty-export.json
```

State is written to `vault.json` under the MyGo user-data directory. Credentials
are encrypted for this machine, and the key follows `NETCATTY_SECRET` when set.

## Build

```sh
go build -tags mygo_nowebview -o netcatty-native .
```

The `mygo_nowebview` tag keeps WebView2 out of the Windows binary.

The equivalent npm shortcuts are `npm run dev`, `npm run build`, `npm test`,
`npm run test:race`, `npm run vet` and `npm run fmt:check`.

## Test

```sh
go test ./...
go test -race ./...
go vet ./...
```

Native views are tested without a window. Visual snapshots live in
`internal/app/testdata/`.

## Architecture

- `internal/domain`: pure models and logic
- `internal/store`: persistence and import
- `internal/app`: state, commands and native frames
- `internal/theme`: Netcatty design tokens

See [`AGENTS.md`](AGENTS.md) for contribution rules.

## License

GPL-3.0-or-later.
