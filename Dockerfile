# syntax=docker/dockerfile:1

# Build stage: toolchain, source, and module cache never reach the runtime.
FROM golang:1.27.2-alpine AS build

WORKDIR /src

# Cache the dependency layer independently of the source.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Static, reproducible, linux/amd64. No cgo, no libc.
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/web ./cmd/web

    # Runtime: one static binary, a non-root user, no shell, no package manager.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/web /web

ENV PORT=8080
EXPOSE 8080

USER nonroot:nonroot
ENTRYPOINT ["/web"]