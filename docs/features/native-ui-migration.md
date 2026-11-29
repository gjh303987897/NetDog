# Native UI migration

NetDog's Electron/React renderer has been removed. The application is now a
Go native UI built with [MyGo](https://github.com/egoist/mygo).

## Architecture

- `internal/domain/`: pure host, session, settings and vault logic.
- `internal/store/`: persistence, migration and import boundaries.
- `internal/app/`: view state and native frame builders.
- `internal/theme/`: NetDog design tokens over MyGo's accessible theme.

Built-in and plugin surfaces use MyGo native controls. There is no WebView or
HTML shell. Go modules and `mygo.json` define dependencies and packaging;
Node.js, npm and JavaScript build steps are not part of the toolchain.

## Rendering rules

- Build from app state; never keep `ui.Element` values in app state.
- Keep persistent row, focus and scroll state in `ui.ListState`, `ui.Handle` or
  the owning model.
- Use `terminal.View` with `plugins/terminal`; xterm.js is gone.
- Use `ui.NewTester` for behavior and `Tester.Image` snapshots for visual checks.
- Marshal background changes with `Window.Update` or `mygo.RunOnMain`.

## Status

Done:

1. Native shell, palette, vault navigation, host search and local terminal.
2. Host CRUD, settings, keychain/snippet/known-host/forward metadata.
3. SSH PTY transport, SFTP browsing and terminal.Conn integration.
4. Versioned atomic state persistence and NetDog host export import.
5. SFTP upload/download, port-forward runtimes and host-key approval.
6. Machine-bound AES-GCM credential storage.
7. Legacy Electron `enc:v1` decryption and migration.
8. Resumable SFTP queue and directory transfer.
9. Gist sync, MCP over the local bridge and WASM plugins, including bundled defaults.
10. Deep links, tray, signed updates and MyGo packaging.
11. Telnet, serial, Mosh/ET through system clients, monitoring and plugin tree views.
12. Three-way sync conflict handling.
13. Resizable split panes, persisted proportions and invalid-layout fallback.
14. Native-only builds, WebKit-free Linux package dependencies and local checks.
15. Go issue/comment validation and removal of obsolete release scripts.
16. Sandboxed WASM plugin packages with host-rendered native panels.
17. Fixed custom title bar with platform-specific window controls.
18. Embedded English and Simplified Chinese MyGo catalogs and language settings.

Release validation:

1. Test real hosts, serial hardware, weak networks and large SFTP transfers.
2. Verify platform signing, notarization and clean-machine installation.
3. Exercise signed updates and rollback against the real release source.
4. Track limitations and evidence in
   [`remaining-native-migration.md`](remaining-native-migration.md).

## Checks

```sh
go run ./cmd/netdog-maint check-native
go test ./...
go test -race ./...
go vet ./...
gofmt -l .
go build -tags mygo_nowebview -o netdog-native .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netdog-maint package
```

`gofmt -l .` must produce no output. Packaging requires the pinned MyGo CLI and
enforces `mygo_nowebview`; `mygo.json` also sets `linux.webview`
to false so Linux installers do not require WebKitGTK.

Run checks locally. The **Build Desktop Packages** workflow is available for
[manual desktop builds](local-cross-build.md#在-github-actions-手动构建).
See the [documentation index](../README.md) for current guides and the boundary
between current implementation and historical Electron designs.

Snapshots live in `internal/app/testdata/`.
