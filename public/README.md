# Application assets

The Go + MyGo application retains these assets:

| File | Use |
| --- | --- |
| `icon.png` | Application icon configured by `mygo.json`, used by MyGo packaging and the READMEs |
| `icon.svg` | Editable source for the application icon |
| `tray-icon.png` | Tray icon embedded by `main.go` |
| `tray-icon.svg` | Editable source for the tray icon |

Native UI icons are defined as SVGs in `internal/app/icons.go`. Text rendering
and terminal fonts are managed by MyGo and `plugins/terminal`; the old frontend's
font files are not used.

Unused Electron icon libraries, icon variants, web fonts, import illustrations
and their accompanying third-party notices were removed together. Consult Git
history if their original assets or license notices are needed. New assets must
have a current runtime, packaging or documentation reference.
