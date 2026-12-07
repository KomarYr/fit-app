# fit-app

Body composition tracker: MiScale S400 readings over web Bluetooth/WASM, a body photo evaluation, and a transparent progress score.

## Stage status

Phase 1: scale protocol spine (done).
Phase 2: web skeleton in progress — one binary, one page, then a container.

## Run it

    go run ./cmd/web
    curl -i localhost:3030/healthz

The binary reads `PORT` and `APP_ORIGIN` from the environment and fails fast
on anything invalid. `.env.example` documents the local values; the binary
never loads that file itself.

## Container

    docker build --platform linux/amd64 -t fit-web:dev .
    docker run --rm --read-only -p 8080:8080 \
      -e APP_ORIGIN=http://localhost:8080 fit-web:dev
   curl -i localhost:8080/healthz

The image is `linux/amd64`, runs as non-root on distroless, and listens on
`PORT` (8080 in the image). The binary still reads `PORT` and `APP_ORIGIN`
from the environment and fails fast on anything invalid.