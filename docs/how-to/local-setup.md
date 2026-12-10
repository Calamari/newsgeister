# Local setup

## Requirements

- Go 1.27+. An older `go` works too: `go.mod` pins `toolchain go1.27.5`, and with the default `GOTOOLCHAIN=auto` the go command downloads it on first use.
- Node.js 22.18+ and npm.
- Docker with Compose.
- Optional: the [Laravel CLI](https://laravel.com/go/docs/installation#installing-the-laravel-cli) (`laravel migrate`, `laravel dev`). Without it, use `go run . <command>` or the make targets.

## First run

```shell
make setup     # .env from .env.example with a new APP_KEY, npm packages
make start     # Postgres + pgvector, MinIO, Mailpit
make migrate
make seed      # the seed news feeds
make dev       # web on http://127.0.0.1:8000, queue worker, Vite; reloads on changes
```

To collect articles, run `make fetcher` (or `make fetch-once`) next to it; see `docs/how-to/ingest.md`. The admin pages are at http://127.0.0.1:8000/admin/sources. They answer 404 until you set `ADMIN_USER` and `ADMIN_PASSWORD` in `.env` to credentials of your own (they are empty in `.env.example` on purpose); then the browser asks for them.

`make help` lists every target. `make stop` stops the app processes started through make (`dev`, `web`, `worker`, `fetcher`, `scoring`) and then the containers.

## Services and ports

Host ports are set in `.env` (`FORWARD_*_PORT`) and avoid the usual defaults. If you change one, change the matching URL in `.env` too.

| Service | Host port | Notes |
| --- | --- | --- |
| Postgres 17 + pgvector | 5436 | `DATABASE_URL`, user/password `postgres`, database `newsgeister`. `make psql` opens a shell. |
| MinIO S3 API | 9100 | `AWS_ENDPOINT`, bucket `newsgeister` (created by `minio-setup`) |
| MinIO console | 9101 | http://127.0.0.1:9101, user `newsgeister` / `newsgeister-secret` |
| Mailpit SMTP | 1125 | Not used yet: Laravel Go has no SMTP mailer, mail goes to the log (`MAIL_MAILER=log`) |
| Mailpit UI | 8125 | http://127.0.0.1:8125 |

`make logs` follows the container logs. Data lives in the `newsgeister_postgres` and `newsgeister_minio` volumes; `docker compose down -v` deletes them.

## Database

- `make migrate` runs pending migrations; `make migrate-fresh` (or `make db-reset`) drops everything and runs all migrations again.
- Migrations live in `database/migrations/` and are listed in `database/migrations/migrations.go`. Create one with `laravel make:migration <name>` or `go run . make:migration <name>`.
- Tests don't touch the dev database: they create numbered copies next to it (`newsgeister_test_1`, …), so the containers must be running for `make test`.

## Binaries

All four are thin entries into the same Laravel Go app (`cmd/`), so they read the same `.env`.

| Run | What it does |
| --- | --- |
| `make web` / `go run ./cmd/web` | Serves the app (no reload; run `npm run build` first, or use `make dev`) |
| `make worker` / `go run ./cmd/worker` | Queue worker (`queue:work`); accepts its options, e.g. `--concurrency=4`, `--stop-when-empty` |
| `make fetcher` / `go run ./cmd/fetcher` | Feed fetcher loop; `make fetch-once` (`--once`) polls every due feed once and exits |
| `make scoring` | Phase 0: starts the worker (enrichment arrives as queue jobs in phase 2) |
| `make eval` / `go run ./cmd/eval` | Eval runner; stub until phase 2 |

To check the queue end to end: `go run . queue:ping`, then `go run ./cmd/worker --stop-when-empty` logs `Queue ping received.`

`make build` builds the frontend and all binaries into `bin/`.

## Component library

`make components` builds the frontend, starts the web server and prints the URL of `/dev/components`: every design system component and every one of our own (`resources/js/components/`) with a few variants. The page exists only with `APP_ENV=local`. With `make dev` running, open http://127.0.0.1:8000/dev/components instead; it reloads on changes. Add every new component there.

## Checks

- `make test`: Go tests and the frontend type check.
- `make lint`: gofmt, `go vet`, the rule that `internal/` doesn't import Laravel Go, and `npm run check`.
- CI (`.github/workflows/ci.yml`) runs the same plus a build and start of every binary.
