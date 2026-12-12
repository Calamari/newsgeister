# Monitoring

Four layers, each one usable without the others:

1. **The `/admin` overview warnings**, emailed to the admins by `monitor:check` when one starts and when it clears.
2. **An external uptime check** on `/up`, for when the VM itself is down and can't email anyone.
3. **Error tracking.** Sentry-compatible and optional: without a DSN nothing is sent.
4. **Prometheus metrics** for graphs and alert rules, if you run a Prometheus.

The logs are JSON lines in journald (`docs/how-to/deploy.md`, "Logs").

## Warnings and alert emails

`monitor:check` runs every 5 minutes on the scheduler. It evaluates the warnings the `/admin` overview shows (`admin/warnings.go`; the table is in `docs/how-to/admin.md`) and emails every admin (verified, not being deleted), each on their own:

- **"Warning: …"** when a warning starts. A warning emails at most once an hour: one that clears and comes back within the hour is mailed when the hour is up, if it is still there.
- **"Cleared: …"** when a warning it emailed about goes away.

It sends directly through the mailer, not the mail queue, since a stuck queue is one of the things it reports, and it sends even to an admin whose address hard-bounced. What it sent is kept per admin and warning (`monitor_alert_recipients`; `monitor_alerts` has one row per warning key): when the email to one admin fails, the run fails, the next run tries that admin again, and the others aren't mailed twice. It prints what it did (`N warnings; emailed N started and N cleared.`); run it by hand with `docker compose exec web web monitor:check`.

Phase 8b added these warnings:

| Warning | Condition |
| --- | --- |
| X % of the email of the last 7 days bounced | Hard bounces above 2 % of what was sent (at least 100 sent) |
| X % of the email of the last 7 days was marked as spam | Complaints above 0.1 % (at least 100 sent) |
| Backups aren't set up | Production without `BACKUP_BUCKET` and `BACKUP_AGE_RECIPIENTS` |
| The last backup failed / no backup yet / the last good backup is old | `backup_runs`: the newest backup failed, or none succeeded in 26 hours |
| The last restore test failed / none passed in 8 days | `backup_runs`: the newest restore test failed, or none passed in 8 days (counted from the first backup) |
| No admin has a verified address / every admin's address hard-bounced | `admins-unreachable`: nobody gets these emails. Make an admin (`users:make-admin`) or clear a bounce (`/admin/people`, `bounces:forget`) |

With warnings and no admin, or only admins whose address bounced, `monitor:check` also logs at **error** level ("There are warnings but no admin to email them to", "… every admin's address hard-bounced"), so a log alert or the error tracker catches it. Make an admin at launch (`docs/how-to/launch.md`).

## Uptime check

Point an external service at `https://APP_DOMAIN/up`:

- every minute;
- expect status 200 and the body `OK` (plain text);
- alert by email (and SMS or app, if it has it) after 2 failures in a row.

`/up` answers as long as the web process runs, without touching the database: a failure means the VM, Docker, Caddy or web is down, or the certificate expired. Add a second check on `/ready`, every 5 minutes, alerting after 3 failures: it answers 200 `Ready.` or 503 `Not ready.`, the latter when the database doesn't answer or migrations are pending. Its answer is kept for 2 seconds, so a flood of calls doesn't reach the database.

Any uptime service works. Some options with EU data:

- **Better Stack** (EU region);
- **UptimeRobot** (the free plan is enough);
- **Uptime Kuma**, self-hosted on another machine than the VM, never on the VM itself.

## Error tracking

Errors go to a Sentry-compatible service when its DSN is set:

- `SENTRY_DSN`: the server's errors (every process);
- `SENTRY_BROWSER_DSN`: the browser's.

Without them nothing is sent and the browser loads no SDK. Options:

- **Sentry** with its EU data region (`*.de.sentry.io` DSNs);
- **GlitchTip**, Sentry-compatible, hosted in the EU or self-hosted;
- **Bugsink**, self-hosted.

Use a separate project, and DSN, for the browser.

**What is sent.** The server sends:

- **Exceptions and failed requests.** Every error Laravel Go reports: a 500, a panic, a failed job. Each comes with the request's method, its route pattern (`/reset-password/{token}`, `/items/{id}/open`, never the path itself) and request id.
- **Error log lines,** as log events.
- The environment (`APP_ENV`) and the release (`APP_VERSION`).

The browser sends uncaught errors and unhandled promise rejections, with no breadcrumbs, no session replay and no tracing.

**What never leaves.** Before anything is sent, `monitoring.Scrub` (server) and `resources/js/lib/errorTracking.ts` (browser) remove:

- the user (id, email, IP), the server name and the breadcrumbs;
- request bodies, cookies, the query string, the environment and every header but `Accept`, `Content-Type` and `Content-Length`;
- the request's path, replaced by its route pattern: the token of a password reset, an invite, a digest link, an opt-out or unsubscribe link, an email change or verification (`redact.TokenRoutes`), and ids, become `{token}`, `{code}`, `{hash}`, `{id}`;
- in every message, exception value, tag, context value and log body: anything shaped like an email address becomes `[address]`, keys and tokens become `[secret]`, the path of a token route its pattern (`internal/redact`).

The browser SDK is configured to collect no user info, cookies, headers, bodies or query parameters in the first place.

**The Content Security Policy** lets the browser connect to the browser DSN's origin only when one is set.

**Testing it.** Set the DSNs, deploy, and break something on purpose:

- an admin opening `/admin/jobs` while the database is stopped makes a server error;
- `throw new Error('test')` in the browser console makes a browser one.

Check what arrived: no address, no cookie, no query string, no token in a URL.

## Metrics

Every long-running process (web, each worker, the fetcher, the scheduler) serves Prometheus metrics on `METRICS_ADDR` (the compose file sets `0.0.0.0:9090`) at `/metrics`.

- **Not published.** The port is reachable only inside the compose network, never through Caddy. The server has read, write and idle timeouts (10 s, 30 s, 1 min).
- **`METRICS_TOKEN`,** when set, is a bearer token every scrape must send: a second lock for a scraper that reaches the port another way.
- **Database gauges come from web only.** Queues, failed jobs, sources, model spend, digests, mail and warnings are read from the database every 15 seconds by the web process (`METRICS_DATABASE`, default true). The other processes report only their own counters and the Go runtime's.

| Metric | Labels | What |
| --- | --- | --- |
| `newsgeister_http_requests_total` | `group`, `method`, `status` | Requests by route group (guest, stream, item, vote, friends, search, settings, agent, sources, rules, stats, admin, digest, webhooks, health, public, other) and status class (`2xx`…) |
| `newsgeister_http_request_duration_seconds` | `group` | Latency histogram per route group |
| `newsgeister_queue_waiting`, `_running`, `_oldest_wait_seconds`, `_max_wait_seconds` | `queue` | Queue depth, running jobs, the oldest waiting job's wait and what `/admin` allows |
| `newsgeister_jobs_failed_24h` | | Failed jobs in 24 hours |
| `newsgeister_sources_fetched_1h` | `result` | Sources fetched in the last hour, by the outcome of their last fetch |
| `newsgeister_sources_failing` | | Sources marked failing |
| `newsgeister_model_spend_today_usd` | | Model spend of the UTC day |
| `newsgeister_digests_24h` | `status` | Digests sent and failed in 24 hours |
| `newsgeister_mail_today` | `kind` | Emails sent, bounced and complained about today |
| `newsgeister_mail_total` | `kind`, `result` | Emails this process handed to the provider |
| `newsgeister_mail_webhook_events_total` | `provider`, `kind` | Bounce and complaint webhooks received |
| `newsgeister_admin_warnings` | | Warnings on the `/admin` overview now |
| `newsgeister_last_success_timestamp_seconds` | `task` | When the newest good backup and restore test started |
| `go_*`, `process_*` | | The Go runtime: memory, GC, goroutines, CPU |

**No label carries an id, a path, a handle or an address:** route groups, queues and kinds only.

A scrape configuration for a Prometheus inside the compose network (add it as a service, with its own volume):

```yaml
scrape_configs:
  - job_name: newsgeister
    authorization: { credentials: REPLACE-with-METRICS_TOKEN }
    static_configs:
      - targets: [web:9090, worker-mail:9090, worker-billing-digest:9090, worker-ingest:9090,
                  worker-images:9090, worker-scoring:9090, worker-agent:9090, worker-privacy:9090, fetcher:9090, scheduler:9090]
```

Alert rules worth having:

- `newsgeister_admin_warnings > 0` for 15 minutes;
- `rate(newsgeister_http_requests_total{status="5xx"}[5m]) > 0.1`;
- `histogram_quantile(0.95, rate(newsgeister_http_request_duration_seconds_bucket{group="stream"}[5m])) > 0.5`;
- `time() - newsgeister_last_success_timestamp_seconds{task="backup"} > 93600`.

## Logs

- **Format.** One JSON object per line with `time`, `level`, `msg`, the request id and the attributes. `LOG_LEVEL` sets the threshold (`info` in production).
- **Redaction.** Every line passes `internal/redact` first, every value of it (strings, errors, groups, and any other value as it prints): addresses become `[address]`, URL query strings `?…`, keys and tokens `[secret]`, and a token route's path its pattern (`/reset-password/{token}`). A new route with a secret in its path goes into `redact.TokenRoutes` and the list in `errorTracking.ts`; a test fails until it does.
- **Retention:** journald keeps the logs for 14 days (`docs/how-to/deploy.md`).

Two warnings at start ("AI provider disabled") are written before the JSON logger exists and come out as plain text; they carry no personal data.

## Tests

`tests/feature/operations_test.go`:

- the warnings and `monitor:check` (one email, nothing more within the hour, "Cleared", and again after an hour);
- the metrics' groups, the token and the request counter;
- the scrubbing of a server error, with a local stand-in for the tracker receiving it (no address, cookie, token or body arrives), and a reset token in a failed request's path arriving as `/reset-password/{token}`;
- every `{token}`, `{code}` and `{hash}` route in `routes/web.go` known to `internal/redact`;
- log lines without an address or a key;
- the browser DSN in the page props and the CSP.

The browser's scrubbing is in `resources/js/lib/errorTracking.ts`.
