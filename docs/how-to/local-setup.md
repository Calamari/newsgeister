# Local setup

## Requirements

- Docker with Compose and `make`. That is enough for `make start`.
- To run the tests, `make dev` or the other Go and npm targets on your machine as well: Go 1.27+ (an older `go` works too: `go.mod` pins `toolchain go1.27.5`, and with the default `GOTOOLCHAIN=auto` the go command downloads it on first use) and Node.js 22.18+ with npm.
- Optional: the [Laravel CLI](https://laravel.com/go/docs/installation#installing-the-laravel-cli) (`laravel migrate`, `laravel dev`). Without it, use `go run . <command>` or the make targets.

## Start

```shell
make start     # everything in Docker; then open http://localhost:8004
```

`make start` builds and starts the `app` container next to Postgres, MinIO and Mailpit, and returns once the app answers. The container installs the npm packages when `package-lock.json` changed, creates `.env` with an app key on the first run, runs pending migrations, then runs the web server, the queue workers and Vite (`npm run dev`). Your checkout is mounted into it, so Go and frontend changes reload as with `make dev`. The first start takes a few minutes (packages, Go modules, compiling); later ones take seconds. `make logs` follows the output, `make stop` stops everything.

The app is on `APP_PORT` (default 8004) and Vite on `VITE_PORT` (default 5173), both set in `.env`. In the container `APP_URL` is always `http://localhost:APP_PORT`, and the database, MinIO and Laya addresses point at the other containers (`docker-compose.yml`), whatever `.env` says.

Commands run inside the container with `make shell`, for example `go run . db:seed sources` or `go run . users:make-admin <handle>`. With Go on your machine they work from there too (`make seed`, `laravel …`): Postgres is published on port 5436.

Next steps:

- `make seed` loads the seed news feeds. To collect articles, run `make fetcher` (or `make fetch-once`) as well; see `docs/how-to/ingest.md`.
- The worker in the container handles account mail, billing, discovery and ingest. For signals, embeddings and summaries, run `make laya` and `make scoring` (`docs/how-to/scoring.md`, keys `VOYAGE_API_KEY` and `NEWSGEISTER_ANTHROPIC_API_KEY` or `ANTHROPIC_API_KEY`).
- Admin pages (http://localhost:8004/admin/sources) are for signed-in admins: sign up at http://localhost:8004/register, open the verification link the queue worker writes to its log (`make logs`; the `log` mailer), then run `users:make-admin <handle>` (see `docs/how-to/accounts.md`).

`make help` lists every target. `make stop` stops the app processes started through make (`dev`, `web`, `worker`, `fetcher`, `scoring`) and then the containers.

## Without Docker for the app

To run the app on your machine instead (with Go and Node installed):

```shell
make setup     # .env from .env.example with a new APP_KEY, npm packages
make services  # only Postgres + pgvector, MinIO, Mailpit
make migrate
make dev       # web on http://localhost:8004, queue worker, Vite; reloads on changes
```

`make dev` and the `app` container use the same ports, so run one or the other: `docker compose stop app` stops the container.

## Services and ports

Host ports are set in `.env` (`FORWARD_*_PORT`) and avoid the usual defaults. If you change one, change the matching URL in `.env` too.

| Service | Host port | Notes |
| --- | --- | --- |
| App (web server) | 8004 | `APP_PORT`; `make start` (container `app`) or `make dev` |
| Vite dev server | 5173 | `VITE_PORT`; serves the scripts and styles to the pages, not a page of its own |
| Postgres 17 + pgvector | 5436 | `DATABASE_URL`, user/password `postgres`, database `newsgeister`. `make psql` opens a shell. |
| MinIO S3 API | 9100 | `AWS_ENDPOINT`, bucket `newsgeister` (created by `minio-setup`) |
| MinIO console | 9101 | http://127.0.0.1:9101, user `newsgeister` / `newsgeister-secret` |
| Mailpit SMTP | 1125 | Not used yet: Laravel Go has no SMTP mailer, mail goes to the log (`MAIL_MAILER=log`) |
| Mailpit UI | 8125 | http://127.0.0.1:8125 |
| Laya | 8706 | `LAYA_URL`; decision model for the signals (`docs/how-to/scoring.md`); started by `make laya` only |

`make logs` follows the container logs. Data lives in the `newsgeister_postgres`, `newsgeister_minio` and `newsgeister_laya_models` volumes, the app container's npm packages and Go caches in `newsgeister_node_modules` and `newsgeister_cache`; `docker compose down -v` deletes them.

Laya is in the compose profile `laya`: `make start` leaves it out, `make laya` builds and starts it. The first `make laya` builds the image from its upstream repository: it downloads about 1 GB (Python, CPU torch) and takes a few minutes; the image is about 3.1 GB. Laya then downloads its checkpoint (about 680 MB) into its volume before it reports healthy, which is why `make laya` waits up to 20 minutes the first time. Then set `LAYA_HF_OFFLINE=1`. The tests and CI don't need Laya.

## Database

- `make migrate` runs pending migrations; `make migrate-fresh` (or `make db-reset`) drops everything and runs all migrations again.
- Migrations live in `database/migrations/` and are listed in `database/migrations/migrations.go`. Create one with `laravel make:migration <name>` or `go run . make:migration <name>`.
- Tests don't touch the dev database: they create numbered copies next to it (`newsgeister_test_1`, …), so the containers must be running for `make test` (`make start` or `make services`).

## Binaries

All four are thin entries into the same Laravel Go app (`cmd/`), so they read the same `.env`.

| Run | What it does |
| --- | --- |
| `make web` / `go run ./cmd/web` | Serves the app (no reload; run `npm run build` first, or use `make dev`) |
| `make worker` / `go run ./cmd/worker` | Queue worker (`queue:work`). Without `--queue` it works every queue, in this order: `mail`, `billing`, `discovery`, `reading`, `agent`, `default` (ingest), `enrich-preview`, `enrich`, `summaries`, `labels`, `shadow`. `make worker` and `make dev` also run the agent worker next to it (`go run ./cmd/worker agent`, which is `laravel agent:work`): it works only the `agent` queue and looks for a job every 0.25 s (`--sleep=250ms`), so a reply doesn't wait seconds for a worker to look. Accepts the `queue:work` options, e.g. `--concurrency=4`, `--queue=default,enrich`, `--stop-when-empty` |
| `make fetcher` / `go run ./cmd/fetcher` | Feed fetcher loop; `make fetch-once` (`--once`) polls every due feed once and exits |
| `make scoring` | Two more workers for scoring alone: `enrich-preview,enrich` (signals, embeddings, clusters) and `summaries,shadow`; needs `make laya`. Useful when a backlog of scoring would keep the one worker busy |
| `make score-backfill` | Queues scoring for items without it (`SINCE=7d`, `SCORER=name`); `go run . scoring:backfill --failed` re-runs failed enrichments |
| `make eval` / `go run ./cmd/eval` | Eval runner (`SCORER=… SPLIT=dev`); see `docs/how-to/eval.md` |

### Queues

| Queue | Jobs | Why it has its own |
| --- | --- | --- |
| `mail` | verification, reset and email-change links, billing receipts | a sign-up must not wait behind ingest |
| `billing` | `billing.SyncPayment` after each Mollie webhook call, `billing.SyncCustomer`, the email sync, the hourly `billing.CheckSubscriptions` | a person who just paid waits on Settings for their plan |
| `discovery` | "Add a source": discovery and the preview items' fetch | the person waits on the page |
| `reading` | taste update after a vote | the next visit should already use it |
| `agent` | the language model agent's replies | the person waits on the Agent page, which polls |
| `default` | ingest: fetch and extract an article | |
| `enrich-preview` | scoring of preview items | the person waits for the preview |
| `enrich`, `summaries`, `shadow` | scoring, embeddings, summaries and translations, shadow scores | can take hours behind a slow model |
| `labels` | the labelling of each new story (`items.label`, after it is ready) and the 7-day backfill of a label a rule created or an admin turned back on | labelling never holds a story up; a failure is retried and never fails the story |

A worker takes its queues strictly in the order given, so a long scoring backlog never holds up the queues before it, but one busy worker still works one job at a time.

In production run at least two kinds of worker:

1. `worker agent --sleep=250ms --concurrency=4` (`laravel agent:work`): the agent's replies, checked for every 0.25 s. The person waits on the Agent page for each one, and a worker that sleeps the usual seconds between empty checks adds them to every reply.
2. `worker --queue=mail,billing,discovery,reading,agent,default,enrich-preview --concurrency=4`: everything else a person waits for, and ingest; it lists `agent` as a backstop.
3. `worker --queue=enrich-preview,enrich,summaries,labels,shadow` with the concurrency the scoring model allows (Laya: 1 per instance).

Every queue must be in some worker's list: a queue nobody works just fills up.

To check the queue end to end: `go run . queue:ping`, then `go run ./cmd/worker --stop-when-empty` logs `Queue ping received.`

`make build` builds the frontend and all binaries into `bin/`.

## Component library

`make components` builds the frontend, starts the web server and prints the URL of `/dev/components`: every design system component and every one of our own (`resources/js/components/`) with a few variants. The page exists only with `APP_ENV=local`. With `make start` or `make dev` running, open http://localhost:8004/dev/components instead; it reloads on changes. Add every new component there.

## Checks

- `make test`: Go tests and the frontend type check.
- `make lint`: gofmt, `go vet`, the rule that `internal/` doesn't import Laravel Go, and `npm run check`.
- CI (`.github/workflows/ci.yml`) runs the same plus a build and start of every binary.
