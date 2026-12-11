# Shortlink

A production-grade, self-hosted URL shortener in Go. One binary serves the public
redirects, a REST API, and a server-rendered HTMX admin dashboard. PostgreSQL stores
links and per-click analytics; migrations are embedded and run automatically.

Built as a reference for what a small production service looks like: strict input
validation, atomic counters, signed sessions, CSRF protection, rate limiting, security
headers, structured logs, health checks, graceful shutdown, tests, and Docker images.

## Features

- **Short links** with cryptographically random Base62 codes or custom aliases.
- **Link controls**: expiry timestamps, maximum click counts, enable/disable, soft delete.
- **Atomic redirects**: a single PostgreSQL CTE increments the counter and records the
  click, so concurrent visits cannot double count or exceed a click limit. Redirects use
  `302 Found` (not `301`) so browsers do not cache them and skip analytics.
- **Analytics**: daily click series, unique visitors (hashed IPs), referrer hosts,
  browsers, devices, and the latest clicks.
- **Admin dashboard** rendered with templ + HTMX. No SPA, no client-side router.
- **REST API** with Bearer auth, strict JSON decoding, pagination, filtering, PATCH
  updates, and machine-readable errors.
- **Security**: password login, HMAC-signed session cookies, per-session CSRF tokens,
  login rate limiting, strict CSP, `SameSite` cookies, constant-time secret comparisons.
- **Operations**: `/healthz`, `/readyz`, JSON logs with request IDs, embedded migrations
  under an advisory lock, and graceful shutdown.

## Stack

| Layer | Choice |
| --- | --- |
| Language | Go 1.26 |
| HTTP | `net/http` (1.22+ method/path routing) |
| Database | PostgreSQL 16, `pgx/v5` + `pgxpool` |
| Templates | `templ` (compiled, type-safe) |
| Interactivity | HTMX 2.0.4 (vendored, Zero-Clause BSD) + small vanilla JS |
| Styling | One handwritten CSS file (light/dark, responsive) |
| Assets | Embedded into the binary with `embed.FS` |

## Quick start

```bash
cp .env.example .env
# edit .env — at minimum change SESSION_SECRET, ADMIN_PASSWORD, BASE_URL

docker compose up --build
```

Open <http://localhost:8080> and sign in with `ADMIN_PASSWORD`.

Compose starts PostgreSQL on host port `5433` (to avoid clashing with a local install)
and the app on `8080`. Migrations run on startup.

> The defaults in `docker-compose.yml` are for local development only. Replace every
> secret before deploying.

## Local development

Requirements: Go 1.26+, Docker, and the `templ` CLI.

```bash
go install github.com/a-h/templ/cmd/templ@v0.3.1118
docker compose up -d db
cp .env.example .env
# DATABASE_URL should point at localhost:5433
make run
```

`make generate` regenerates `*_templ.go`; those files are committed so production builds
do not need the templ CLI.

Run the checks:

```bash
make test          # unit tests
make test-race     # race detector
make vet
make build
```

The PostgreSQL store has integration tests that are skipped unless `TEST_DATABASE_URL`
is set:

```bash
make test-integration
```

## Configuration

All configuration comes from environment variables. Invalid or unsafe values fail at
startup with a clear error.

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `DATABASE_URL` | yes | — | PostgreSQL connection string. |
| `SESSION_SECRET` | yes | — | At least 32 characters. Signs session and CSRF cookies. |
| `ADMIN_PASSWORD` | one of | — | Admin password, minimum 12 characters. |
| `ADMIN_PASSWORD_HASH` | one of | — | Preferred: bcrypt hash. Generated with `make hashpw`. |
| `ADMIN_API_TOKEN` | no | empty | Bearer token for `/api/v1/*`. If unset, the API returns 404. Min 32 chars. |
| `BASE_URL` | no | `http://localhost:<PORT>` | Public origin used to render short URLs and redirects. No trailing slash. |
| `PORT` | no | `8080` | Listen port. |
| `APP_ENV` | no | `production` | `production` or `development` (affects defaults/log format). |
| `COOKIE_SECURE` | no | `true` in production | Set `false` only for local HTTP. |
| `TRUST_PROXY` | no | `false` | Trust `X-Forwarded-For` / `X-Real-IP` from a single reverse proxy that appends the client IP. |
| `AUTO_MIGRATE` | no | `true` | Apply embedded migrations at startup. |
| `SESSION_TTL` | no | `24h` | Admin session lifetime. |
| `SHUTDOWN_TIMEOUT` | no | `15s` | Graceful shutdown budget. |
| `LOG_LEVEL` | no | `info` | `debug`, `info`, `warn`, or `error`. |
| `LOG_FORMAT` | no | `text` in development, `json` otherwise | `text` or `json`. |

### Password hashes

```bash
make hashpw
# or pipe it:
printf '%s' 'a-long-password' | go run ./cmd/hashpw
```

Put the output in `ADMIN_PASSWORD_HASH`. When present it takes precedence over
`ADMIN_PASSWORD`.

## REST API

Authenticate with `Authorization: Bearer $ADMIN_API_TOKEN`.

### Create a link

```bash
curl -X POST http://localhost:8080/api/v1/links \
  -H "Authorization: Bearer $ADMIN_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "target_url": "https://example.org/launch",
    "alias": "launch-2026",
    "title": "Launch page",
    "expires_at": "2026-12-31T23:59:00Z",
    "max_clicks": 5000
  }'
```

```json
{
  "id": 1,
  "code": "launch-2026",
  "short_url": "http://localhost:8080/launch-2026",
  "target_url": "https://example.org/launch",
  "title": "Launch page",
  "click_count": 0,
  "max_clicks": 5000,
  "expires_at": "2026-12-31T23:59:00Z",
  "last_accessed_at": null,
  "is_active": true,
  "status": "active",
  "created_at": "2026-12-10T10:00:00Z",
  "updated_at": "2026-12-10T10:00:00Z"
}
```

### Endpoints

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/v1/links` | Create a link. `target_url` required. `alias`, `title`, `expires_at`, `max_clicks` optional. |
| `GET` | `/api/v1/links` | List links. Query: `q`, `status` (`all`, `active`, `expired`, `exhausted`, `disabled`), `limit` (1–100), `offset`. |
| `GET` | `/api/v1/links/{code}` | Fetch one link. |
| `PATCH` | `/api/v1/links/{code}` | Update provided fields. Send `null` to clear `expires_at` or `max_clicks`. |
| `DELETE` | `/api/v1/links/{code}` | Soft-delete a link (redirects stop immediately). |
| `GET` | `/api/v1/links/{code}/stats?days=30` | Analytics for `7`, `30`, or `90` days. |
| `GET` | `/{code}` | Public redirect (`302`). |

Errors use a consistent shape:

```json
{
  "error": {
    "code": "validation_error",
    "message": "Some fields are invalid.",
    "fields": {
      "alias": "is reserved, choose another alias"
    }
  }
}
```

Status codes: `400` malformed request, `401` bad token, `404` missing link, `409` alias
taken, `422` validation, `429` rate limited, `503` code allocation retry.

## How redirects stay correct

Every visit executes one SQL statement:

```sql
WITH target AS (
    UPDATE links
    SET click_count = click_count + 1, last_accessed_at = now()
    WHERE code = $1
      AND deleted_at IS NULL
      AND is_active
      AND (expires_at IS NULL OR expires_at > now())
      AND (max_clicks IS NULL OR click_count < max_clicks)
    RETURNING id, target_url
), logged AS (
    INSERT INTO clicks (link_id, referer, user_agent, browser, os, is_bot, ip_hash)
    SELECT id, $2, $3, $4, $5, $6, $7 FROM target
)
SELECT target_url FROM target;
```

PostgreSQL serializes concurrent updates to the same row, so a link capped at `N`
clicks can never record `N+1`. The counter and the click event commit together.

## Analytics and privacy

- Raw client IPs are never stored. `ip_hash` is a keyed HMAC-SHA256 truncated to 16
  bytes, using a key derived from `SESSION_SECRET`.
- User agents are truncated to 512 bytes and summarized into coarse browser/device
  dimensions plus a bot flag.
- Referrers are reduced to the host name; empty referrers become `Direct`.
- Every response to a redirect sets `Cache-Control: no-store` so clicks are not skipped
  by browser caching.
- Deleting a link is a soft delete: public redirects stop, but historical click rows are
  retained for audit.

## Project layout

```
.
├── cmd/
│   ├── server/            # main: config, DB, migrations, HTTP server lifecycle
│   └── hashpw/            # bcrypt hash generator
├── internal/
│   ├── analytics/         # UA parsing, referrer normalization, IP hashing
│   ├── auth/              # signed sessions, CSRF tokens, password checks
│   ├── config/            # env parsing + fail-fast validation
│   ├── domain/            # Link model, validation, status rules
│   ├── httpx/             # middleware, logging, JSON helpers, rate limiting
│   ├── migrate/           # embedded SQL migrations + advisory-lock runner
│   ├── shortcode/         # crypto/rand Base62 generation
│   ├── shortener/         # application service (validation, retries, stats ranges)
│   ├── store/             # persistence contract
│   │   └── postgres/      # pgx implementation and SQL
│   ├── templates/         # templ components and view models
│   └── web/               # routes, HTML handlers, REST API
├── web/
│   ├── assets.go          # embed static assets
│   └── static/            # CSS, JS, vendored HTMX, favicon
├── Dockerfile             # multi-stage, distroless runtime
├── docker-compose.yml     # PostgreSQL + app
└── Makefile
```

## Deployment notes

- Run behind a TLS-terminating proxy and set `COOKIE_SECURE=true`,
  `TRUST_PROXY=true`, and the correct `BASE_URL`.
- Apply migrations once per deploy: either keep `AUTO_MIGRATE=true` (safe across replicas
  thanks to the advisory lock) or set it to `false` and run with a dedicated job.
- The app is stateless apart from PostgreSQL. Scale horizontally behind a load balancer;
  sessions are signed cookies, so no sticky sessions are required. Rate limits are
  per-instance and in memory.
- The container runs as a non-root user on a distroless base with a read-only filesystem.
- Alert on `/readyz` failures, HTTP 5xx rate, and redirect latency.
- Click rows grow with traffic. Plan retention (for example, a nightly job that deletes
  `clicks` older than 90 days) if you need to cap storage.

> Passing a bcrypt hash through a shell-sourced `.env` can mangle `$` characters. For
> local development use `ADMIN_PASSWORD`; in production inject `ADMIN_PASSWORD_HASH` from
> your secret manager (or single-quote it and escape `$` as needed).

## Production checklist

- [ ] Strong `SESSION_SECRET`, `ADMIN_PASSWORD_HASH`, and `ADMIN_API_TOKEN`.
- [ ] TLS termination and `COOKIE_SECURE=true`.
- [ ] `TRUST_PROXY=true` only if a trusted proxy sets forwarding headers.
- [ ] Database backups and a retention policy for click events.
- [ ] Restrict `/admin` and `/api` at the edge if the dashboard should not be public.
- [ ] Monitor `/readyz`, error logs, and redirect latency.

## License

MIT
