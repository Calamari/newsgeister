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
make laya      # only for scoring: the Laya decision server (the first start builds it: see below)
make migrate
make seed      # the seed news feeds
make dev       # web on http://127.0.0.1:8000, queue worker, Vite; reloads on changes
```

To collect articles, run `make fetcher` (or `make fetch-once`) next to it; see `docs/how-to/ingest.md`. `make dev` runs one worker for account mail, discovery and ingest: run `make scoring` next to it for signals, embeddings and summaries (`docs/how-to/scoring.md`, keys `VOYAGE_API_KEY` and `ANTHROPIC_API_KEY`). The admin pages are at http://127.0.0.1:8000/admin/sources. They are for signed-in admins: sign up at http://127.0.0.1:8000/register, open the verification link that the queue worker writes to its log (`log` mailer), then run `laravel users:make-admin <handle>` (see `docs/how-to/accounts.md`).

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
| Laya | 8706 | `LAYA_URL`; decision model for the signals (`docs/how-to/scoring.md`); started by `make laya` only |

`make logs` follows the container logs. Data lives in the `newsgeister_postgres`, `newsgeister_minio` and `newsgeister_laya_models` volumes; `docker compose down -v` deletes them.

Laya is in the compose profile `laya`: `make start` leaves it out, `make laya` builds and starts it. The first `make laya` builds the image from its upstream repository: it downloads about 1 GB (Python, CPU torch) and takes a few minutes; the image is about 3.1 GB. Laya then downloads its checkpoint (about 680 MB) into its volume before it reports healthy, which is why `make laya` waits up to 20 minutes the first time. Then set `LAYA_HF_OFFLINE=1`. The tests and CI don't need Laya.

## Database

- `make migrate` runs pending migrations; `make migrate-fresh` (or `make db-reset`) drops everything and runs all migrations again.
- Migrations live in `database/migrations/` and are listed in `database/migrations/migrations.go`. Create one with `laravel make:migration <name>` or `go run . make:migration <name>`.
- Tests don't touch the dev database: they create numbered copies next to it (`newsgeister_test_1`, …), so the containers must be running for `make test`.

## Binaries

All four are thin entries into the same Laravel Go app (`cmd/`), so they read the same `.env`.

| Run | What it does |
| --- | --- |
| `make web` / `go run ./cmd/web` | Serves the app (no reload; run `npm run build` first, or use `make dev`) |
| `make worker` / `go run ./cmd/worker` | Queue worker (`queue:work`). Without `--queue` it works every queue, in this order: `mail`, `discovery`, `reading`, `agent`, `default` (ingest), `enrich-preview`, `enrich`, `summaries`, `labels`, `shadow`. `make dev` runs the same worker. Accepts the `queue:work` options, e.g. `--concurrency=4`, `--queue=default,enrich`, `--stop-when-empty` |
| `make fetcher` / `go run ./cmd/fetcher` | Feed fetcher loop; `make fetch-once` (`--once`) polls every due feed once and exits |
| `make scoring` | Two more workers for scoring alone: `enrich-preview,enrich` (signals, embeddings, clusters) and `summaries,shadow`; needs `make laya`. Useful when a backlog of scoring would keep the one worker busy |
| `make score-backfill` | Queues scoring for items without it (`SINCE=7d`, `SCORER=name`); `go run . scoring:backfill --failed` re-runs failed enrichments |
| `make eval` / `go run ./cmd/eval` | Eval runner (`SCORER=… SPLIT=dev`); see `docs/how-to/eval.md` |

### Queues

| Queue | Jobs | Why it has its own |
| --- | --- | --- |
| `mail` | verification, reset and email-change links | a sign-up must not wait behind ingest |
| `discovery` | "Add a source": discovery and the preview items' fetch | the person waits on the page |
| `reading` | taste update after a vote | the next visit should already use it |
| `agent` | the language model agent's replies | the person waits on the Agent page, which polls |
| `default` | ingest: fetch and extract an article | |
| `enrich-preview` | scoring of preview items | the person waits for the preview |
| `enrich`, `summaries`, `shadow` | scoring, embeddings, summaries and translations, shadow scores | can take hours behind a slow model |
| `labels` | the 7-day backfill of a label a rule created | new stories are labelled in enrichment first |

A worker takes its queues strictly in the order given, so a long scoring backlog never holds up the queues before it, but one busy worker still works one job at a time.

In production run at least two kinds of worker:

1. `worker --queue=mail,discovery,reading,agent,default,enrich-preview --concurrency=4`: everything a person waits for, and ingest.
2. `worker --queue=enrich-preview,enrich,summaries,labels,shadow` with the concurrency the scoring model allows (Laya: 1 per instance).

Every queue must be in some worker's list: a queue nobody works just fills up.

To check the queue end to end: `go run . queue:ping`, then `go run ./cmd/worker --stop-when-empty` logs `Queue ping received.`

`make build` builds the frontend and all binaries into `bin/`.

## Component library

`make components` builds the frontend, starts the web server and prints the URL of `/dev/components`: every design system component and every one of our own (`resources/js/components/`) with a few variants. The page exists only with `APP_ENV=local`. With `make dev` running, open http://127.0.0.1:8000/dev/components instead; it reloads on changes. Add every new component there.

## Checks

- `make test`: Go tests and the frontend type check.
- `make lint`: gofmt, `go vet`, the rule that `internal/` doesn't import Laravel Go, and `npm run check`.
- CI (`.github/workflows/ci.yml`) runs the same plus a build and start of every binary.
