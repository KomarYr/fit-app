#!/bin/bash
# Apply the database migrations. This is an operator step, not a server task:
# the web binary never runs DDL and never needs schema ownership.
set -euo pipefail

: "${DATABASE_URL:?DATABASE_URL is required}"

GOOSE_VERSION="v3.30.2"

# The goose CLI imports a driver for every supported database unless a build
# tag excludes it. These tags keep Postgres only, so a clean CI run downloads
# tens of megabytes instead of the SQLite/ClickHouse/YDB toolchains too.
GOOSE_TAGS="no_azuresql no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb"

DIR="$(cd "$(dirname "$0")/.." && pwd)/sql/schema"

exec go run -tags "$GOOSE_TAGS" \
    "github.com/pressly/goose/v3/cmd/goose@${GOOSE_VERSION}" \
    -dir "$DIR" \
    postgres "$DATABASE_URL" up
