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
