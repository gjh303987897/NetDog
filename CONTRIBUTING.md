# Contributing to Netcatty

Thank you for contributing to Netcatty, a native Go SSH manager and terminal
workspace built with [MyGo](https://github.com/egoist/mygo).

Please read this guide before submitting issues or pull requests.

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](./CODE_OF_CONDUCT.md).

## Reporting Issues

Issues that do not follow the required format are closed automatically.

- **Title prefix (required):** `[Bug]`, `[Feature]` or `[Other]`, followed by a
  summary of at least four characters.
- **Template (required):** use `.github/ISSUE_TEMPLATE/` and fill every field.
- Questions belong in GitHub Discussions.

## Development Setup

**Prerequisites:** Go 1.27.4+, a C toolchain is not required. Linux needs GTK 3;
the terminal plugin needs glibc 2.28+ and downloads `libghostty-vt` on first use.

```bash
git clone https://github.com/binaricat/Netcatty.git
cd Netcatty
go run -tags mygo_nowebview .
```

## Build, Format and Test

```bash
go run ./cmd/netcatty-maint check-native
go build -tags mygo_nowebview -o netcatty-native .
gofmt -w .
go test ./...
go test -race ./...
go vet ./...
go install github.com/egoist/mygo/cmd/mygo@v0.9.0
go run ./cmd/netcatty-maint package
```

`npm run dev`, `npm run build`, `npm test`, `npm run test:race`, `npm run vet`
and `npm run fmt:check` are optional shortcuts.
`npm run package` calls the same native packaging command. Node.js is optional.
The packaging command enforces `mygo_nowebview`; `mygo.json` sets
`linux.webview: false` to avoid a WebKitGTK runtime dependency.

## Pull Request Process

1. Fork the repository and create a focused branch.
2. Follow the existing Go style and layer boundaries.
3. Add domain/store tests and a `ui.NewTester` view test for behavior changes.
4. Run all checks.
5. Open a PR against `main` using `.github/PULL_REQUEST_TEMPLATE.md`.

## Commit Messages

Use Conventional Commits: `feat:`, `fix:`, `docs:`, `refactor:` or `chore:`.

## Architecture

- `internal/domain`: pure models and logic
- `internal/store`: persistence and import
- `internal/transport`: SSH, SFTP, Telnet, serial and system Mosh/ET clients
- `internal/app`: state, commands and MyGo frames
- `internal/theme`: design tokens
- `internal/maintenance`: native architecture and GitHub event checks

No Electron, React, HTML, Vite or xterm.js. See `AGENTS.md` for native UI rules.

## License

By contributing, you agree that your contributions are licensed under GPL-3.0.
