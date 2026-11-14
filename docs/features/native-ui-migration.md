# Native UI migration

Netcatty's Electron/React renderer has been removed. The application is now a
Go native UI built with [MyGo](https://github.com/egoist/mygo).

## Architecture

- `internal/domain/`: pure host, session, settings and vault logic.
- `internal/store/`: persistence, migration and import boundaries.
- `internal/app/`: view state and native frame builders.
- `internal/theme/`: Netcatty design tokens over MyGo's accessible theme.

Built-in surfaces stay native. A webview is reserved for third-party or
exceptional content.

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
4. Versioned atomic state persistence and Netcatty host export import.
5. SFTP upload/download, port-forward runtimes and host-key approval.
6. Machine-bound AES-GCM credential storage.
7. Legacy Electron `enc:v1` decryption and migration.
8. Resumable SFTP queue and directory transfer.
9. Gist sync, OpenAI-compatible agent and process plugins.
10. Deep links, tray, signed updates and MyGo packaging.
11. Telnet, serial, Mosh/ET through system clients, monitoring and plugin tree views.
12. AI streaming/approval and three-way sync conflict handling.
13. Resizable split panes, persisted proportions and invalid-layout fallback.
14. Native-only builds, WebKit-free Linux package dependencies and CI checks.
15. Go issue/comment validation and removal of obsolete release scripts.

Release validation:

1. Test real hosts, serial hardware, weak networks and large SFTP transfers.
2. Verify platform signing, notarization and clean-machine installation.
3. Exercise signed updates and rollback against the real release source.
4. Track limitations and evidence in
   [`remaining-native-migration.md`](remaining-native-migration.md).

## Checks

```sh
go run ./cmd/netcatty-maint check-native
npm run test
npm run test:race
npm run vet
npm run fmt:check
npm run build
go run ./cmd/netcatty-maint package
```

The npm commands are optional aliases for Go commands. Packaging requires the
MyGo CLI and enforces `mygo_nowebview`; `mygo.json` also sets `linux.webview`
to false so Linux installers do not require WebKitGTK.

Snapshots live in `internal/app/testdata/`.
