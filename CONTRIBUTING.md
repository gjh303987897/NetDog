# Contributing to NetDog

Thank you for contributing to NetDog, a native Go SSH manager and terminal
workspace built with [MyGo](https://github.com/egoist/mygo).

Please read this guide before submitting issues or pull requests.

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](./CODE_OF_CONDUCT.md).

## Reporting Issues

Use the required format so maintainers can review issues consistently.

- **Title prefix (required):** `[Bug]`, `[Feature]` or `[Other]`, followed by a
  summary of at least four characters.
- **Template (required):** use `.github/ISSUE_TEMPLATE/` and fill every field.
- Questions belong in GitHub Discussions.

## Development Setup

**Prerequisites:** Go 1.27.4+, a C toolchain is not required. Linux needs GTK 3;
the terminal plugin needs glibc 2.28+ and downloads `libghostty-vt` on first use.

```bash
git clone https://github.com/gjh303987897/NetDog.git
cd NetDog
go run -p=1 -tags mygo_nowebview .
```

## Build, Format and Test

```bash
go run -p=1 ./cmd/netdog-maint check-native
go build -p=1 -tags mygo_nowebview -o netdog-native .
gofmt -l .
go test -p=1 ./...
go test -p=1 -race ./...
go vet -p=1 ./...
go install -p=1 github.com/egoist/mygo/cmd/mygo@v0.10.0
go run -p=1 ./cmd/netdog-maint package
```

`gofmt -l .` must produce no output; format changed Go files with `gofmt -w`.
Use Go commands directly. Node.js, npm and a frontend build are not part of the
development or packaging workflow. `go.mod` pins the Go and MyGo versions;
`mygo.json` owns application metadata and packaging configuration.
The packaging command enforces `mygo_nowebview`; `mygo.json` sets
`linux.webview: false` to avoid a WebKitGTK runtime dependency.

For Windows/macOS archives and Linux AppImage/Flatpak, run
`go run -p=1 ./cmd/netdog-build`; see [local cross-builds](docs/features/local-cross-build.md).
Run development checks locally. The **Build Desktop Packages** GitHub Actions
workflow can also build desktop packages on demand.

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
- `internal/i18n`: embedded English and Simplified Chinese MyGo catalogs
- `internal/terminaloutput`: bounded parsers for native inline terminal output

Build UI with MyGo `ui.View`. The desktop terminal uses the MyGo
`plugins/terminal` sources under `third_party/mygo-terminal` for row painting. Do not
introduce Electron, React, HTML, Vite, xterm.js or Node package manifests.
Preserve legacy data import and credential migration compatibility.
See `AGENTS.md` for native UI and translation rules, and the
[documentation index](docs/README.md) for current guides and historical records.
Retained application assets are documented in [public/README.md](public/README.md).
Old Electron documents and unused web assets are available only in Git history.

## License

By contributing, you agree that your contributions are licensed under GPL-3.0.
