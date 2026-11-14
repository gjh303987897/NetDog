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

- [ ] Native UI remains Go-only
- [ ] Durable element state is not stored in view models
- [ ] Persistence changes are backward compatible
- [ ] Documentation and snapshots are updated where relevant
