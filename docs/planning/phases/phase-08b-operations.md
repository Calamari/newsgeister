# Phase 8b – Launch readiness: deployment, backups, monitoring, mail provider, load check (spec)

**Goal:** the app can be deployed, watched, restored and trusted under realistic load, by one person.

**Read first:**
- `AGENTS.md`;
- `docs/planning/plan.md` (phase 8 and its carried-over list);
- `docs/how-to/local-setup.md`, `mail.md`, `admin.md`, `digest.md`;
- the phase 3 and 7 results (the stream's GC tail; the digest peak);
- the phase 7a result (mail should run on its own worker).

**Ground rules:**
- The hosting provider is the product owner's choice. Build for a single Linux VM in the EU with Docker, provider-neutral. The docs may recommend but must not depend on one.
- Never send real mail, never call Mollie, never call a paid API in tests. Webhook tests use recorded payload shapes from the providers' official docs.
- Nothing here turns billing on.
- The legal pages are stubs until the product owner writes them (phase 8a). Deploy tests run with `LEGAL_ALLOW_STUBS=true`; never put that into the production example config.

**Carried over from 7a and 8a:**
- Pin PostgreSQL 17 (the BRIN index on `jobs.reserved_at` needs 16 or later to keep HOT updates).
- `CREATE INDEX CONCURRENTLY` can't run inside our migrations. The deploy guide says how to build a large index by hand after launch.
- eusend: one real send with a live key, and an answer on how long idempotency keys are kept; both go on the launch checklist.
- The `privacy` queue (exports and deletions) needs a worker in the process layout.

## 1. Deployment
- **Image:** one multi-stage Dockerfile that builds the frontend and every binary, then a small runtime image (non-root, read-only filesystem except storage and tmp, the tz database present, CA certificates).
- **Processes** (`deploy/compose.yml` with Caddy for TLS, or the same as systemd units; pick one, document why):
  - web;
  - workers grouped so a slow queue can't hold back mail: one for `mail`, one for `billing` and `digest`, one for `ingest`, `discovery` and `reading`, one for scoring, plus the agent worker;
  - fetcher;
  - scheduler (exactly one).
- **Runtime settings:** `GOGC` and `GOMEMLIMIT` per process, chosen from a measurement of the stream's p95 tail (phase 3 found GOGC=400 removes it); write the numbers down.
- **Config check:** `app:doctor` command that checks production config without starting anything: every required variable, `APP_KEY` vs `EMAIL_HMAC_KEY`, mailer settings, live keys only, legal fields, storage reachable, migrations up to date. CI runs it against a sample production env.
- **Migrations** run as a one-off step before the new web and workers start; document zero-downtime rules (additive first, drop later).
- **Health:** `/up` (process alive) and `/ready` (database reachable, migrations current), not rate-limited, no data in the body.
- **Docs:** `docs/how-to/deploy.md`: first deploy on a fresh VM, updates, rollback, secrets handling, DNS and mail DNS (SPF, DKIM, DMARC), the firewall.

## 2. Backups and restore test
- Nightly `pg_dump` (custom format), encrypted (`age` or GPG, public key in config), uploaded to S3-compatible storage off the VM. Retention: 7 daily, 4 weekly, 6 monthly.
- Also the storage bucket (exports, raw HTML that's still kept), or a documented decision not to.
- `make restore-test`: fetches the latest backup, restores it into a temporary database, runs sanity checks (row counts, latest item time, migrations table), drops it, and reports. It runs weekly from the scheduler in production and alerts on failure.
- Document the recovery point and time objectives this gives.

## 3. Monitoring, alerting, error tracking
- **Errors:** Sentry-compatible error reporting (`sentry-go` and the browser SDK) with an optional DSN; nothing is sent without one. Scrub emails, tokens, cookies and request bodies before sending. Document a self-hosted or EU option.
- **Metrics:** a Prometheus endpoint on a separate port or behind a token: request rate and latency per route group, queue depths and oldest waiting age, failed jobs, fetcher success, model spend today, digests sent and failed, mail sends and bounces.
- **Alerts:** a scheduled `monitor:check` that evaluates the `/admin` overview warnings and emails the admins when one starts and when it clears, at most once an hour per warning. Plus a documented external uptime check on `/up`.
- **Logs:** structured JSON in production, with no email addresses (reuse the redaction).

## 4. Mail provider with bounces and complaints
- Webhook endpoints for the API drivers we have: Resend (Svix signatures) and eusend (per its docs). SES through SNS only if it is cheap; otherwise document that SES needs it.
- Verify signatures and timestamps; reject replays; respond fast and process on the `mail` queue.
- A hard bounce or complaint calls `digest.SuppressFor` and the matching suppression for invites and account mail (account mail keeps going for password resets and security notices unless the address hard-bounced; then show "your email bounces" in Settings).
- `/admin` overview gets a warning for a bounce or complaint rate above a threshold.
- Docs in `mail.md`: setting up each provider's webhook and the DNS records.
- **Real test inboxes:** leave it as a launch checklist item for the product owner (needs a provider account); write the checklist.

## 5. Load check
- Seed a realistic production-sized database: 2,000 sources, 3 months of items (about 1.5 M), 5,000 people with subscriptions, votes, rules, friends and digests.
- With the deploy image and its process layout on this machine, run a load test (k6 or a Go tool) mixing guest pages, the stream, item pages, votes, the friends' feed, search, settings and the agent page, at 50 and 200 concurrent people, while the fetcher, scoring (with a fake scorer), and a 1,000-digest morning peak run.
- Report p50, p95 and p99 per route group, error rate, CPU and memory per process, database connections, and where it breaks first. Fix what's cheap; list the rest.

## 6. Launch checklist
- `docs/how-to/launch.md`: one page with every step the product owner does by hand, in order (VM, DNS, mail provider and DNS records, legal fields, keys, first admin, backups bucket and key, error tracking DSN, uptime check, test inboxes, the restore test once, then open sign-up).

## Tests
- `app:doctor` fails on each missing or wrong setting.
- Health endpoints. Webhook signature, replay and suppression tests per provider. Backup and restore round trip on a small database. `monitor:check` alerts once and clears. Error scrubbing.
- The image builds in CI, starts, and passes `/ready` against a service Postgres.

## Benchmarks
- Section 5's load check is the benchmark. Targets at 200 concurrent people: `/stream` p95 < 150 ms, item page p95 < 100 ms, guest pages p95 < 50 ms, no errors, the morning digest peak finishes within 15 minutes.
