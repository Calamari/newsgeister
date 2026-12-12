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

To collect articles, run `make fetcher` (or `make fetch-once`) next to it; see `docs/how-to/ingest.md`. `make dev` runs one worker for account mail, billing, discovery and ingest: run `make scoring` next to it for signals, embeddings and summaries (`docs/how-to/scoring.md`, keys `VOYAGE_API_KEY` and `NEWSGEISTER_ANTHROPIC_API_KEY` or `ANTHROPIC_API_KEY`). The admin pages start at http://127.0.0.1:8000/admin (an overview with warnings, and the jobs panel at /admin/jobs: `docs/how-to/admin.md`). They are for signed-in admins: sign up at http://127.0.0.1:8000/register, open the verification email in Mailpit at http://127.0.0.1:8125, then run `laravel users:make-admin <handle>` (see `docs/how-to/accounts.md`).

`make help` lists every target. `make stop` stops the app processes started through make (`dev`, `web`, `worker`, `fetcher`, `scoring`) and then the containers.

## Services and ports

Host ports are set in `.env` (`FORWARD_*_PORT`) and avoid the usual defaults. If you change one, change the matching URL in `.env` too.

| Service | Host port | Notes |
| --- | --- | --- |
| Postgres 17 + pgvector | 5436 | `DATABASE_URL`, user/password `postgres`, database `newsgeister`. `make psql` opens a shell. |
| MinIO S3 API | 9100 | `AWS_ENDPOINT`, bucket `newsgeister` (created by `minio-setup`); `newsgeister-backups` for `make backup` |
| MinIO console | 9101 | http://127.0.0.1:9101, user `newsgeister` / `newsgeister-secret` |
| Mailpit SMTP | 1125 | Receives every email the app sends (`MAIL_MAILER=smtp`, `MAIL_HOST=127.0.0.1`, `MAIL_PORT=1125`, `MAIL_ENCRYPTION=none` in `.env.example`) and delivers nothing onward |
| Mailpit UI | 8125 | http://127.0.0.1:8125: the emails with their headers; `/api/v1/messages` for scripts (`docs/how-to/mail.md`) |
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
| `make worker` / `go run ./cmd/worker` | Queue worker (`queue:work`). Without `--queue` it works every queue, in this order: `mail`, `billing`, `digest`, `discovery`, `reading`, `agent`, `default` (ingest), `enrich-preview`, `images` (article pictures), `enrich`, `summaries`, `labels`, `shadow`. `make worker` and `make dev` also run the agent worker next to it (`go run ./cmd/worker agent`, which is `laravel agent:work`): it works only the `agent` queue and looks for a job every 0.25 s (`--sleep=250ms`), so a reply doesn't wait seconds for a worker to look. Accepts the `queue:work` options, e.g. `--concurrency=4`, `--queue=default,enrich`, `--stop-when-empty`. `worker digest` works only the `digest` queue, with 2 job slots |
| `make fetcher` / `go run ./cmd/fetcher` | Feed fetcher loop; `make fetch-once` (`--once`) polls every due feed once and exits |
| `make scoring` | Two more workers for scoring alone: `enrich-preview,enrich` (signals, embeddings, clusters) and `summaries,shadow`; needs `make laya`. Useful when a backlog of scoring would keep the one worker busy |
| `make score-backfill` | Queues scoring for items without it (`SINCE=7d`, `SCORER=name`); `FAILED=1` re-runs failed enrichments, `ITEM=<id>[,<id>]` runs named failed items again (`docs/how-to/scoring.md`) |
| `make images-backfill` | Queues picture fetches for items without one (`SINCE=7d`; `FAILED=1` also tries failed and skipped ones again), for the `images` queue (`docs/how-to/ingest.md`, "Pictures") |
| `make eval` / `go run ./cmd/eval` | Eval runner (`SCORER=… SPLIT=dev`); see `docs/how-to/eval.md` |

### Queues

| Queue | Jobs | Why it has its own |
| --- | --- | --- |
| `mail` | verification, reset and email-change links, billing receipts | a sign-up must not wait behind ingest |
| `billing` | `billing.SyncPayment` after each Mollie webhook call, `billing.SyncCustomer`, the email sync, the hourly `billing.CheckSubscriptions` | a person who just paid waits on Settings for their plan |
| `digest` | `digest.send`, one morning digest each, and the daily `digest.Prune` | mornings bring a burst of them at the popular times; they must not wait behind ingest (`docs/how-to/digest.md`) |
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
2. `worker --queue=mail,privacy,billing,discovery,reading,agent,default,enrich-preview --concurrency=4`: everything else a person waits for, and ingest; it lists `agent` as a backstop.
3. `worker digest`: the morning digests alone, with 2 job slots, so a big morning doesn't slow the stream for everyone (`docs/how-to/digest.md`, Workers).
4. `worker --queue=enrich-preview,enrich,summaries,labels,shadow` with the concurrency the scoring model allows (Laya: 1 per instance).

Every queue must be in some worker's list: a queue nobody works just fills up.

To check the queue end to end: `go run . queue:ping`, then `go run ./cmd/worker --stop-when-empty` logs `Queue ping received.`

`make build` builds the frontend and all binaries into `bin/`. `make image` builds the production image (`newsgeister:dev`; `docs/how-to/deploy.md`).

`make backup` and `make restore-test` take a real backup of the dev database into MinIO and restore it into a database of their own, with a throwaway age key (`docs/how-to/backups.md`). `go run . app:doctor --env-file=deploy/env.production.example --offline` checks a production configuration without touching anything.

The load check (`go run ./cmd/loadcheck`) seeds a production-sized database and plays people using the site; `docs/planning/results/phase-08b-operations.md` has the commands and the numbers.

## Stopping `make dev`, and a 404 at the app's address

Ctrl+C ends `make dev` within a few seconds. Air sends the web server and the workers SIGINT and kills them after `kill_delay` (4 s, `.air.toml`; keep it under 5 s, after which air stops waiting and exits without the kill); `concurrently` usually ends them sooner. A job cut off this way stays reserved in the `jobs` table and runs again once its reservation lapses (a minute), as after a deploy. Jobs with a single attempt (no `Tries` or `RetryFor`: the scheduled clean-ups and roll-ups, `agent.reply`, `billing.check`) fail instead ("attempted more than its 1 Tries allow") and run again at their next scheduled time or not at all. `make worker` gives running jobs 10 s (`WORKER_STOP_GRACE`) before it kills them. `make dev-stop-check` (Linux, after `make start`) runs `make dev`, cuts off a job with Ctrl+C and checks the time, the processes and the job.

If Ctrl+C hangs after air's `see you again~`, a process of the run is still alive and holds the terminal's output; find it with `ps -eo pid,ppid,etime,args | grep storage/framework` and end it with `kill`.

Before it starts, `make dev` stops with the reason (`scripts/dev-preflight.sh`) when a server or worker of an earlier run is still alive, or something else listens on the web server's port, on `127.0.0.1` or on `::1`: our server listens on `127.0.0.1` only, while a browser tries `localhost` on `::1` first, so another program there answers instead of the app (often with a 404). It also notes an `APP_URL` on another port than `SERVER_PORT`. Open the app at `APP_URL`, not at Vite's `Local:` address (`http://localhost:5173`): that one always answers 404 with a "Laravel Vite" page by design.

## Component library

`make components` builds the frontend, starts the web server and prints the URL of `/dev/components`: every design system component and every one of our own (`resources/js/components/`) with a few variants. The page exists only with `APP_ENV=local`. With `make dev` running, open http://127.0.0.1:8000/dev/components instead; it reloads on changes. Add every new component there. `/dev/mosaic` shows every Mosaic block size in each layout; `make mosaic-check` measures it for holes, reading order and blank space inside tiles (`docs/how-to/stream.md`, "Tiles").

## Checks

- `make test`: Go tests and the frontend type check.
- `make lint`: gofmt, `go vet`, the rule that `internal/` doesn't import Laravel Go, and `npm run check`.
- `make dev-stop-check`: Ctrl+C ends `make dev` within 15 s, leaves no process behind and keeps a cut-off job queued (Linux; needs `make start`).
- CI (`.github/workflows/ci.yml`) runs the same plus a build and start of every binary.
