# Documentation rules

Netcatty uses Go + MyGo. Follow the repository root `AGENTS.md` for architecture,
commands, UI, persistence and plugin rules.

## Current implementation guides

`docs/README.md` lists the current guides in `docs/features/`. Keep their commands
in Go and align claims with the actual implementation. `go.mod` pins dependencies
and `mygo.json` owns packaging metadata. Do not document npm shortcuts or frontend
build steps as part of the current workflow.

## Plugin documentation

All Netcatty plugins MUST run as WASM, including existing and future bundled,
first-party, community and manually deployed local plugins. Document this as an
architecture requirement. Do not describe trusted, local or default plugins as
exceptions, or recommend native/process execution as a fallback.

Keep plugin guides aligned with `../AGENTS.md` and `features/wasm-plugins.md`.
Distinguish bundled distribution and host-owned startup/grant policy from the
shared WASM execution model. Preserve the native UI protocol and sandbox boundary
when documenting future plugin capabilities.

## Historical material

The former Electron designs, research, plugin-platform acceptance records,
archived skills, screenshots and HTML prototypes have been removed from this
working tree. Git history retains the previous material.

When consulting history, its removed code paths, npm commands, plugin APIs and
CI results are not current implementation instructions or proof that a feature
exists today. In particular, “native” in an old report can mean an Electron
desktop build. Do not mechanically replace stack names in past validation results
or copy them into a current guide as new evidence.

Implement old ideas under the Go architecture and verify them independently.
New runnable documentation belongs in `features/` and must be linked from
`README.md`. Include only screenshots of the current MyGo implementation;
native view test snapshots belong in `internal/app/testdata/`.
