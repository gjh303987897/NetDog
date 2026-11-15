# Documentation rules

Netcatty uses Go + MyGo. Follow the repository root `AGENTS.md` for architecture,
commands, UI, persistence and plugin rules.

## Current implementation guides

`docs/README.md` lists the current guides in `docs/features/`. Keep their commands
in Go and align claims with the actual implementation. `go.mod` pins dependencies
and `mygo.json` owns packaging metadata. Do not document npm shortcuts or frontend
build steps as part of the current workflow.

## Historical material

The following material predates the Go + MyGo implementation:

- `archive/`, including the former CLI/MCP skills
- `designs/`, `plans/`, `plugin-platform/`, `research/`, `superpowers/`
- top-level feature/validation reports such as `session-restore.md`,
  `session-logs.md`, `fido2-validation.md` and `react-doctor-triage.md`
- `features/external-mcp-privacy.md`
- screenshots and HTML prototypes illustrating the former interface

These files may refer to removed Electron, React, TypeScript, Node, IPC and
browser code, obsolete scripts or old CI results. They are historical evidence,
not current implementation instructions or proof that a feature exists today.
In particular, “native” in an old report can mean an Electron desktop build.

Preserve historical measurements, dates and source references. Do not mechanically
replace Electron terms or npm commands with Go commands inside past validation
records: that would imply tests ran against different code. When using an old idea,
implement it under the current Go architecture, add a current guide if needed and
verify it independently. New runnable documentation belongs in `features/` and
must be linked from `README.md`.
