#!/bin/bash
# Build the browser Wasm and copy the matching wasm_exec.js into web/static.
# Both files are generated and gitignored; the web binary embeds whatever is
# there when `go build ./cmd/web` runs.
set -euo pipefail

cd "$(dirname "$0")/.."

GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" \
    -o web/static/s400.wasm ./cmd/scale-wasm

# wasm_exec.js is version-locked to the Go toolchain that built the wasm.
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/static/wasm_exec.js
