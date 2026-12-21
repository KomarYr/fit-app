#!/bin/bash
set -euo pipefail

go mod tidy -diff
sqlc diff
go test -count=1 -cover -race -timeout 120s ./...
gosec ./...
test -z "$(gofmt -l .)"
go vet ./...
staticcheck ./...

# Build the WASM artifact, not every package: the Postgres adapter and its
# driver are server-only and cannot compile for js/wasm. -o /dev/null keeps
# the check from leaving a binary in the repository.
GOOS=js GOARCH=wasm go build -o /dev/null ./cmd/scale-wasm
