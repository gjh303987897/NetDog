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
7. Native-only build and CI checks.

Next:

1. Migrate legacy Netcatty `enc:v1` ciphertext.
2. Add SFTP transfer queues, resume and directory transfer.
3. Add sync, AI and plugin surfaces.
4. Move deep links, tray, auto-update and packaging to the MyGo CLI.

## Checks

```sh
npm run test
npm run test:race
npm run vet
npm run fmt:check
npm run build
```

Snapshots live in `internal/app/testdata/`.
