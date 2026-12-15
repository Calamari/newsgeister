# Admin overview, reports, sources and jobs panel

`/admin` and `/admin/jobs` are for signed-in admins (`laravel users:make-admin <handle>`, see `docs/how-to/accounts.md`). Everyone else gets a 404 on the pages and on their actions. Guests are sent to sign in first, as on every other admin page (`/admin/sources`, `/admin/people`, …): the sign-in page says nothing about what is behind it, and after signing in a reader gets the same 404.

## Overview (`/admin`)

At the top is one warning for each thing that needs an admin now. A warning stays while its condition holds and goes away by itself when it doesn't:

| Warning | Condition | Where to look |
| --- | --- | --- |
| The <queue> queue's oldest job has waited … | The oldest waiting job became due longer ago than the queue allows (below) | `/admin/jobs` |
| N jobs failed in the last 24 hours | `failed_jobs.failed_at` in the last 24 h | `/admin/jobs` |
| The configured scoring / summary / agent model is unavailable | A call of the task was answered that the API doesn't know the model (404 or `not_found_error`) in the last hour (`ai_calls.error`); one warning per task, naming the model. Meanwhile Laya scores new items and they go to review, summaries aren't written, and the agent tells people it is unavailable | `/admin/costs`; fix the model in the AI config or `SUMMARY_MODEL` / `AGENT_MODEL` (`docs/how-to/scoring.md`, `docs/how-to/agent.md`) |
| N digests failed to send in the last 24 hours | `digest_sends` rows `failed`, updated in the last 24 h | `digest_sends.error` and the logs (`docs/how-to/digest.md`) |
| N refunds of a duplicate payment failed at Mollie | `billing_duplicates.refund_error` set; the hourly check tries again | `/admin/people` |
| N duplicate subscriptions flagged in the last 7 days | `billing_duplicates` of kind `subscription` | `/admin/people` |
| N sources are failing | `sources.health = 'failing'` | `/admin/sources` |
| N reports are open | `reports.status = 'open'` | `/admin/reports` |
| X % of the email of the last 7 days bounced | Hard bounces above 2 % of what was sent in 7 days (at least 100 sent; `mail_stats_daily`) | The provider's dashboard; `docs/how-to/mail.md` |
| X % of the email of the last 7 days was marked as spam | Complaints above 0.1 % (at least 100 sent) | What the digest and invites send, and how often |
| Backups aren't set up | Production without `BACKUP_BUCKET` and `BACKUP_AGE_RECIPIENTS` | `docs/how-to/backups.md` |
| The last backup failed / no backup yet / the last good backup is N old | `backup_runs`: the newest backup failed, or none succeeded in 26 hours | The error in the warning; `docs/how-to/backups.md` |
| The last restore test failed / none passed in 8 days | `backup_runs`, restore tests | The same |
| No admin has a verified address / every admin's address hard-bounced | The admins `monitor:check` emails (`email_bounces`) | `/admin/people`: "Clear bounce" once the address works (`docs/how-to/mail.md`) |

How long a queue's oldest job may wait (`queues/queues.go`): `mail` 2 min, `privacy` (data exports and account deletions) 5 min, `billing` 5 min, `digest` 30 min, `discovery` 2 min, `reading` 10 min, `agent` 1 min, `default` 30 min, `enrich-preview` 5 min, `enrich`, `summaries` and `labels` 6 h, `shadow` 24 h, any other queue 30 min.

Each warning's link says where it goes ("Open the jobs", "Open the people", …). The mail and backup warnings have no page to open; their text says what to do.

`monitor:check` emails these warnings to the admins when one starts and when it clears, at most once an hour per warning (`docs/how-to/monitoring.md`).

Below are the tiles, one per admin page with its headline number: sources (and how many fail), active labels, open reports, people (and how many pay), what model calls cost in the last 30 days (as on `/admin/costs`), eval entries, and jobs (failed in 24 h, waiting and running). Each tile links to its page. The cost is a sum over every model call of 30 days, so the overview keeps it for a minute (in the app's cache): the tile can be up to a minute behind `/admin/costs`. There is no daily rollup of costs to read instead (`stats_daily` holds reading, not costs). The admin navigation starts with Overview; the logo leads there too.

## Reports (`/admin/reports`) and sources

- **Reports**: notices about notes, comments and pages, with the deadline state, the history and the objections. How to decide them, and what the people involved are told: `docs/how-to/moderation.md`.
- **People** (`/admin/people`): a person whose address hard-bounced shows "Address bounces" and a **Clear bounce** button. It forgets the bounce, so mail goes to the address again, and turns back on a digest the bounce turned off; the log line "An admin cleared an address's hard bounce." names the admin (`docs/how-to/mail.md`, "Recovering an address that bounced").
- **Sources** (`/admin/sources`): a source whose publisher reserved text and data mining (a `tdm-reservation` header or meta tag, or `/.well-known/tdmrep.json`) says it "reserves text and data mining", since when, the publisher's policy link if any, and how many of its stories are reserved. Its stories keep their title, link and a feed excerpt of at most 200 characters; their text isn't stored and no model reads it (ADR 0009, `docs/how-to/ingest.md`).
- **Failed items and Run again** (`/admin/sources/{id}`): the source page lists its failed items (newest failure first, 20 a page, `?failed=2`) with where they failed and the error, and marks failed items in "Latest items" too, with a reload button right after the Failed badge. **Run again** (either button) puts the item back to the step it failed at and queues that step's job, with the same function as `scoring:backfill --item` (`docs/how-to/scoring.md`):
  - a failed enrichment (`failed_step = enrichment`) goes back to `extracted`, on the `enrich` queue;
  - a failure before it (fetch, extract, dedup; `failed_step` empty) goes back to `extracted` when its text is stored, `fetched` when its page is, else `discovered`, on the `default` queue. That is one more request to the publisher, with the usual politeness rules; a page that still answers 403 or robots.txt still forbids fails again.

  It is a POST with the CSRF token, throttled to 30 a minute per admin (its own bucket), and logged with the admin's handle (`An admin ran a failed item again.`, with the item, the step and the old error). An item that isn't failed anymore (a second press) gets a message and nothing is queued.
- **Readers and bulk actions** (`/admin/sources`): the **Readers** column counts the people subscribed to each source, exactly ("Popular in the catalogue" on `/sources` shows small counts only as "a few"), with those who paused it below. Tick sources (or **Select all**) and the bar above the list offers:
  - **Retry N failed items**, shown when the ticked sources have failed items (all of them, also those older than the 7-day columns): Run again for each, up to 1,000 items or 8 seconds a press; the toast says when more are left. The count and the run take only items whose step can run again (enrichment, or fetch and extract).
  - **Delete**, after a confirmation that names the subscriptions that end: deletes each source in a transaction of its own (its row locked first, so the fetcher can't add an item meanwhile) with its items. With them go, by the foreign keys: subscriptions, the readers' daily statistics for the source, enrichments, scores, labels, votes, saves, recommendations, eval samples and eval flags of its items. Model calls, agent conversations and eval entries keep their rows without the item, and duplicates of its items in other sources stay duplicates without a pointer. The subscribers' streams are ranked afresh. Reading events and picture records of the items are left to the privacy prune and the picture purge. It can't be undone.

  Both take at most 100 sources, are throttled to 30 a minute per admin (bucket `admin-source-actions`) and are logged with the admin's handle (`An admin deleted a source.`, per source, `An admin ran the failed items of sources again.`).
- **Category** (`/admin/sources/{id}`): what the source is about (News, Politics, Business, Tech, Science, Culture, Sports, Media), shown next to it in the catalogue (`/sources/catalogue`). Seeded sources bring theirs from `database/seeders/data/sources.json` (`make seed` again fills the empty ones on an existing database and keeps an admin's choice); sources people add have none until an admin picks one. Logged as `An admin changed a source's category.`
- **Digest and expanders** (`/admin/sources/{id}`, `/admin/expanders`): **Mark as digest** for a newsletter whose entries link to many articles, and the expanders that turn its issues into those articles, with their recent runs on the source page. How to write, try and switch on a script, and the assistant: `docs/how-to/expanders.md`. Every expander action is a POST, PATCH or DELETE with the CSRF token, throttled to 30 a minute per admin (bucket `admin-expanders`) and logged with the admin's handle.
- **Pictures** (`/admin/sources/{id}`): how many of the source's stories have our copy of their picture and how many failed, and **Turn pictures off / on**. Off: its tiles show the generated cover at once, its new stories' pictures aren't fetched, and the next prune deletes its copies. On again: new stories get pictures; `make images-backfill FAILED=1` fetches the recent ones. A PATCH with the CSRF token, 30 a minute per admin, logged as `An admin changed a source's pictures.` with the admin's handle (`docs/how-to/ingest.md`, "Pictures").

## Jobs panel (`/admin/jobs`)

It reloads its numbers every 5 seconds while the tab is visible (an Inertia partial reload; a hidden tab doesn't poll).

- **Queues**, in the order workers take them: waiting (can be taken now, including jobs whose worker lost its lease), running (a worker holds the lease), delayed (due later: a delay, a backoff or a release), how long the oldest waiting job (the queue's lowest id that waits, the one a worker takes next) has been due, and failed (in 24 h / all). A queue past its limit above is marked.
  - **Done counts are not shown.** The database queue deletes a job when it finishes and keeps no count; counting would need a write by every job.
- **Running now**: job name, queue, attempt, when this attempt started and how long it has run against the job's timeout (its `JobOptions().Timeout`, else the queue's default of a minute). From 75 % of the timeout on it is marked; past it, it says so.
- **Failed jobs**, newest first, 50 a page, for all queues or one ("Show" on a queue): when, job name, queue and the first line of the error, redacted (`internal/redact`): anything shaped like an email address (also `%40` and quoted forms) becomes `[address]`, a URL's query string `?…`, API keys and bearer tokens `[secret]`.
  - **Retry** puts the job back on its queue as it was dispatched, with a new dispatch time, and removes it from the failed jobs, in one statement: the job is in one place or the other, never in both or neither, also when the admin closes the tab meanwhile (the retry doesn't follow the request's end). Two admins pressing Retry at once push it once. It doesn't use Laravel Go's `queue.Retry`, which pushes first and then forgets the failed job by its ID, and so can delete a new failure of the same job.
    - An item job (`items.enrich`, `items.process`) that failed for good had marked its item `failed`, and the job alone would leave a failed item alone. Its Retry (and Retry all) also puts the item back to the state the job starts from, in the same statement, as Run again does. Before this follow-up, Retry on such a job did nothing to the item.
  - **Forget** (after a confirmation) deletes the failed job; it doesn't run again.
  - **Retry all** on a queue (after a confirmation) retries the failed jobs the queue had when it was pressed, oldest first, each once, for up to 8 seconds a request; if some are left, the message says so, and pressing again does the rest. A retried job that fails again meanwhile comes back with a new id and waits for the next press. It stops between two retries when the admin leaves the page.
  - **Paging**: failed jobs page by row id (`?before=`). A retried job leaves the list; if it fails again it is a new row with a higher id, on the first page, so a later page neither repeats nor skips a job.
  - The actions are POST/DELETE with the CSRF token, throttled to 30 a minute per admin, and logged with the admin's handle (`An admin retried a failed job.`, `… forgot …`, `… retried the failed jobs of a queue.`).
- **Scheduler**: each scheduled task with its cron expression (UTC) and its last run: when it finished, how long it took, and whether it succeeded (else the error's first line, addresses redacted; after a later success, when it last failed). "not recorded yet" means the scheduler hasn't run the task since this was added, or isn't running (`make scheduler` or `laravel schedule:work`).

**Job payloads are never shown**, not in the HTML and not in the Inertia props: they can hold encrypted addresses and personal data. The panel reads only the job's name out of the payload, in SQL.

## What it stores

- `jobs.started_at`: when the attempt now running began. Workers renew `reserved_at` every 15 seconds, so it can't say that; a trigger copies `reserved_at` when a worker takes a job (its `attempts` goes up). One assignment per attempt. On the reviewer's worker benchmark (`pgbench`, 8 clients taking, renewing and deleting jobs) the trigger costs at most a few percent of throughput, inside the run-to-run noise; the B-tree index on `reserved_at` the first version also had cost about 14 %, because it made every renewal a non-HOT update (see Indexes).
- `schedule_runs`: one row per task, written by a listener on Laravel Go's `schedule.TaskFinished` event (`listeners/schedule.go`). Laravel Go logs runs but keeps no record of them.
- Indexes, so the counts don't read 100,000 payloads:
  - `jobs_reserved_brin`, a BRIN index on `reserved_at` for the running jobs. A worker writes `reserved_at` when it takes a job and every 15 seconds after; a B-tree index on it made each of those writes a non-HOT update, and PostgreSQL (16 and later) keeps a BRIN index up to date without that (migration `2026_12_25_000000`).
  - `jobs_delayed_index` for the delayed jobs (`available_at` after `created_at`). A job pushed without a delay never enters it, and taking or renewing a job doesn't change its columns (only a release does).
  - The cost on `ai_calls_at_index` (`include (cost)`), for `/admin/costs`; the overview's cost tile is also cached for a minute.

  The migration `2026_12_24_000000` rebuilt `ai_calls_at_index` with a plain `drop index` and `create index`, which blocks writes to `ai_calls` while it builds. That is acceptable only because production has no data yet. Building concurrently doesn't work in a migration here: `migrate` holds its lock in a transaction whose snapshot a concurrent build waits for, forever.

## Benchmark

`TestAdminBenchmark` (`tests/feature/admin_bench_test.go`) seeds 100,000 waiting, 2,000 delayed and 40 running jobs (payloads of about 400 bytes to 1 kB, every 11th 6 kB), 10,000 failed jobs, 10,000 people, 500 sources, 450,000 model calls and 300,000 digest sends, and measures `/admin`, `/admin/jobs` (also filtered and paged) and the 5-second reload; the targets are p95 below 100 ms.

```shell
docker exec newsgeister-postgres-1 psql -U postgres -c "create database newsgeister_admin_bench"
ADMIN_BENCH_DATABASE_URL=postgres://postgres:…@127.0.0.1:5436/newsgeister_admin_bench \
  go test ./tests/feature -run AdminBenchmark -v
```

With `ADMIN_BENCH_NO_VACUUM=1` on a new database it seeds without the vacuum autovacuum would do, the worst case for the counts.

The reviewer's own benchmark is harder: after the seed, 30,000 delayed digest jobs replace the 30,000 lowest ids and 2,000 failed digest jobs are added, with autovacuum off ("after churn, no vacuum"). There, p95 is 46 ms for `/admin` and 53 ms for `/admin/jobs` (it was 130 and 114 ms before the review fixes); the numbers are in `docs/planning/results/phase-07a-admin-mail.md`.
