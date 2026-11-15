## Summary

<!-- Describe the change and why it is needed. -->

## Type of Change

- [ ] Bug fix
- [ ] New feature
- [ ] Refactor
- [ ] Documentation
- [ ] Build / CI

## Changes Made

<!-- List the key changes. -->

## Testing

- [ ] `go run ./cmd/netcatty-maint check-native`
- [ ] `go test ./...`
- [ ] `go test -race ./...`
- [ ] `go vet ./...`
- [ ] `gofmt -l .` is empty
- [ ] `go build -tags mygo_nowebview .`
- [ ] `go run ./cmd/netcatty-maint package`

## Checklist

- [ ] UI uses Go + MyGo native controls and `plugins/terminal`
- [ ] No Node/npm, JavaScript frontend or WebView dependency is introduced
- [ ] Durable element state is not stored in view models
- [ ] Persistence changes are backward compatible
- [ ] Documentation and snapshots are updated where relevant
- [ ] Host-owned UI text is included in both English and Simplified Chinese catalogs
