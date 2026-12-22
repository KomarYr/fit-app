# fit-app

Body composition tracker: MiScale S400 readings over web Bluetooth/WASM, a body photo evaluation, and a transparent progress score.

## Database

The binary requires `DATABASE_URL` and exits before listening when it is
missing or malformed. Start a Postgres you can reach (Docker or a system
install), then apply the migrations:

    docker run -d --name fit-db -p 5432:5432 \
      -e POSTGRES_USER=fit -e POSTGRES_PASSWORD=fit -e POSTGRES_DB=fit \
      postgres:17-alpine

    export DATABASE_URL='postgres://fit:fit@localhost:5432/fit?sslmode=disable'
    ./scripts/migrate.sh

Migrations are an operator step. The web binary never runs DDL, and
`scripts/migrate.sh` runs a pinned goose version.

## Run it

    ./scripts/build-web-assets.sh
    go run ./cmd/web
    curl -i localhost:3030/healthz
    curl -i localhost:3030/readyz

The binary reads `PORT`, `APP_ORIGIN`, and `DATABASE_URL` from the environment
and fails fast on anything invalid. `.env.example` documents the local values;
the binary never loads that file itself. `/healthz` says the process is alive;
`/readyz` also proves the database answers, and returns 503 when it does not.

`build-web-assets.sh` generates `web/static/s400.wasm` and copies the matching
`wasm_exec.js` from your Go toolchain; both are gitignored and embedded into the
web binary at build time. The Dockerfile does the same inside the image build.
Open `/` for the dashboard, `/checkin` in Chrome over HTTPS (Compose/Caddy)
to connect the S400 and save a reading, and `/settings` to set the profile
(sex, birth date, height, goal) that new estimates use. `/settings` must be
saved before a reading gets a non-NULL composition estimate.

## Container

    docker build --platform linux/amd64 -t fit-web:dev .
    docker run --rm --read-only -p 8080:8080 \
      -e APP_ORIGIN=http://localhost:8080 \
      -e DATABASE_URL='postgres://fit:fit@host.docker.internal:5432/fit?sslmode=disable' \
      fit-web:dev
    curl -i localhost:8080/healthz
    curl -i localhost:8080/readyz

On Linux, add `--add-host=host.docker.internal:host-gateway` so the container
can reach a database on the host. The image is `linux/amd64`, runs as non-root
on distroless, and listens on `PORT` (8080 in the image). It contains no
migrations: run `./scripts/migrate.sh` against the same database first.

## Compose: one command

The recommended local path: one command starts the entire stack with Postgres,
migrations, the web service, and Caddy as a reverse proxy.

    # First time: copy the template, set a password and ACME_EMAIL
    cp .env.example .env

    # Start the stack: db, migrations, web, and Caddy
    docker compose up

    # In another terminal: verify the stack is ready
    curl -k https://localhost/healthz
    curl -k https://localhost/readyz

    # Stop the stack (volumes persist)
    docker compose down

    # View logs
    docker compose logs web
    docker compose logs caddy

    # Destroy everything and start fresh
    docker compose down -v

The `-k` flag ignores Caddy's self-signed TLS certificate (expected on
localhost). The browser will show a warning the first time; that is normal for
a local internal CA.

`ACME_EMAIL` is required by Compose even for localhost. Caddy's local CA ignores
it; a real domain needs a mailbox you read.

## Real domain

`FIT_DOMAIN` names the public site. With a real domain, Caddy gets a Let's
Encrypt certificate on first start, instead of its local CA. You need:

- a DNS `A` record for `FIT_DOMAIN` pointing at the server's public IPv4 address;
- inbound TCP 80 and 443 open (port 80 answers the HTTP-01 challenge);
- `ACME_EMAIL` set to a mailbox you read.

In `.env` on the server:

    FIT_DOMAIN=fit.example.org
    ACME_EMAIL=you@example.org
    # First run only: staging issues untrusted certificates without
    # production rate limits. Remove this line to use production.
    ACME_CA=https://acme-staging-v02.api.letsencrypt.org/directory

Then start the stack and check it from outside the server:

    docker compose up -d
    curl -sI http://fit.example.org | head -1
    curl -s https://fit.example.org/readyz

Port 80 redirects to HTTPS. Staging certificates are not trusted by browsers,
so `curl` needs `-k` until you switch to production.

## Deploy on a VPS

The server needs Docker Engine with the Compose plugin, an `A` record for
`FIT_DOMAIN` pointing at its public IPv4 address, and inbound TCP 22, 80, and
443. Keep `.env` on the server only (`chmod 600 .env`). Use a hex
`POSTGRES_PASSWORD` (`openssl rand -hex 24`): it is interpolated into the
database URL in `compose.yaml`, and hex needs no URL escaping.

    git clone https://github.com/KomarYr/fit-app.git
    cd fit-app
    cp .env.example .env
    chmod 600 .env
    # edit .env: FIT_DOMAIN, ACME_EMAIL, POSTGRES_PASSWORD, and first-run ACME_CA
    docker compose up -d --build
    docker compose ps
    docker compose logs migrate
    docker compose logs caddy

Verify from another machine (drop `-k` after switching from staging to
production; see "Real domain" above):

    curl -sI http://fit.example.org | head -1
    curl -sk https://fit.example.org/readyz

To update an existing checkout:

    git pull --ff-only
    docker compose up -d --build

`db`, `web`, and `caddy` use `restart: unless-stopped`, so they come back
after a host reboot or crash; `migrate` stays a one-shot job. Their container
logs use the `json-file` driver, capped at 10 MB x 3 files per service.
