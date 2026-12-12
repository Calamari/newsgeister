# Phase 8b – Operations: deployment, backups, monitoring, mail provider, load check: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-08b-operations.md`. How-tos:
- new: `docs/how-to/deploy.md`, `backups.md`, `monitoring.md` and `launch.md`;
- updated: `mail.md` (webhooks, DNS, SES), `admin.md` (the new warnings), `legal.md` (two retention rows), `local-setup.md` (image, backups, load check).

Also new: ADR 0010 "Deployment shape" (Compose with Caddy). `.env.example` has the new variables. Screenshots are in `docs/planning/results/phase-08b/`.

**No real email was sent.** Local mail went to Mailpit; tests use the mail fake. No model provider, no Mollie and no other paid API was called. The load check's scorer and embedder are a local fake (`cmd/loadcheck fake`). Tests don't reach the internet; the webhook tests sign their own payloads with throwaway secrets, in the shapes of the providers' documentation (Resend's Svix signatures, eusend's docs).

## What was built

### §1 Deployment
- **Image.** One multi-stage `Dockerfile`: the frontend (node 22), one static Go binary (Go 1.27.5, `CGO_ENABLED=0`, `-trimpath`), and an Alpine 3.23 runtime with `postgresql17-client` (for the backups), `tzdata` and CA certificates. It runs as uid 10001 with a read-only filesystem except `storage/` and `/tmp`, and logs JSON.
  - **One binary, four names.** `web`, `worker`, `fetcher` and `eval` are symlinks to one binary; the new `entry` package picks the program from the name it is called by. Four separate binaries made a 1.4 GB image; this one is about 375 MB. `age-keygen` (from filippo.io/age) ships in the image too, so the backup keys are made on the VM without Go.
  - The build takes an optional CA bundle as a BuildKit secret, for builds behind a TLS-inspecting proxy; it is not left in the image.
- **Processes** (`deploy/compose.yml`, `deploy/Caddyfile`, ADR 0010): Caddy (TLS), web, `migrate` (a one-off step everything else waits for), six worker groups, the fetcher, exactly one scheduler, and Laya behind an opt-in profile.

  | Service | Queues | Concurrency |
  | --- | --- | --- |
  | worker-mail | `mail` | 2 |
  | worker-privacy | `privacy` | 1 |
  | worker-billing-digest | `billing`, `digest` | 2 |
  | worker-ingest | `discovery`, `reading`, `default` | 4 |
  | worker-scoring | `enrich-preview`, `enrich`, `summaries`, `labels`, `shadow` | 2 |
  | worker-agent | `agent` (`worker agent`) | |

  PostgreSQL is `pgvector/pgvector:pg17`, pinned to 17. The database has no published port; only Caddy is on the public network.
- **`GOGC` and `GOMEMLIMIT`** per process, measured (Benchmarks): web `GOGC=400` with a 1 GiB limit; the workers, the fetcher and the scheduler keep `GOGC=100` with 256 or 512 MiB.
- **`app:doctor`** checks a production configuration without side effects: it doesn't migrate, send, write or start anything. It reads `--env-file`, one file or several separated by commas (`deploy/.env,deploy/backup.env`; `.env` plays no part), with the process environment on top.
  - Problems: everything `laravel.New` refuses (missing `LEGAL_*`, stub legal pages, a Mollie test key, SMTP to Mailpit, …), `APP_ENV`, `APP_DEBUG`, an `APP_URL` that isn't public https, the database URL, the backups and their key file, the mailer and sender, a missing webhook secret, invalid DSNs, the metrics address.
  - The keys: any value still marked `REPLACE`; an `APP_KEY` that is published in this repository (the example's, CI's old one, a test's) or isn't 32 bytes; an `EMAIL_HMAC_KEY` under 32 bytes or equal to `APP_KEY` (compared after decoding); a `METRICS_TOKEN` under 24 characters; a `POSTGRES_PASSWORD` under 16; the example's all-zero age recipient. A production boot refuses the same keys.
  - Notes: `LEGAL_ALLOW_STUBS`, billing off, no DSN, no metrics or metrics without a token, SES needs SNS, local disks, pending migrations (before the first deploy that is expected; `--require-migrated` makes them a problem, for after the deploy).
  - Online (without `--offline`): `/ready`'s checks, each storage disk, and that the restore test's key file matches a backup recipient.
  - It never prints a key's value (`TestTheDoctorNeverPrintsAKey`), and exits 1 on any problem.
  - CI runs it twice: the committed `deploy/env.production.example` must fail (its `REPLACE` markers), and the same example with throwaway values from `openssl rand` and `age-keygen` must pass.
- **Health.** `/up` answers `OK` as `text/plain` (our own route: the framework's returned an HTML page); `/ready` answers "Ready." or "Not ready." (the database answers and every migration has run), cached for 2 seconds. Neither is rate-limited, and the body says nothing else.
- **Migrations** run as `docker compose run --rm migrate` before new processes start; `deploy.md` has the zero-downtime rules (additive first, drop later) and how to build a large index `CONCURRENTLY` by hand.
- **New migration** `2026_12_29_000001_add_subscription_readers_index`: a partial index on `subscriptions (source_id) where not paused`, found by the load check (the Sources page, below).
- **CI.**
  - New steps: the unfilled production example fails `app:doctor`, the filled-in one passes. CI makes its own `APP_KEY` and `EMAIL_HMAC_KEY` per run with `openssl` (masked); no key is committed for it.
  - The Go tests get `BACKUP_PG_TOOLS=scripts/pg-tools.sh`, which runs `pg_dump`/`pg_restore` 17 from the `pgvector/pgvector:pg17` image; the runner's own client is older.
  - **A separate job `image`** builds the image, migrates a service Postgres with it, starts web read-only and waits for `/ready`, and checks that `pg_dump` in the image is 17. It builds with Buildx and the GitHub Actions layer cache. It is a separate job because the image build alone took 4–6 minutes here and runs in parallel with the Go job.

### §2 Backups and restore test
- **`backup:run`** (daily at 02:47): `pg_dump --format=custom`, streamed through age to the `backups` disk (any S3-compatible bucket) as `postgres/YYYY/MM/DD/newsgeister-<time>.dump.age`. Nothing unencrypted touches the disk.
  - If the upload fails, `pg_dump` is stopped and its output drained; the whole run has a timeout (`BACKUP_TIMEOUT`, 2 hours).
  - A backup over 64 GiB goes on in further objects (`.2`, `.3`, …), because one S3 upload holds at most 10,000 parts of 8 MiB.
- **Only the scheduler holds the backup secrets:** the bucket credentials in `deploy/backup.env` and the restore test's key as a compose secret. Web and the workers never see them. `backups.md` gives a bucket policy for put, get, list and delete on that bucket alone.
- **Two age recipients.** The operator's key, whose secret half stays offline, and the restore test's key, which lives on the VM. Both X25519 and the post-quantum hybrid keys `age-keygen` makes by default are accepted; a mix is refused.
- **Rotation** after every good backup: 7 daily, 4 weekly, 6 monthly (configurable). The bound counts every slot, and a backup older than the longest slot is deleted whatever the slots say (after a gap in the backups they would reach further back); its further pieces go with it. The app refuses a rotation that keeps backups longer than the 217 days the privacy policy names (`RetainBackups`).
- **`backup:restore-test`** (Sundays 04:41; `make restore-test` locally): fetches the newest backup, decrypts it with the restore test's key, restores it into a temporary database, checks the migrations table (every migration present), the row counts of users, sources and items, and the newest item's time, then drops the database and reports. It needs `CREATEDB`.
  - It fails when users, sources or items are empty, or the newest item is more than 7 days older than the backup (`BACKUP_RESTORE_ITEMS_MAX_AGE`).
  - It doesn't start unless the database's disk (`BACKUP_RESTORE_DATA_DIR`, the data volume mounted read-only into the scheduler) has three times the backup's size free.
  - It first drops restore-test databases that an interrupted run left behind (older than 24 hours).
- **`backup:restore`** restores a given backup into a named database: the real restore in `launch.md` and `deploy.md`.
- **`backup_runs`** keeps each run. The `/admin` overview warns when no backup is newer than 26 hours, the newest run failed, or no restore test passed in 8 days; `monitor:check` mails those warnings.
- **The storage bucket is not backed up** (decision 4).
- **RPO 24 hours, RTO about 1½ hours** for a database of the load check's size (`backups.md`); there the nightly backup took 27 minutes and is 8.6 GB (Benchmarks).
- **Locally:** `make backup` and `make restore-test` against the dev Postgres and MinIO (new bucket `newsgeister-backups`, made by `minio-setup` in `docker-compose.yml`), with a throwaway key in `storage/backup-keys/`.

### §3 Monitoring, alerting, error tracking
- **Error tracking** with `sentry-go` and `@sentry/browser`, each with its own optional DSN (`SENTRY_DSN`, `SENTRY_BROWSER_DSN`). Without one nothing is sent, and the browser SDK isn't even loaded (a lazy chunk).
  - Server: errors the framework reports, and error log lines. `Scrub` empties the user, breadcrumbs, cookies, query string, request body and environment; keeps only the `Accept` and `Content-*` headers and the URL's route pattern (`/reset-password/{token}`, never the token itself); and runs the log redaction over the message, exception values, tags, contexts and log bodies.
  - Browser: no user info, cookies, headers, bodies, query parameters, breadcrumbs or traces; the URL as its route pattern; the same redaction in TypeScript.
  - The CSP's `connect-src` gets the browser DSN's origin only when it is set.
  - `monitoring.md` names EU and self-hosted options (Sentry's EU region, GlitchTip, Bugsink).
- **Metrics** with `client_golang`, per process on `METRICS_ADDR` (internal network only), behind `METRICS_TOKEN` (bearer).
  - Requests and latency per route group (a fixed list, never a raw path), method and status class.
  - Queue depth and oldest waiting age per queue, failed jobs, the fetcher's successes and failures, the model spend today, digests sent and failed, mail sent, bounced and complained, webhook calls by result, the backup's and restore test's last success, and the database pool. No label holds an id, a path or an address.
- **Alerts.** `monitor:check` runs every five minutes. It evaluates the same warnings as the `/admin` overview (`admin/warnings.go`, now shared) and emails every admin when a warning starts and when it clears, at most once an hour per warning.
  - Each admin is mailed on their own and recorded per recipient (`monitor_alert_recipients`): a send that fails for one admin is retried on the next run without mailing the others again.
  - Alerts go out even to an address that bounced.
  - With no verified admin, or only bounced ones, `monitor:check` logs at error level and the overview shows the warning "admins-unreachable".
- **The overview** gained warnings for the bounce rate (over 2 %) and the complaint rate (over 0.1 %) over 7 days once 100 emails went out, backups that aren't set up (production only), a failed or missing backup, and a failed or missing restore test.
- **Uptime.** `monitoring.md` documents an external check on `/up` every minute and `/ready` every 5 minutes (Better Stack, UptimeRobot, a self-hosted Uptime Kuma).
- **Logs.** JSON in production. A redacting `slog` handler sits in front of every handler: addresses, keys and tokens become `[redacted]` in messages, attributes and errors, Sentry or not. The redaction now also knows age secret keys (classic and post-quantum), Svix secrets and Resend keys, redacts values logged as `Stringer`s or structs, and logs the paths that carry a token (password resets, invites, opt-outs, digest links, verification and email-change links) as their route pattern.

### §4 Mail provider with bounces and complaints
- **`POST /webhooks/mail/resend` and `/webhooks/mail/eusend`.** Each exists only when its secret is set (`MAIL_RESEND_WEBHOOK_SECRET`, `MAIL_EUSEND_WEBHOOK_SECRET`). Signatures follow the providers' documentation:
  - Resend signs with Svix (`svix-id`, `svix-timestamp`, `svix-signature`, the `whsec_` secret base64-decoded).
  - eusend signs the same way under `webhook-*` headers with the raw secret as the key.
  - The timestamp must be within 5 minutes. A delivery id seen before is answered 200 and not processed again (`mail_webhook_deliveries`, kept 7 days); each event of a delivery is applied once even when its job is retried.
  - Events: bounced, complained and suppressed (an address on the provider's suppression list counts as a hard bounce). `email.failed` (for example a daily quota reached) is about the sender, changes nothing for the address, and is logged at warning level.
  - A bad signature or old timestamp gets 401 and is counted for the overview. The handler only verifies, records and queues; the work runs on the `mail` queue.
- **Effects.**

  | Event | Morning digest | Invites | Other mail (friends, recommendations, notices) | Password reset, address verification, email-change link, admin alerts |
  | --- | --- | --- | --- | --- |
  | Hard bounce or suppressed | stops (`digest.SuppressFor`, reason "bounce") | stop | stops | **go out**; Settings says "Your email bounces" |
  | Complaint | stops (reason "complaint") until the person turns it on again in Settings | stop | goes on | go out |
  | Soft bounce, delivery delay, `email.failed` | nothing | nothing | nothing | nothing |

  An eusend bounce with `counts_toward_reputation: false` is about the sender, not the address, and changes nothing.
- **Keyed hashes only.** `email_bounces` holds `EMAIL_HMAC_KEY` hashes of the address, as the other suppressions do; no address is stored or logged.
- **Settings.** "Your email bounces" shows the address, says that reset and verification links still go out, and offers **Try my address again**, which clears the bounce and turns the digest back on if the bounce had stopped it. Changing the address clears it too.
- **Admins** clear a bounce from `/admin/people` ("Clear bounce", logged with the admin's and the person's handle); `bounces:forget <handle>` does the same from the console. Both turn the digest back on as above.
- **Stats.** `mail_stats_daily` counts sent, bounced and complained per day, for the overview's rates.
- **`mail.md`:** setting up each provider's webhook, the DNS records (SPF, DKIM, return path, DMARC), and that SES would need SNS, which isn't built.

### §5 Load check
`cmd/loadcheck` (a Go tool, not in the image): `seed`, `fake` (feeds, articles, the scorer and the embedder), `run` (people using the site) and `peak` (the morning digest). The report is under Benchmarks.

### §6 Launch checklist
`docs/how-to/launch.md`: every step the product owner does by hand, in order. It covers:
- the legal texts and removing the stub markers; the `LEGAL_*` values;
- the mail provider with DNS and webhooks; one real eusend send if eusend is chosen; test inboxes;
- the backup bucket and the age key kept offline; the first backup, one restore test and one real restore;
- the DSNs; the uptime check; the first admin;
- billing stays off, with a link to "Turn on billing" in `billing.md`.

### Also changed
- `jobs/stats.go`: the stats rollup has a 15-minute timeout and keeps its progress after each week it rolls up (the load check found it timing out, below).
- Retention: `RetainBackups` is now 217 days (7 daily, 4 weekly, 6 monthly), and the new `RetainMailWebhooks` is 7 days; `legal.md`'s table and its test follow.

### Commits
- `72e6be5` feat(ops): deployment, backups, monitoring and mail webhooks
- `89f87ce` feat(loadcheck): load check tool and a resumable stats rollup
- `1c8f4aa` test(backups): the round trip can run again on the committing database
- `856f3ac` docs(planning), the result, the screenshots and the plan's boxes
- The review fixes: see "Review findings and fixes" below.

## Decisions taken without the product owner

1. **Compose with Caddy, not systemd units or a platform** (ADR 0010). One VM, one file that lists every process, the same image for everything, Caddy's automatic TLS, and the same stack runs on a laptop. systemd would need Go, Node and Postgres installed and upgraded on the VM; a platform ties us to a provider.
2. **One binary under four names.** It keeps the image at about 370 MB instead of 1.4 GB. `cmd/worker`, `cmd/fetcher` and `cmd/eval` still build separately for local use.
3. **A complaint stops the digest and invites only; a hard bounce stops all mail except what lets the person back in.** Password resets, address verification, email-change links and the admins' alerts always go out: a bounce can be wrong (a full mailbox reported as permanent, a provider's mistake), and holding these would lock the person out with no way back. A person who marks the digest as spam and later turns it on again in Settings gets it again.
4. **The files bucket isn't backed up** (`backups.md`). Raw HTML is kept 30 days and can be fetched again, the text that matters is in the database, an export is made again in a minute, and the bucket is already off the VM. Backing it up would copy third-party pages to a second place (ADR 0009 keeps them as few as possible).
5. **Two age keys.** The operator's (offline) can restore anything; the restore test's lives on the VM so the weekly test can run unattended. Someone who takes the VM can read the backups, but they could read the database anyway.
6. **`email_bounces` is kept for as long as the app runs**, as a keyed hash, like the other suppressions; `legal.md` says so.
7. **Alerts are sent synchronously** from `monitor:check`, not queued: an alert about a stuck mail queue must not wait in that queue.
8. **Metrics per process on an internal port, with a token.** The database pool gauges come only from web. Nothing is published to the internet; a Prometheus on the internal network scrapes it.
9. **`TRUSTED_PROXIES='*'`** in the compose file: only Caddy can reach web. The framework then trusts only the calling peer and the last forwarded address.
10. **Logs go to journald** (the compose logging driver), which keeps 14 days with `MaxRetentionSec=14day` as `RetainLogs` says.
11. **The CI image check is a separate job** (4–6 minutes for the build alone).
12. **The smoke run and the load check ran with `APP_ENV=staging`**, the image's production settings otherwise: production refuses SMTP to Mailpit and sets Secure cookies, which plain http on localhost can't carry.
13. **Laya is an opt-in profile** in the compose file; with Laya in the stack the VM needs more memory.
14. **Rate-limit keys in the load check.** Caddy's load config trusts `X-Forwarded-For` from the load generator so each simulated person has an address of their own (`198.18.0.0/15`). The production Caddyfile doesn't trust it.

## Smoke run

The production image and `deploy/compose.yml` with a local override (MinIO, Mailpit, Caddy on `127.0.0.1:18080`), `LEGAL_ALLOW_STUBS=true`, `APP_ENV=staging` and throwaway keys; torn down afterwards with its volumes.

- **Start.** Every service healthy; `/up` 200; `/ready` 200 "Ready.".
- **Sign-up.** The verification email arrived in Mailpit; the account was verified and made admin with `users:make-admin`. A second account signed up.
- **Resend bounce,** signed like Svix: a wrong signature 401, an old timestamp 401, the right one 200, the replay 200 with still one event. `email_bounces`, `mail_stats_daily.bounced` and the delivery row were written.
- **eusend complaint:** processed on the mail worker.
- **`monitor:check`** emailed "Warning: No backup has been taken yet"; a second run sent nothing.
- **Backups.** `backup:run` (217 KB) and `backup:restore-test` passed ("migrations 46 of 46, users 2, …"); then `monitor:check` sent "Cleared: …".
- **The offline key.** The backup decrypted with the operator's key (`go tool age -d`), and `pg_restore --list` listed 68 tables' data.
- **Metrics** scraped with the token from another container (web and worker-mail): requests by group, queues, mail, the last successes, webhook calls.
- **`app:doctor`** inside the stack passed; with a wrong storage secret it reported "storage: S3 answered 403".
- **Screenshots** (after seeding a bounce, mail stats of 1,240 sent / 41 bounced / 3 complaints, and failed backup rows):
  - `settings-email-bounces.png` and `settings-email-bounces-phone.png`: the "Your email bounces" notice;
  - `admin-overview-warnings.png`: the bounce (3.4 %) and complaint (0.24 %) warnings and the backup warnings.
- **Locally,** `make backup` and `make restore-test` against the dev Postgres and MinIO passed: a 7.19 MB dump; the restore found 1,388 items.
- **After the review fixes** a second smoke run (same setup, Caddy left out because Docker Hub rate-limited its image; web published on `127.0.0.1:18080`): every service healthy; only the scheduler had `BACKUP_ACCESS_KEY_ID`, `BACKUP_SECRET_ACCESS_KEY`, `BACKUP_AGE_IDENTITY_FILE` and the key file (web, worker-mail, worker-ingest and the fetcher had none); `/up` 200 `text/plain` "OK"; a signed eusend bounce for a new account was recorded, and the password reset asked for afterwards arrived in Mailpit.

## Benchmarks: the load check

### Method
- **Machine.** This one: 4 vCPUs, 15 GB of memory. The stack (`deploy/compose.yml` with the production image) and the load generator share it, so every number includes the generator's own CPU.
- **Stack.** `deploy/compose.yml` with an override that adds the fake, MinIO and Mailpit, publishes Postgres and Caddy on localhost, and sets `APP_ENV=staging` (decision 12), `INGEST_ALLOW_PRIVATE_NETWORKS=true`, and `LAYA_URL`/`VOYAGE_API_BASE` pointing at the fake.
- **Database** (`loadcheck seed`, a temporary database in the load stack's own volume, about 3 minutes):
  - 2,000 sources; **1,500,015 items** over 90 days (power-law sizes; 10 % in clusters), each with an enrichment and a 1024-dimension embedding, a stored text, and for half a summary;
  - **5,000 people**: 192,245 subscriptions (about 30 each; every 20th person 150–300), 297,304 votes, 37,193 saves, 1,251,296 events, 4,685 tastes, 10,033 rules, 24,952 friend connections, 9,952 recommendations with 16,740 recipients and 3,331 comments;
  - 1,500 morning digests turned on, with 7 days of sent digests behind them;
  - 15 GB on disk (`item_enrichments` 9.9 GB, `item_contents` 3 GB, `items` 1.9 GB).
- **Background work during every run.** The fetcher polled 2,000 feeds on 200 host names of the fake, which publishes new items at 4× the seeded rate. New items went through reading, the fake scorer (50 ms per call) and the fake embedder: 1,570 items in 45 minutes, discovered to ready in 6.9 s on average (p95 12.2 s), 3,140 scorer and embedder calls, 0 errors.
- **People** (`loadcheck run`):
  - 80 % are signed-in readers, 20 % guests.
  - Readers are signed in before the run, so bcrypt (cost 12) isn't part of it; the sign-in is reported separately.
  - A visit starts with a full-page `/stream` (group "stream-first": the first request of a visit ranks the stream; later pages use the visit's cached ranking), sends the impressions, then does 30–90 actions with 1–4 s between them, weighted as people use the site: more stream pages, item pages, votes and saves, the friends' feed and its search, Settings, the agent page, Sources, Saved, Rules and Stats.
  - Guests read the landing, sign-in and sign-up pages, the legal pages, the contact page and public recommendation pages.
  - Requests go through Caddy with Inertia's headers, as the browser sends them. Anything 400 or above, or a failed connection, counts as an error.
- **Groups.** stream-first: a visit's first `/stream` (full page). stream: `/stream` and its next page (Inertia). item: item pages and the open redirect. guest: the guest pages. public: `/@handle/recommends`. vote: votes and saves. events: impressions. friends: the friends' feed. search: the friends search.

### Results

Every run: **0 errors.** Milliseconds. Runs before the Sources fix are marked.

| Group | 50 people (before fix) | 200 (before fix) | 200 + digest peak (before fix) | **200, final** | 500 (after fix) |
| --- | --- | --- | --- | --- | --- |
| requests a second | 25.5 | 102.0 | 102.7 | **103.1** | 256.4 |
| stream-first p50 / p95 / p99 | 23.7 / 66.8 / 90.1 | 25.1 / 114.1 / 164.9 | 37.9 / 107.6 / 207.5 | **25.0 / 83.9 / 138.8** | 43.1 / 154.3 / 306.0 |
| stream p50 / p95 / p99 | 6.5 / 9.0 / 16.1 | 6.0 / 17.1 / 28.1 | 6.2 / 18.6 / 29.0 | **5.2 / 15.4 / 32.2** | 6.7 / 28.6 / 47.8 |
| item | 3.8 / 6.0 / 11.4 | 3.4 / 10.7 / 17.8 | 3.5 / 11.4 / 19.2 | **2.9 / 9.9 / 21.0** | 4.0 / 17.9 / 33.1 |
| guest | 2.7 / 4.3 / 6.9 | 2.3 / 6.8 / 12.3 | 2.4 / 7.4 / 13.3 | **1.9 / 6.4 / 15.0** | 2.5 / 10.4 / 19.3 |
| public | 4.6 / 7.7 / 11.6 | 4.2 / 13.6 / 23.4 | 4.2 / 13.2 / 21.5 | 3.5 / 11.1 / 21.9 | 4.8 / 23.3 / 40.8 |
| vote | 5.3 / 8.4 / 14.4 | 5.0 / 16.1 / 26.9 | 5.2 / 18.0 / 32.0 | 4.2 / 14.4 / 32.1 | 6.0 / 32.0 / 55.0 |
| events | 4.2 / 6.3 / 10.8 | 4.2 / 12.8 / 21.3 | 4.2 / 14.0 / 23.4 | 3.6 / 11.4 / 21.7 | 5.0 / 24.1 / 42.1 |
| friends | 9.9 / 14.3 / 17.2 | 9.7 / 28.5 / 41.1 | 10.0 / 30.0 / 48.2 | 8.2 / 25.5 / 54.4 | 11.4 / 50.0 / 80.7 |
| search | 4.9 / 7.5 / 9.3 | 4.6 / 13.6 / 23.0 | 4.7 / 13.7 / 25.5 | 4.0 / 12.4 / 21.9 | 5.0 / 23.9 / 40.3 |
| settings | 4.1 / 6.3 / 13.9 | 3.7 / 11.0 / 20.0 | 3.7 / 10.6 / 17.9 | 3.2 / 10.1 / 22.0 | 4.1 / 16.9 / 25.6 |
| agent | 4.3 / 5.9 / 8.7 | 3.9 / 12.0 / 20.5 | 4.0 / 12.7 / 20.7 | 3.4 / 11.1 / 24.8 | 4.3 / 20.0 / 37.1 |
| rules | 4.4 / 6.1 / 8.3 | 3.9 / 12.0 / 21.1 | 4.0 / 11.2 / 18.5 | 3.4 / 10.6 / 16.5 | 4.2 / 16.6 / 27.8 |
| sources | 155.2 / 199.6 / 235.0 | 166.7 / 380.9 / 551.9 | 169.5 / 418.7 / 598.6 | **26.9 / 80.7 / 134.0** | 37.0 / 157.3 / 279.8 |
| stats | 37.2 / 86.0 / 175.5 | 42.9 / 171.9 / 219.1 | 44.8 / 151.4 / 209.4 | 17.5 / 56.1 / 182.3 | 49.0 / 208.8 / 285.2 |
| sign-in (before the run) p50 / p95 | 330.7 / 596.5 | 291.9 / 663.5 | 280.5 / 635.6 | 287.7 / 669.3 | 287.8 / 828.6 |

Runs: 50 people for 5 minutes after a 1-minute ramp; 200 for 5 after 1 (6 with the peak and in the final run); 500 for 3 after 1. The 200-person runs before the fix used `GOGC=400` (the shipped setting); the GOGC comparison is below.

**The final run** used the final image (the Sources index and the stats fix), with the 1,000-digest peak started 3 minutes in. The machine restarted during the first attempt, so the run was repeated on a cold database, which taught us something (below). The numbers in the table are from the run after the page cache was warm again, as it is on a server that has been up. The max column is not in the table: single requests in every group took 250–425 ms, a few per run, when the sign-in phase or the digest peak took all four cores.

**After a restart.** Right after the VM restarted, the database's pages were on disk, not in memory:
- a 1-minute run at 50 people had a stream p95 of 12.8 s, and 42 of 444 requests failed;
- after `pg_prewarm` of the tables the stream reads (about 2 minutes) and two short runs, the first 200-person run had p95s of 30–57 ms and p99s of about 200 ms in every group, still 0 errors; the 1,000 digests took 68 s;
- the next run is the final one in the table.

`deploy.md` ("Troubleshooting") now says this, with the prewarm command. Restarting web or the workers doesn't empty the cache; restarting postgres or the VM does.

**Connections.** The final run peaked at 72 database connections (58 on average) against 44 before the restart: after the restart every pool had opened its connections. Postgres allows 200; web's pool is 40.

**Targets at 200 people** (final run):

| Target | Result |
| --- | --- |
| `/stream` p95 < 150 ms | **Met.** 15.4 ms for stream pages; 83.9 ms for a visit's first, full-page `/stream` |
| item page p95 < 100 ms | **Met.** 9.9 ms |
| guest pages p95 < 50 ms | **Met.** 6.4 ms (public recommendation pages 11.1 ms) |
| no errors | **Met.** 0 of 37,099 (and 0 of 2,280 sign-ins) |
| 1,000 digests within 15 minutes | **58 s** (first sent after 27 s, last after 58 s), and **61 s** in the final run (997 sent, 3 skipped because the person had no new story, 0 failed). **Met.** |

**Resources** (`docker stats` and `pg_stat_activity` every 10 s; CPU in % of one core; the machine has 400 %):

| | 50 | 200 (GOGC 100) | 200 (GOGC 400) | 200 + peak | **200, final** | 500 |
| --- | --- | --- | --- | --- | --- | --- |
| postgres CPU avg / max | 38 / 153 | 87 / 317 | 83 / 308 | 101 / 315 | 56 / 338 | 85 / 248 |
| web CPU avg / max | 31 / 379 | 84 / 378 | 72 / 383 | 73 / 368 | 72 / 386 | 150 / 389 |
| web memory max | 55 MiB | 28 MiB | 60 MiB | 54 MiB | 107 MiB | 79 MiB |
| caddy CPU avg | 2 | 6 | 6 | 6 | 6 | 10 |
| worker-ingest CPU avg / memory max | 1 / 42 MiB | 7 / 36 MiB | 3 / 45 MiB | 5 / 63 MiB | 4 / 45 MiB | 9 / 46 MiB |
| worker-billing-digest CPU max / memory max | – | – | – | 49 / 19 MiB | 58 / 17 MiB | – |
| other Go processes, memory max | ≤ 45 MiB | ≤ 45 MiB | ≤ 45 MiB | ≤ 45 MiB | ≤ 45 MiB | ≤ 46 MiB |
| database connections max / avg | 33 / 29 | 45 / 37 | 35 / 32 | 44 / 37 | 72 / 58 | 50 / 38 |

The web maximum of 370–390 % is the sign-in phase (bcrypt) before each run. Postgres's memory in `docker stats` (5.8–6.9 GB) is mostly the page cache. Every Go process stayed under 110 MiB.

### GOGC and GOMEMLIMIT
The phase 3 benchmark found that `GOGC=400` removes the stream's p95 tail in a single process. Measured here with the production image at 200 people, the same load and database, alternating only web's settings:

| web | stream-first p95 / p99 / max | stream p95 / p99 | web CPU avg | web memory max | database connections max |
| --- | --- | --- | --- | --- | --- |
| Go's default (`GOGC=100`, no limit) | 110.3 / 149.3 / 189.3 | 17.2 / 28.5 | 83.9 % | 28 MiB | 45 |
| `GOGC=400`, `GOMEMLIMIT=1GiB` | 114.1 / 164.9 / 224.2 | 17.1 / 28.1 | 71.5 % | 60 MiB | 35 |

- Under real load the tail is the same with both: the time goes to Postgres (ranking a first visit) and to sharing four cores, not to the collector. At `GOGC=400` web did 285 collections in the run with 0.115 s of pause in all; its heap in use was 21 MB, its RSS 85 MB.
- `GOGC=400` saves about 15 % of web's CPU, which is the scarce resource on this machine, for 30 MiB of memory.
- **Chosen:** web `GOGC=400` with `GOMEMLIMIT=1GiB` as the backstop; the other processes keep `GOGC=100` with a limit of 256 MiB (512 MiB for scoring, the fetcher and the scheduler). None came near its limit.

### Where it breaks first
1. **The Sources page** (before the fix: p50 155–170 ms, p95 up to 419 ms at 200 people). Each source's reader count was a lateral count over `subscriptions` without an index on `source_id`. **Fixed** with the partial index `subscriptions (source_id) where not paused` (new migration): the page's query went from 160 ms to 25 ms, and at 200 people its p95 is now 80.7 ms.
2. **The first `/stream` of a visit** is the most expensive request (it ranks the person's candidates). At 200 people its p95 is 83.9 ms; at 500 it reaches 154 ms with a p99 of 306 ms, while the 4 cores are shared with the load generator. Later stream pages stay under 30 ms at p95 even at 500. More cores, or a second web process on its own VM, move this point.
3. **The stats rollup** (`stats.rollup`) timed out (1 minute) when it first caught up on 90 days of history for 5,000 people, and started over each hour. **Fixed:** a 15-minute timeout, and the progress is kept after each week. The catch-up itself is slow: for 5,000 people it took about 2.5 minutes per week of history (6 weeks in the first 15-minute run, 5 in the second, the last week in a third run of 4 minutes: about 34 minutes in all, over three runs, each going on from the last). After that, a run took 93 ms. In normal use the rollup covers one day.
4. **Clustering cost grows with volume.** Finding a new item's cluster compares it with about 34,000 candidates of the last days, about 230 ms per item in Postgres (parallel workers). At 0.6 new items a second that is fine; at ten times the item rate it would cost about 1.5 cores. Not changed; listed under Known limitations.
5. **The Stats page** (p95 150–210 ms) computes today live for one person. It is rarely opened.

**Nothing failed** in any run: 0 errors in 150,000 requests, at 500 people too. 200 people with the 1,000-digest peak at the same time moved the stream p95 by about 1 ms.

### Backup size and time at load size
The nightly `backup:run` ran on its own at 02:47 in the load stack, on the full database (19 GB on disk after the stats catch-up):
- **8.6 GB** encrypted (8,603,967,459 bytes), **26 min 55 s**, written to the stack's MinIO. A second `pg_dump --format=custom` of the same database, run by hand at the same time and counted without writing it, came to 8.6 GB in 26 minutes; each slowed the other for about 20 minutes, so a backup alone is somewhat faster.
- Most of it is `item_enrichments`' embeddings, which don't compress (in the seed they are random; real ones barely compress either).
- The restore was **not** measured here: the machine lacked the disk for a second 19 GB copy. The review restored a 0.9 GB backup of a smaller load database in 32 seconds, indexes included; at that rate the 8.6 GB backup takes about 5 minutes, and `backups.md` says to allow 15, which puts the RTO at about 1½ hours (mostly the new VM and DNS). The weekly restore test records the real time in `backup_runs`.

### Reproducing it
```sh
go build -o /tmp/loadcheck ./cmd/loadcheck
# the deploy stack with an override that publishes Postgres and Caddy on localhost,
# runs `loadcheck fake -addr :8080` as the service `fake` with 200 host aliases hN.feeds.test,
# and points LAYA_URL and VOYAGE_API_BASE at it
/tmp/loadcheck seed -database-url postgres://newsgeister:…@127.0.0.1:15432/newsgeister -email-hmac-key "$EMAIL_HMAC_KEY"
/tmp/loadcheck run -base http://localhost:18080 -users 200 -duration 5m -ramp 1m
/tmp/loadcheck peak -database-url …   # during a run: 1,000 digests due now
```
`go run ./cmd/loadcheck -h` lists the flags (sizes, think time, visit length, the guest share).

## Checks

- `make lint`: gofmt, go vet, the `internal/` import rule, and frontend lint and format pass.
- `make test` (with `BACKUP_PG_TOOLS=scripts/pg-tools.sh`): all 22 Go packages pass (`tests/feature` 42.8 s), and so does `tsc --noEmit`.
  - The first run found `TestBackupsWithoutSettingsDoNothing` failing at minutes when several scheduled tasks are due together inside the test transaction; it now runs the scheduler outside it at fixed times (02:47 and Sunday 04:41) and checks both backup tasks succeeded.
- `go test -race -count=1` passes on `tests/feature` (72.7 s), `internal/backup`, `internal/mailhooks`, `internal/redact`, `internal/domain`, `internal/store`, `entry` and `mailers` (the other touched packages have no tests of their own; `tests/feature` covers them).
- `npm run types:check`, `npm run check` and `npm run build` pass.
- `go mod tidy` leaves `go.mod` unchanged.
- **CI replayed from a clean copy** (`git archive HEAD` under `env -i`, only the workflow's environment, a fresh `pgvector/pgvector:pg17` on port 5432):
  - **go job:** gofmt, go vet, the import rule, the four binaries, "Binaries start", the Mollie, SMTP, operator-data and stub refusals, the new "The production example passes app:doctor" ("The configuration is ready for production.", with four notes), and `go test -count=1 ./...` (22 packages, `tests/feature` 44.2 s).
  - That replay found the backup round trip failing when run alone a second time on the committing database (a user left from the first run); fixed in `1c8f4aa`, then passed 3 runs in a row.
  - **frontend job:** `npm ci`, the type check, lint and format, and the build pass.
  - **image job:** the image builds; `web migrate` ran 47 migrations on a fresh service Postgres; web started read-only and `/ready` answered "Ready."; `pg_dump --version` in the image is 17.12.
- The clean copy above is also the clean checkout: no `.env`, a fresh database, `npm ci`, the build, `go vet ./...` and `go test -count=1 ./...`.
- `scripts/check-internal-imports.sh`: no package under `internal/` depends on Laravel Go.
- The load stack, the smoke stack, the CI database and their volumes are removed; the images built for them are deleted; `go clean -cache` ran; `git status` is clean and everything is pushed.

## What the product owner should look at

1. **The launch checklist** (`docs/how-to/launch.md`). Everything on it is by hand and needs your accounts: VM, buckets, mail provider, DNS, keys, DSNs, the uptime check, the test inboxes, the first admin, the first restore.
2. **The mail provider.** eusend or Resend. The eusend driver and webhook follow eusend's documentation and have never talked to eusend itself: the checklist has one real send. Ask eusend how long its idempotency keys are kept.
3. **The operator's backup key.** Its secret half must live offline (password manager and paper). Without it, the backups can only be read on the VM.
4. **RPO 24 hours.** A day's votes, saves and sign-ups can be lost if the VM's disk is lost between backups. Point-in-time recovery (WAL archiving) would bring that to minutes, at the cost of another tool to run; not built.
5. **The bounce rules** (decision 3): a complaint stops only the digest and invites; a hard bounce stops all mail except password resets, verification and email-change links and admin alerts, until the person presses "Try my address again" or an admin clears it.
6. **The alert thresholds:** 2 % bounces and 0.1 % complaints over 7 days once 100 emails went out; a backup older than 26 hours; no restore test in 8 days.
7. **Size.** The load check says 4 vCPUs and 16 GB carry 200 people at once with room, and 500 with the first stream page at the 150 ms edge. Where the business expects to be in a year decides whether to start larger.
8. **The screenshots** in `docs/planning/results/phase-08b/`.

## How to test it

1. `make start` and `make migrate` (two new migrations), then `make dev` and `make worker`.
2. **Doctor:** `go run . app:doctor --env-file=deploy/env.production.example,deploy/backup.env.example --offline` lists every `REPLACE` value and the stubs as problems. The CI step "The filled-in production example passes app:doctor" shows how to fill it with throwaway values; then it passes.
3. **Backups:** `make backup`, then `make restore-test` (dev MinIO's `newsgeister-backups`; run `make start` once so `minio-setup` makes it). `/admin` shows the backup state.
4. **Webhooks:** set `MAIL_RESEND_WEBHOOK_SECRET=whsec_…` in `.env` and post a signed bounce (`docs/how-to/mail.md`, "Testing it"); the address's Settings page then says "Your email bounces".
5. **Alerts:** `go run . monitor:check` mails the admins in Mailpit (http://127.0.0.1:8125) about each warning on `/admin`, once.
6. **Metrics:** set `METRICS_ADDR=127.0.0.1:9091` and `METRICS_TOKEN=…`, then `curl -H "Authorization: Bearer …" 127.0.0.1:9091/metrics`.
7. **The image:** `make image`, then the deploy stack as in `docs/how-to/deploy.md`.
8. **Tests:** `go test ./tests/feature -run 'Webhook|Bounce|Complaint|Doctor|Ready|Monitor|Metrics|Error|Backup|Log'` (the backup round trip needs `BACKUP_PG_TOOLS=scripts/pg-tools.sh` or `pg_dump` 17).

## Known limitations and follow-ups

- **SES** would need an SNS subscription endpoint; not built (`mail.md`).
- **Point-in-time recovery** is not built; RPO is 24 hours.
- **Restore time** at production size is estimated from the review's 0.9 GB restore (about 5 minutes for 8.6 GB), not measured on this machine (it lacked the disk for a second 19 GB copy); the weekly restore test logs its duration in `backup_runs`, which gives the real number after launch.
- **Clustering** scales with the number of recent items (above).
- **The stats rollup's catch-up** over months of history takes several runs; in normal use it isn't needed.
- **Two lines at start-up** ("AI provider disabled") are logged as plain text before the JSON logger exists. They contain no address.
- **The load generator shared the machine** with the stack; on a VM of the same size without it, the numbers would be a little better.
- **Not seeded:** item scores, labels and the stats table; they are filled by the running app (scoring and the rollup).

## Review findings and fixes

An independent review found 7 majors, about 10 minors and some nits. Each is fixed on this branch. The reviewer's reproductions (R1–R6) are now regression tests in the repository's style.

### Majors
- **M1. A failed upload left `pg_dump` running.** `pg_dump` is now stopped and its output drained when the upload fails, and the run has a 2-hour timeout (`BACKUP_TIMEOUT`). Regression: `TestAFailedUploadStopsPgDump` (R6). `985f1a8`
- **M2. Turning the digest back on after a complaint did nothing.** The complaint stays recorded, the opt-in is recorded with it (`email_bounces.digest_opt_in_at`, new migration), and the hold lets the digest through; a new complaint clears the opt-in. Regression: `TestTurningTheDigestBackOnAfterAComplaintLetsItThrough` (R1). `7dfc0b4`
- **M3. A bounce locked people out.**
  - Password resets, address verification, email-change links and admin alerts always go out, and forgot-password answers the same either way.
  - "Try my address again" turns the digest back on.
  - Admins can clear a bounce from `/admin/people` ("Clear bounce", logged), and operators with `bounces:forget <handle>`.
  - `mail.md` and Settings say so.
  - Regressions: `TestTryingTheAddressAgainTurnsTheDigestBackOn` (R2), `TestAPasswordResetReachesAnAddressThatBounced` and `TestAnAdminOrAnOperatorClearsABounce`.
  - `7dfc0b4`
- **M4. Tokens in URL paths reached the logs and the error tracker.** Every token route is logged, and sent to Sentry (server and browser), as its route pattern. Regressions: `TestATokenInThePathNeverReachesTheTracker` (R5); `TestEveryTokenRouteIsRedacted` checks `routes/web.go` for token routes the redaction doesn't know. `30beda3`
- **M5. The doctor passed weak or published keys.**
  - It refuses `REPLACE` values, `APP_KEY`s found in the repository, short keys and an `EMAIL_HMAC_KEY` equal to `APP_KEY` (compared decoded).
  - A production boot refuses the same keys.
  - CI generates throwaway keys with `openssl` per run, and the example keeps its `REPLACE` markers (CI checks it fails unfilled and passes filled in).
  - Regressions: `TestEveryAppKeyInTheRepositoryIsRefused`, `TestTheUnfilledExampleFailsTheDoctor` and `TestTheProductionExamplePassesTheDoctorFilledIn`.
  - `6967dcf`
- **M6. Retention could exceed 217 days.** The guard counts the daily and weekly slots too, and rotation deletes anything older than the longest slot even after a gap. Regressions: `TestLongestCountsEverySlot` (R3) and `TestARotationAfterAGapKeepsNothingOlderThanThePolicy` (R4). `985f1a8`
- **M7. The restore test could fill the database's disk and left databases behind.** It needs three times the backup's size free on `BACKUP_RESTORE_DATA_DIR`, and drops restore-test databases older than 24 hours first. Regression: `TestTheRestoreTestNeedsRoomOnTheDisk`. `985f1a8`

### Minors
- **Doctor and migrations.** Pending migrations are a note; `--require-migrated` makes them a problem. `deploy.md` and `launch.md` §4 now run the doctor before the first migration and with the flag after. Regression: `TestTheDoctorNotesMigrationsUnlessTheyMustHaveRun`. `6967dcf`
- **`/up` returned HTML.** It is now our own route: plain-text `OK`. `16c2d55`
- **An unknown program name ran web.** `entry.Args` refuses it and the program exits 2. Regressions: `TestAnUnknownNameIsRefused` and `TestTheProgramExitsWith2UnderAnUnknownName`. `16c2d55`
- **Every process held the backup secrets.** Only the scheduler does now (`deploy/backup.env` and the compose secret); `backups.md` gives the bucket policy. `985f1a8`, `6967dcf`
- **The restore test passed on an empty database.** It fails on empty users, sources or items, or a newest item older than 7 days before the backup. `985f1a8`
- **`monitor:check` mailed admins as a group.**
  - Each admin is now sent and recorded on their own; a failure is retried for that admin alone.
  - No verified or reachable admin logs at error level and shows "admins-unreachable" on `/admin`.
  - Alerts bypass the bounce hold.
  - Regression: `TestMonitorCheckTriesAFailedAdminAgainAlone`.
  - `7dfc0b4`
- **`/ready` hit the database on every call.** It caches its answer for 2 seconds. `16c2d55`
- **The CI image build had no cache.** It now uses Buildx with the GitHub Actions cache. `6967dcf`
- **Doc gaps.**
  - `deploy.md`: `backup.env`, key lengths, keys made with the image's `age-keygen`, the restore disk, the doctor through the scheduler, the order of steps, and the bodies of `/up` and `/ready`.
  - `launch.md`: the real restore with `backup:restore`.
  - `mail.md`: the effects and recovery.
  - `admin.md`: "Clear bounce" and the new warning.
  - ADR 0010.
  - Commits: `985f1a8`, `7dfc0b4`, `16c2d55`, `6967dcf`.
- **The restore estimate was 30–60 minutes.** It is now recalibrated from the review's measurement: about 5 minutes for 8.6 GB (allow 15), with an RTO of about 1½ hours. `985f1a8`

### Nits
- **Redaction of `Stringer`s and structs.** The redaction handler now redacts both. Regression: `TestTheHandlerRedactsEveryKindOfValue`. `30beda3`
- **`.dockerignore`.** It now excludes every `.env*` file, dumps, `.age` files and keys. `985f1a8`
- **Webhooks.**
  - `email.suppressed` counts as a hard bounce. `email.failed` is logged and changes nothing.
  - Resend events take every address in `data.to`.
  - Each event is applied once even when its job is retried.
  - Regressions: `TestASuppressedEmailCountsAsABounceAndAFailedOneChangesNothing` and `TestARetriedReportJobCountsOnce`.
  - `7dfc0b4`
- **The metrics server had no timeouts.** It now has read, write and idle timeouts. `16c2d55`
- **A large backup could pass S3's part limit.** A backup over 64 GiB continues in further objects. Regression: `TestPieces`. `985f1a8`
- **Compose hardening.**
  - The app containers and Caddy run with `cap_drop: [ALL]`, `no-new-privileges` and `pids_limit`; Caddy keeps only `NET_BIND_SERVICE`.
  - The unneeded `flush_interval` is gone: the app has no event stream.
  - `985f1a8`
- `ec4c483`: `make backup` honours a preset `BACKUP_BUCKET` (used for the check below).

### Decisions in the fix round
1. **Resend's `data.to` is taken whole.** The documentation calls it the impacted recipients and has no per-recipient field.
2. **`age-keygen` ships in the image** instead of a `backup:keygen` command. The command couldn't run on an unconfigured image, because the boot checks refuse it.
3. **`DigestSuppressed` leaves a digest the person turned off alone.** A later "Try my address again" doesn't turn on what they turned off.
4. **The always-sent list includes email-change links and admin alerts**, as well as resets and verification.
5. **The `/ready` cache uses `date.Now`**, so tests can move the clock.
6. **`main` is an accepted program name**, so `go run .` and `go build` binaries still work.
7. **Pieces of 64 GiB**, below S3's 80 GiB ceiling at 8 MiB parts.
8. **CI keys are generated per run.** The old committed CI key stays in the refused list.

### Before and after
| Check | Before (this file, above) | After the fixes |
| --- | --- | --- |
| `make lint` | pass | pass |
| `make test` (clean copy, 22 packages) | pass, `tests/feature` 42.8 s | pass three times: 171 s / 71 s / 59 s in all, `tests/feature` 55.8 / 53.0 / 43.9 s |
| `go test -race -count=1` (`tests/feature`, `internal/backup`, `redact`, `mailhooks`, `store`, `entry`, `mailers`, `digest`) | pass, `tests/feature` 72.7 s | pass, `tests/feature` 69.5 s |
| Image from a clean `git archive` | about 370 MB, uid 10001 | 374 MB (373,543,551 bytes), user `app` uid 10001, no `.env`, keys or dumps inside; built in 179 s |
| CI image job, replayed | 47 migrations, "Ready.", `pg_dump` 17.12 | 48 migrations, "Ready.", `/up` 200 `text/plain` "OK", `pg_dump` 17.12 |
| CI go-job steps, replayed | pass | pass, including the unfilled example failing and the filled-in one passing the doctor |
| `make backup` / `make restore-test` (temporary database, scratch bucket) | 7.19 MB | 7.23 MB in 2.6 s; restore 1.0 s, "migrations 48 of 48, users 8, sources 29, items 1388"; a second backup the same day pruned the first, as one daily slot should |
| Compose smoke run | above | above ("After the review fixes") |

Everything made for these checks is removed: containers, volumes, the image, the temporary databases, the scratch bucket, and the Go build cache.

### Accepted by the coordinator after the fix round

- **Recovery point of 24 hours**, no point-in-time recovery. The product owner decides whether that is enough before launch (launch checklist).
- **The provider choice (Resend or eusend)**, the real test inboxes and one real eusend send are on the launch checklist; neither webhook has seen a live delivery.
- **Resend's `data.to` is taken whole** on a bounce, because its docs name no per-recipient field. Our mail goes to one recipient, so this marks the right address.
- **Clustering cost grows with item volume** (about 230 ms per item at 1.5 M items). It is not on the request path; revisit when the item count grows past the load check's.
- **A cold database after a restart** is slow until it is warm (`deploy.md` covers `pg_prewarm`).
- **The model follow-ups from the real-model check** (fallback to Laya when a model is unavailable, plain-text agent replies, a cap on summary length, unpriced costs) were built on this branch at the same time; they are listed in `real-model-check.md` with their commits and tests. There is no summary backfill command yet: "Retry all" on the `summaries` queue brings missing summaries back.
