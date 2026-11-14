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
11. Telnet, serial, split panes, monitoring and plugin tree views.
12. AI streaming/approval and three-way sync conflict handling.
13. Native-only build and CI checks.

Next:

1. Add Mosh/ET sessions and split-layout persistence.
2. Add sync revision history.
3. Expand plugin permissions, assets and view hosting.
4. Work through [`remaining-native-migration.md`](remaining-native-migration.md).

## Checks

```sh
npm run test
npm run test:race
npm run vet
npm run fmt:check
npm run build
```

Snapshots live in `internal/app/testdata/`.
