// Package web holds the files the HTTP server serves: HTML templates and
// static assets. Keeping them in a package lets the binary embed them with
// //go:embed, so the distroless image needs no files next to it.
package web

import "embed"

// Files is the embedded web tree: templates/ and static/.
//
// static/s400.wasm and static/wasm_exec.js are generated before the web binary
// is built (scripts/build-web-assets.sh for local builds, the Dockerfile for
// the image). A plain `go test ./...` compiles without them; the server simply
// cannot serve the scale until they are built.
//
//go:embed templates static
var Files embed.FS
