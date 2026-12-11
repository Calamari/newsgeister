# Admin overview and jobs panel

`/admin` and `/admin/jobs` are for signed-in admins (`laravel users:make-admin <handle>`, see `docs/how-to/accounts.md`). Everyone else gets a 404 on the pages and on their actions; guests are sent to sign in first.

## Overview (`/admin`)

At the top is one warning for each thing that needs an admin now. A warning stays while its condition holds and goes away by itself when it doesn't:

| Warning | Condition | Where to look |
| --- | --- | --- |
| The <queue> queue's oldest job has waited … | The oldest waiting job became due longer ago than the queue allows (below) | `/admin/jobs` |
| N jobs failed in the last 24 hours | `failed_jobs.failed_at` in the last 24 h | `/admin/jobs` |
| N digests failed to send today (UTC) | `digest_sends` rows `failed` since 00:00 UTC | `digest_sends.error` and the logs (`docs/how-to/digest.md`) |
| N refunds of a duplicate payment failed at Mollie | `billing_duplicates.refund_error` set; the hourly check tries again | `/admin/people` |
| N duplicate subscriptions flagged in the last 7 days | `billing_duplicates` of kind `subscription` | `/admin/people` |
| N sources are failing | `sources.health = 'failing'` | `/admin/sources` |
| N reports are open | `reports.status = 'open'` | `/admin/reports` |

How long a queue's oldest job may wait (`queues/queues.go`): `mail` 2 min, `billing` 5 min, `digest` 30 min, `discovery` 2 min, `reading` 10 min, `agent` 1 min, `default` 30 min, `enrich-preview` 5 min, `enrich`, `summaries` and `labels` 6 h, `shadow` 24 h, any other queue 30 min.

Below are the tiles, one per admin page with its headline number: sources (and how many fail), active labels, open reports, people (and how many pay), what model calls cost in the last 30 days (as on `/admin/costs`), eval entries, and jobs (failed in 24 h, waiting and running). Each tile links to its page. The admin navigation starts with Overview; the logo leads there too.

## Jobs panel (`/admin/jobs`)

It reloads its numbers every 5 seconds while the tab is visible (an Inertia partial reload; a hidden tab doesn't poll).

- **Queues**, in the order workers take them: waiting (can be taken now, including jobs whose worker lost its lease), running (a worker holds the lease), delayed (due later: a delay, a backoff or a release), how long the oldest waiting job has been due, and failed (in 24 h / all). A queue past its limit above is marked.
  - **Done counts are not shown.** The database queue deletes a job when it finishes and keeps no count; counting would need a write by every job.
- **Running now**: job name, queue, attempt, when this attempt started and how long it has run against the job's timeout (its `JobOptions().Timeout`, else the queue's default of a minute). From 75 % of the timeout on it is marked; past it, it says so.
- **Failed jobs**, newest first, 50 a page, for all queues or one ("Show" on a queue): when, job name, queue and the first line of the error, with anything shaped like an email address replaced by `[address]`.
  - **Retry** puts the job back on its queue as it was dispatched, with a new dispatch time (Laravel Go's `queue.Retry`), and removes it from the failed jobs. The row is removed first, so two admins pressing Retry at once push it once; if the push fails the row comes back.
  - **Forget** (after a confirmation) deletes the failed job; it doesn't run again.
  - **Retry all** on a queue (after a confirmation) retries its failed jobs oldest first, for up to 8 seconds a request; if some are left, the message says so, and pressing again does the rest.
  - The actions are POST/DELETE with the CSRF token, throttled to 30 a minute per admin, and logged with the admin's handle (`An admin retried a failed job.`, `… forgot …`, `… retried the failed jobs of a queue.`).
- **Scheduler**: each scheduled task with its cron expression (UTC) and its last run: when it finished, how long it took, and whether it succeeded (else the error's first line, addresses redacted; after a later success, when it last failed). "not recorded yet" means the scheduler hasn't run the task since this was added, or isn't running (`make scheduler` or `laravel schedule:work`).

**Job payloads are never shown**, not in the HTML and not in the Inertia props: they can hold encrypted addresses and personal data. The panel reads only the job's name out of the payload, in SQL.

## What it stores

- `jobs.started_at`: when the attempt now running began. Workers renew `reserved_at` every 15 seconds, so it can't say that; a trigger copies `reserved_at` when a worker takes a job (its `attempts` goes up). One assignment per attempt; in the benchmark a reservation took the same time with and without it (p50 0.7 ms both).
- `schedule_runs`: one row per task, written by a listener on Laravel Go's `schedule.TaskFinished` event (`listeners/schedule.go`). Laravel Go logs runs but keeps no record of them.
- Indexes, so the counts don't read 100,000 payloads: running jobs (`reserved_at` set), delayed jobs (`available_at` after `created_at`), and the cost on `ai_calls_at_index`. A normal job's insert touches neither jobs index.

## Benchmark

`TestAdminBenchmark` (`tests/feature/admin_bench_test.go`) seeds 100,000 waiting, 2,000 delayed and 40 running jobs (payloads of about 400 bytes to 1 kB, every 11th 6 kB), 10,000 failed jobs, 10,000 people, 500 sources, 450,000 model calls and 300,000 digest sends, and measures `/admin`, `/admin/jobs` (also filtered and paged) and the 5-second reload; the targets are p95 below 100 ms.

```shell
docker exec newsgeister-postgres-1 psql -U postgres -c "create database newsgeister_admin_bench"
ADMIN_BENCH_DATABASE_URL=postgres://postgres:…@127.0.0.1:5436/newsgeister_admin_bench \
  go test ./tests/feature -run AdminBenchmark -v
```

With `ADMIN_BENCH_NO_VACUUM=1` on a new database it seeds without the vacuum autovacuum would do, the worst case for the counts.
