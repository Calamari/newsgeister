# Between phases 7 and 8 – Admin overview, jobs panel, pluggable mailers, build tool update (spec)

**Goal:** four small things the product owner asked for while phase 7 was built:
- the admin area gets a front page and a way to see the jobs;
- local email can be seen in Mailpit;
- mail providers can be plugged in;
- `make setup` runs without deprecation warnings.

**Read first:**
- `AGENTS.md`;
- `docs/how-to/local-setup.md` (services, queues, workers);
- `docs/troubleshooting.md`;
- the phase 5 invite mail and the phase 7 digest outbox (headers, stable email IDs);
- the existing admin pages (sources, labels, label merges, reports, people, costs, eval);
- the design system READMEs of `StatTile`, `DataTable`, `StatusBadge`, `Card` and `PageHeader`;
- the Laravel Go skills for mail and queues.

## 1. Build tool update (no more yuku warnings)
- `npm ci` warns that `yuku-core` and `yuku-parser` are deprecated. They come from `vite@npm:@voidzero-dev/vite-plus-core@8.3.8001`, which `vite-plus` 1.8.0 pins.
- Update `vite-plus` to the current release (1.10.0 at the time of writing) and the `vite` alias and override to the core version it expects (8.4.2000). That core uses the merged `yuku` package.
- Regenerate `package-lock.json`. `npm ci` must print no deprecation warnings. If any warnings remain, say which ones and why.
- The new formatter and linter versions may change formatting or report new problems. Fix them in the same change, as their own commit.
- `npm run types:check`, `npm run check`, `npm run build`, `make components` and the dev server must all work.

## 2. Pluggable mailers
Laravel Go v0.3 has `resend`, `ses`, `log` and `failover`, but no SMTP mailer. Locally, mail only reaches the worker log, while Mailpit runs unused.

- **SMTP mailer.**
  - Use `net/smtp` or a well-used package. Configure it with `MAIL_HOST`, `MAIL_PORT`, `MAIL_USERNAME`, `MAIL_PASSWORD` and `MAIL_ENCRYPTION` (`tls`, `starttls` or `none`).
  - It sends a proper MIME message: HTML and text parts, Reply-To, and custom headers (`List-Unsubscribe`, `List-Unsubscribe-Post`). Message-ID comes from the email ID, so the digest outbox and invite IDs stay stable.
  - Locally it points at Mailpit (`127.0.0.1:1125`, no TLS) and is the default in `.env.example`. Every email (account mail, invites, receipts, digests) then shows in the Mailpit UI at http://127.0.0.1:8125 with its headers.
  - In production it requires `tls` or `starttls`, and refuses `localhost`, `127.0.0.1` and the Mailpit port.
  - Many providers offer SMTP, EU ones included, so this covers them without code.
- **One file per API provider.**
  - Add a small registry: a driver name maps to a transport and is registered at boot. Each driver reads its own `MAIL_<DRIVER>_*` config.
  - Keep the framework's `resend`, `ses`, `log` and `failover` working through it.
  - Write `docs/how-to/mail.md`. It covers:
    - choosing a provider;
    - SMTP versus API;
    - adding a driver, using a short example that follows the shape of an existing one;
    - which providers honour an idempotency key (this matters for the digest outbox; see phase 7);
    - testing locally with Mailpit.
  - The product owner mentioned "eusend". No public documentation was found for it. If the builder finds its official docs and it has an HTTP API, add the driver from those docs. Otherwise SMTP covers it. Don't guess at an API.
- **Tests.**
  - A fake SMTP server (in-process) checks the envelope, the MIME structure, the headers, Message-ID, TLS refusal in production, and auth.
  - An httptest server checks any API driver.
  - Never send real mail.
- **Docs.** Update `local-setup.md` (Mailpit now receives mail; the services table), troubleshooting ("I don't see the email": mailer, worker, Mailpit), and `.env.example`.

## 3. Admin overview (`/admin`)
- `/admin` no longer gives a 404. It shows one tile per admin page (sources, labels, reports, people, costs, eval or curation, jobs). Each tile has a headline number and links to its page.
- On top, warnings for anything that needs attention:
  - a queue whose oldest waiting job is older than a threshold;
  - failed jobs in the last 24 h;
  - failing sources;
  - open reports;
  - failed refunds or duplicate-subscription flags (phase 6);
  - digest sends that failed today (phase 7).
- The admin pages share one navigation, with Overview first.
- Admin only (404 for everyone else). Built from the design system.

## 4. Jobs panel (`/admin/jobs`)
- **Per queue** (all queues from `local-setup.md`): waiting, running (reserved), delayed (`available_at` in the future), the age of the oldest waiting job, and done in the last hour and 24 h, if that can be read cheaply. If it can't, say so and leave it out rather than add tracking that costs on every job.
- **Running now:** job name, queue, attempt, started, running for. Long runners are highlighted against the job's timeout.
- **Failed jobs:** time, job name, queue, and the first line of the error with addresses redacted (reuse `RedactAddresses` from phase 7). Actions: Retry and Forget, plus "Retry all for this queue" with a confirmation. CSRF-protected, throttled, and written to the application log with the admin's handle.
- **Scheduler:** the last run of each scheduled task, if Laravel Go records it. If not, add a cheap heartbeat row per task, or leave it out and record why.
- **Never show job payloads.** They can hold encrypted addresses or personal data. Show only the job name and ids known to be safe.
- **Live:** the page reloads its data every 5 s (an Inertia partial reload) while the tab is visible, and pauses when hidden.
- Admin only (404 for everyone else). Built from the design system: `StatTile`, `DataTable`, `StatusBadge`. Any new component goes on `/dev/components`.

## Tests
- Non-admins get 404 on `/admin` and `/admin/jobs`, and on the Retry/Forget actions.
- The jobs page never contains payload text. Seed a job whose payload holds a marker string and check that it is absent from the HTML and the Inertia props.
- Retry and Forget work, and the counts per queue are right: waiting, running, delayed, failed.
- The overview warnings appear when their condition is met and disappear when it isn't.
- The mailer tests from §2.

## Benchmarks
- `/admin/jobs` with 100k waiting jobs across queues and 10k failed jobs: p95 < 100 ms.
- `/admin` overview: p95 < 100 ms on the realistic seeds from earlier phases.

## Done when
- `make setup` / `npm ci` shows no deprecation warnings.
- Locally, signing up, an invite and a digest preview all show up in Mailpit with the right headers.
- `/admin` and `/admin/jobs` work with live data. Screenshots go in `docs/planning/results/phase-07a/`.
- `docs/planning/results/phase-07a-admin-mail.md` follows the earlier result files' format, ending with an empty "Review findings and fixes" section.
