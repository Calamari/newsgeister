# Phase 7a – Admin overview, jobs panel, pluggable mailers: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-07a-admin-mail.md`. How-tos: `docs/how-to/mail.md` (new) and `docs/how-to/admin.md` (new). Troubleshooting: "I don't see the email (Mailpit stays empty)", "The app stops at startup with `config: MAIL_…`", "`/admin` answers 404", and the three new `/admin` sections in `docs/troubleshooting.md`. `docs/how-to/local-setup.md`, `accounts.md`, `digest.md`, `social.md`, `.env.example` and architecture §9 and §10 are updated.

**No real email was sent.** Locally all mail went to Mailpit; the tests use an in-process fake SMTP server (`internal/smtpfake`) and an `httptest` stand-in for eusend's API. The eusend driver was written from eusend's published documentation and has not sent through eusend itself.

## What was built

- **Build tool update.** `vite-plus` 1.10.0 and its core (`vite` alias and override) `@voidzero-dev/vite-plus-core@8.4.2000`. The lock file was regenerated (the update in place failed with an ERESOLVE vitest peer conflict); the other changes are patch and minor bumps inside the existing ranges. `npm ci` from a clean state now prints only `added 130 packages in 5s`: no deprecation warnings.
- **Pluggable mailers** (`mailers/`, one file per driver):
  - `mailers.go`: the registry. Laravel Go's `log`, `resend`, `ses` and `failover`, plus ours, `smtp` and `eusend`. `Register` builds ours at boot. The settings of the mailer in use, and of each mailer `failover` tries (`MAIL_FAILOVER`, default `resend,ses`), are checked and stop the boot with a `config: …` message. An unused mailer with no or bad settings is registered as "isn't set up" and fails (permanently) only when something sends through it by name. So CI with `MAIL_MAILER=log` (the framework default when unset) needs no SMTP setting.
  - `smtp.go` (`net/smtp`):
    - `MAIL_ENCRYPTION` is `tls`, `starttls` (default) or `none`. STARTTLS is required when asked for. The certificate is always verified (TLS 1.2+); only tests pass their own CA.
    - AUTH PLAIN, else LOGIN. Never over plain text, except to loopback.
    - IDN domains are sent as punycode in the envelope.
    - There is a timeout, and cancelling the context closes the connection.
    - 5xx answers are permanent (the queue fails the job at once); anything else is retried.
    - Server answers are redacted with `RedactAddresses`.
    - Production refuses `none`, loopback hosts and Mailpit's ports.
  - `eusend.go`:
    - Sends `POST https://api.eusend.dev/emails` with a Bearer key (`MAIL_EUSEND_KEY`).
    - The email's ID goes as `Idempotency-Key`.
    - Tracking is off. Tags are `[{name,value}]`; attachments are base64 or a path.
    - Refusals are `mail.RejectedError`: permanent for 4xx other than 408, 409 and 429.
    - Errors are redacted. Production refuses `eu_test_` keys.
  - `digest:preview` (`make digest-preview`) sends to the `smtp` mailer only when it points at this machine (Mailpit), otherwise to the log.
  - CI has a new step, "Production refuses SMTP to Mailpit".
  - `.env.example` now uses SMTP to Mailpit (127.0.0.1:1125, `none`). Without `.env` the app falls back to `log`.
- **Admin overview** (`/admin`, `handlers/adminoverview`, `pages/Admin/Overview.tsx`):
  - **Warnings at the top.** Each one is computed on every request, so it appears and disappears with its condition:
    - a queue whose oldest waiting job has waited past its limit (`queues.MaxWait`: mail 2 min … shadow 24 h);
    - jobs failed in the last 24 h;
    - digests failed today (UTC);
    - refunds Mollie refused;
    - duplicate subscriptions flagged in the last 7 days;
    - failing sources;
    - open reports.
  - **Tiles below**, one per admin page, each with its headline number and a link:
    - sources, with how many fail;
    - active labels;
    - open reports;
    - people, with how many pay;
    - model cost over the last 30 days, the costs page's window;
    - eval entries;
    - jobs: failed in 24 h, plus waiting and running.
  - **One shared admin navigation** in `AdminShell`, with Overview first and Jobs added; the logo leads to `/admin`.
- **Jobs panel** (`/admin/jobs`, `handlers/adminjobs`, `pages/Admin/Jobs/Index.tsx`):
  - **Per queue, in worker order**, plus unknown queues: waiting (including lapsed leases), running, delayed, the age of the oldest waiting job, and failed (24 h / all).
    - Done counts are left out, and the page says why: the database queue deletes finished jobs and keeps no count.
  - **Running jobs**: name, queue, attempt, start and running time against the job's own timeout (`JobOptions().Timeout`, default 1 min). A job is marked from 75 % of its timeout, and "past its timeout" after it.
    - The start time comes from the new `jobs.started_at`, set by a trigger when a worker reserves a job. The heartbeat renews `reserved_at`, so `reserved_at` can't show when the job started.
  - **Failed jobs**, newest first, 50 a page, for all queues or one: time, name, queue, and the first line of the error with addresses redacted.
    - **Retry**: Find, then Forget (this claims the job, so two admins can't both push it), then the framework's `queue.Retry`. If the push fails, the row is put back.
    - **Forget** asks for confirmation first.
    - **Retry all for this queue** asks for confirmation first. It retries oldest first for up to 8 s per request and says when some are left.
    - The actions are behind CSRF, throttled (30/min, bucket `admin-jobs`) and logged with the admin's handle.
    - A job ID that isn't a UUID gets a 404.
  - **Scheduler**: every task in `commands.Schedule` with its expression, its last run and duration, and whether it succeeded or failed (the redacted first line of the error, and the time it last failed). Laravel Go records no runs, so a listener on `schedule.TaskFinished` upserts `schedule_runs`.
  - **Payloads are never shown.** Only the job name is pulled out of the payload, in SQL.
  - **Live updates**: Inertia's `usePoll` every 5 s with `background: 'pause'`, so it stops while the tab is hidden. The partial reload asks only for `now,queues,running,failed,schedule`.
  - Built from `StatTile`, `DataTable` and `StatusBadge`, plus the existing `Dialog` and `Notice`. The new `AdminTile` and `AdminTiles` (`resources/js/components/AdminTile.tsx`, CSS with tokens only) are on `/dev/components`.
- **`queues` package**: the worker's queue order (`cmd/worker` uses it), the app's jobs (`bootstrap` uses it), each job's timeout, and each queue's wait limit.
- **Migration `2026_12_24_000000_add_admin_jobs`**:
  - `jobs.started_at` with its trigger, and the `schedule_runs` table;
  - partial indexes on `jobs` for running jobs (`reserved_at` set) and delayed jobs (`available_at > created_at`);
  - `ai_calls_at_index` now includes `cost`, with a partial index for unpriced calls;
  - a partial index on failed `digest_sends`.
- **Tests**:
  - `mailers/smtp_test.go`, 11 tests: MIME, STARTTLS, implicit TLS + LOGIN, no STARTTLS, unverifiable certificate, 5xx vs 4xx, wrong password, a server that never answers, `Check`, IDN envelope, failover config.
  - `tests/feature/mail_test.go`, 11 tests:
    - sign-up verification, an invite with `List-Unsubscribe`, and the digest with its outbox ID as Message-ID across a 451 retry, all over SMTP;
    - the preview going to Mailpit locally and to the log otherwise;
    - production boot with every framework mailer and no SMTP settings, and production refusing unsafe SMTP and eusend test keys;
    - eusend's idempotency key and permanence rules.
  - `tests/feature/admin_jobs_test.go`, 10 tests:
    - 404 for readers on both pages and all three actions, and a login redirect for guests;
    - counts per queue (waiting, lapsed lease, running, delayed, failed in 24 h and all), and the running job's timeout;
    - the oldest wait;
    - a payload marker and an address absent from the HTML, the props and the 5-second partial reload;
    - Retry, then the worker runs the job; Retry a second time; Forget; Retry all; bad IDs;
    - the scheduler heartbeat: a real `schedule:run`, a failure with redaction, then `last_failed_at` kept;
    - each warning appearing and disappearing with its condition;
    - the tiles' counts.
  - `tests/feature/admin_bench_test.go`: the benchmark below.

## Decisions taken without the product owner

- **eusend.** Its official docs exist at https://eusend.dev/docs, with an OpenAPI file at https://eusend.dev/openapi.json. An earlier web search had found nothing. I built the API driver from those docs. Its SMTP also works through the `smtp` driver, and `mail.md` says so.
  - Tracking is turned off explicitly. Click rewriting would break the digest's signed story links.
- **SMTP settings keep Laravel's names** (`MAIL_HOST`, `MAIL_PORT`, …), not the `MAIL_<DRIVER>_*` pattern, so provider docs and Laravel habits carry over.
- **An unused, unconfigured mailer doesn't stop the boot.** It fails only when used. Otherwise CI (`log`) would need SMTP settings.
- **The jobs panel counts with its own SQL, not the framework's `queue.Sizes`.** `Sizes` runs four queries per queue (48 for our 12 queues), each over the queue's rows. Mine is one statement, and it reads indexes only.
  - The oldest waiting job is taken by lowest id, as the framework does, but its age counts from `available_at`: how long it has been due, not how long ago it was dispatched.
- **New indexes for the benchmark.** The first version scanned the 85 MB `jobs` table twice per request, and `/admin` p95 was 102 ms. The fix adds partial indexes that a normal job's insert doesn't touch, plus `include (cost)` on the existing `ai_calls` index, which replaces it, so the index count stays the same. I dropped a `failed_jobs (failed_at)` index nothing used.
- **I edited the migration after pushing it.** `2026_12_24_000000_add_admin_jobs` was pushed in `c512894` and then changed in `0379d3f`. The branch is unmerged, so I changed the file instead of adding a second migration. The dev database was moved by hand: index dropped, migration row deleted, migrated again. **A database that ran the first version needs the same** (`delete from migrations where migration = '2026_12_24_000000_add_admin_jobs'`, then `migrate`; the statements are idempotent), or `make migrate-fresh`.
- **Retry all has an 8-second budget per request** instead of a background job, so it stays a plain, logged admin action. With 10,000 failed jobs it takes a few presses.
- **Forget asks for confirmation too**, like Retry all, because it can't be undone. A single Retry doesn't ask.
- **Warning texts are built on the server**, so the tests check exactly what an admin reads. Every warning uses the `warn` badge; the design system has no "danger" tone. Warnings are ordered with what hurts people now first.
- **The digest-failure warning has no link.** No admin page lists digest sends; the text points to `digest_sends.error` and the logs.

## Smoke run results

Real binaries (`bin/web`, `bin/worker --concurrency=4`, a second `bin/worker --queue=mail,digest,default`, `laravel schedule:work`) on the dev database, with `.env` switched to SMTP → Mailpit (127.0.0.1:1125). A Playwright script drove it, and each email was read back through Mailpit's API (`/api/v1/search`, `/api/v1/message/{id}/headers`):

- **Sign-up**: a new account through `/register`. "Verify your email address" arrived in Mailpit from `hello@example.com`, with `Message-Id <01a265da-…@example.com>`.
- **Invite**: @mara recommended a story to a new address (`POST /recommendations` → 200). "@mara recommends “Why the river is so warm this autumn”" arrived with:
  - `List-Unsubscribe: <http://localhost:8000/opt-out/…>`
  - `List-Unsubscribe-Post: List-Unsubscribe=One-Click`
  - Screenshot: `phase-07a/mailpit-invite-headers.png`.
- **Digest preview**: `laravel digest:preview mara` printed "Sent @mara's digest (6 stories) to the smtp mailer." Mailpit has "Your morning: How a small-town library became a repair café and 5 more" to mara@example.com.
- **`/admin`** with live data: one warning, "159 jobs failed in the last 24 hours." The tiles read 29 sources (none failing), 15 labels, 0 reports, 8 people (1 paid), $0.03, 5 eval entries, and Jobs 159 (15 waiting, 4 running). Screenshot: `phase-07a/admin-overview.png`.
- **`/admin/jobs`** with live data: enrich showed 15 waiting, 4 running and the oldest at 2 h 56 min (under its 6 h limit); 4 running `items.enrich` jobs at "1 min of 5 min"; the failed list; and the scheduler with `jobs.SweepItems` and `digest:queue-due` recorded. Screenshot: `phase-07a/admin-jobs.png`.
  - The page made 2 partial reloads in 11 s.
  - No payload text was in the HTML.
  - There were no console errors.
- **Retry and Forget on real failed jobs** (`items.enrich`, "queue: items.enrich has run past its RetryFor"):
  - Retry said "Retried: the job is back on the enrich queue." The job is back in `jobs` and out of `failed_jobs`.
  - Forget, after the dialog, said "Forgotten: the job won’t run again."
  - The web log has both actions with `admin=jonas`. Failed jobs went from 159 to 157.
- **CSRF**: the same DELETE without the XSRF header was answered with 403.
- **A reader (@lea)**: `/admin` → 404, `/admin/jobs` → 404.
- **What the smoke run showed**: with a single worker slot busy on 28-second Laya enrich jobs, the verification email waited (the first attempt of the script timed out after 20 s). That is exactly the "mail queue's oldest job has waited" warning. Production should run mail on its own worker; see below.

Afterwards all servers were stopped. The temporary databases (`newsgeister_admin_bench`, `newsgeister_admin_bench_novac`, `newsgeister_ci`, `newsgeister_clean` and its test copies) were dropped. Every dev user's password (the smoke and seed accounts, `newsgeister-demo` included) was reset to a random bcrypt hash. Re-run `make seed-social` to get the demo password back.

## Benchmarks

`TestAdminBenchmark`, in process, on the dev Postgres. The seed:

- 100,000 waiting jobs over 11 queues, with payloads of about 400 B to 1 kB and every 11th one 6 kB; 2,000 delayed, 40 running;
- 10,000 failed jobs with 31-line errors;
- 10,000 people, 500 sources (12 failing), 450,000 model calls over 60 days, 300,000 digest sends.

The `jobs` table is 85 MB. Each line is 200 requests (300 for the reservations).

| Request | p50 | p95 | max |
| --- | --- | --- | --- |
| `GET /admin` | 35.4 ms | 44.9 ms | 56.6 ms |
| `GET /admin/jobs` | 23.5 ms | 30.9 ms | 62.2 ms |
| `GET /admin/jobs?queue=mail` | 24.1 ms | 30.8 ms | 52.0 ms |
| `GET /admin/jobs?before=5000` | 23.4 ms | 32.5 ms | 40.7 ms |
| Partial reload of `/admin/jobs` | 24.2 ms | 30.4 ms | 78.7 ms |
| Reservation update, with the `started_at` trigger | 0.7 ms | 1.1 ms | 11.8 ms |
| Reservation update, without it | 0.7 ms | 1.1 ms | 3.9 ms |

The same benchmark seeded without the vacuum that autovacuum would do (`ADMIN_BENCH_NO_VACUUM=1`, every count also reads the table):

| Request | p50 | p95 |
| --- | --- | --- |
| `/admin` | 47.8 ms | 55.6 ms |
| `/admin/jobs` | 26.6 ms | 34.6 ms |
| `/admin/jobs?queue=mail` | 26.8 ms | 36.0 ms |
| `/admin/jobs?before=5000` | 26.8 ms | 35.6 ms |
| Partial reload | 26.4 ms | 33.9 ms |

Before the indexes, on the same seed: `/admin` p50 73.7 ms and p95 **101.6 ms (over the target)**; `/admin/jobs` p50 69.5 ms and p95 82.7 ms. The cause was two full scans of `jobs` (44 ms and 26 ms) and two scans of a month of `ai_calls` (42 ms and 24 ms).

The trigger's cost is below what this measurement can resolve.

## Checks

- `make lint` and `make test`: pass.
- `npm run check`: pass (91 files formatted, no lint or type errors).
- `npm run types:check` and `npm run build`: pass.
- `go test -race -count=1` on `mailers`, `admin`, `handlers/...`, `listeners`, `queues`, `internal/store`, `internal/smtpfake`, `cmd/worker`, `bootstrap` and `tests/feature`: pass.
- **`npm ci` from a clean state**: the whole output was `added 130 packages in 5s` (4 s in the clean checkout). No deprecation warning.
- **CI "Binaries start" from a clean clone**, with `env -i` and only the workflow's env (`DATABASE_URL` to a new database, `AWS_BUCKET`, `EMAIL_HMAC_KEY`), no `APP_ENV` and no `.env`:
  - `migrate --force` ran 40 migrations; `fetcher --once`, `eval`, `queue:ping` and `worker --stop-when-empty` all ran (the ping was received);
  - the new step's command was refused with `MAIL_ENCRYPTION is none`.
- **Clean checkout**: a fresh clone without `.env` and a new database. `npm ci`, `npm run build`, `types:check`, `go vet ./...` and `go test -count=1 ./...` all pass.
- `go clean -cache` was run at the end.

## What the product owner should look at

- **eusend.** The driver follows the published API but hasn't sent a real email. Before using it in production:
  - make one send with a live key to a test inbox;
  - ask eusend how long it keeps idempotency keys. The docs don't say, and the digest's retry window is 3 hours.
- **Mail needs its own worker in production.** One worker slot busy on long scoring jobs delays account mail, which the smoke run showed. Production should run `worker --queue=mail,billing,digest` (or similar) apart from scoring. The overview now warns when that happens.
- **The wait limits per queue** (`queues/queues.go`) are my guesses: mail 2 min, billing 5 min, digest 30 min, discovery 2 min, reading 10 min, agent 1 min, default 30 min, enrich-preview 5 min, enrich, summaries and labels 6 h, shadow 24 h.
- **Is the overview's set of warnings the right one?** Digest failures have no admin page to link to.
- **The migration was edited after it was pushed** (see Decisions). Any database that ran the first version needs the re-run.

## How to test it

1. `make start`, set `.env` from `.env.example` (`MAIL_MAILER=smtp` → Mailpit), `make migrate`, `make dev` (plus `make scheduler` for the scheduler panel).
2. Sign up at http://127.0.0.1:8000/register and read the verification email at http://127.0.0.1:8125. `laravel users:make-admin <handle>`.
3. Open http://127.0.0.1:8000/admin. Stop the worker and send another verification email: after 2 minutes the "mail queue's oldest job has waited" warning appears; start the worker and it goes away.
4. http://127.0.0.1:8000/admin/jobs: watch it update; Retry, Forget and Retry all on failed jobs (`docs/how-to/admin.md` explains each).
5. `make digest-preview handle=<you>`: the digest lands in Mailpit.
6. Tests: `go test ./mailers ./tests/feature -run 'SMTP|Eusend|Mail|Admin|Overview|Jobs|Scheduler'`; the benchmark as in `docs/how-to/admin.md`.

## Known limitations and follow-ups

- No done counts per queue (see above). If they are wanted, a counter per job is cheap but is a write per job.
- "Retry all" works in 8-second steps; a background job would do 10,000+ in one press.
- `schedule_runs` keeps only the last run per task, not a history.
- Running jobs list at most 100 (longest first); failed jobs page by 50.
- The SMTP driver sends one message per connection (no pooling); fine for our volume, worth revisiting for a big morning digest over SMTP.

## Review findings and fixes
