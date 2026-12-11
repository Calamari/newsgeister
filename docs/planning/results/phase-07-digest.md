# Phase 7 – Morning digest: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-07-digest.md`. How it works, how to run and test it: `docs/how-to/digest.md`. Troubleshooting: "My morning digest didn't come" in `docs/troubleshooting.md`. Architecture §9 and §10 are updated.

**No real email provider was used.** As in phases 5 and 6, mail went to the `log` mailer in the smoke run and to the mail fake in the tests. The HTML was looked at in Chromium (screenshots below), not in Gmail, Outlook or Apple Mail. Phase 8 sets up the provider, the bounce and complaint webhooks, and sends real digests to test inboxes.

## What was built

- **Opt-in.** Nobody gets a digest until they turn it on.
  - **Stream card**: shown once, on the first page of the stream, to people who haven't answered yet. Text: "Get your top stories every morning?", with *Turn on* and *No thanks*. *Turn on* saves 07:00, every day, 7 stories, in the browser's timezone (`POST /digest/offer`, UTC when the name isn't valid). Either answer removes the card for good. The card is an Inertia lazy prop, so "Show more" doesn't load it.
  - **Settings → Morning digest** (`/settings#digest`): on/off, the time (05:00 to 11:00 in 30-minute steps), every day or weekdays only, 5, 7 or 10 stories, and the timezone (a list of IANA names, filled in from `Intl` until one is saved, checked on the server). Under it, "Next one: tomorrow at 07:00, Europe/Berlin". A suppressed address is shown with its reason.
  - **Entitlement**: `MorningDigest` is in `domain.Plan`, true for both plans.
- **Tables** (migration `2026_12_22_000000`):
  - `digest_settings`: on/off, minute, weekdays only, stories, timezone, `next_digest_at` (UTC) with its local `next_digest_day`, and the suppression. A partial index serves the due query.
  - `digest_sends`: one row per person and local day (unique), with status `queued|sent|skipped|failed`, reason, counts, attempts, `covers_until`, error and sent time.
  - `items.ready_at`: when an item became ready, so "new since the last digest" is exact.
- **Schedule maths** (`internal/digest`, framework-free, table tests):
  - `Schedule.At` and `Next` for local time across daylight saving: a time in the spring-forward gap moves to the first minute after it, and a time that happens twice is taken once (the first).
  - Weekdays only; `Late` (3 hours); `When` for the "Next one" text.
  - The timezone database is compiled into the binaries (`time/tzdata`), so a host without `/usr/share/zoneinfo` still works.
- **Scheduler + job.** `digest:queue-due` runs every minute on one runner and claims up to 500 due people at a time (`FOR UPDATE SKIP LOCKED`). For each it inserts a `queued` row (`on conflict do nothing`) and moves `next_digest_at` to the next local morning. After the commit it pushes `digest.send` jobs on the new `digest` queue.
  - **The job** builds outside any transaction, then sends while holding the row (`FOR UPDATE`). It re-checks that the row is still `queued` and the digest still on, then records `sent`, `covers_until` and one impression per story (`meta.from=digest`).
  - **Late and lost jobs**: more than 3 hours late → `skipped late`. A row still `queued` after 15 minutes is queued again (lost job).
  - **Mailer errors** are retried with backoff (1, 5, 15, 30 min) within the 3 hours, then the digest is recorded as `failed mailer`. The stored error has the address replaced by `[address]`.
  - **Pruning**: `digest.Prune` removes rows older than 90 days, daily at 04:37.
- **Content** (`digest.Build`) uses the stream's own code: `stream.NewCandidates` (the stream's candidate query plus `ReadyAfter`), `rank.Rank` with the person's rules, filters and Settings thresholds, and `stream.Order` (the stream's `rank.Mix`, block size 7, at most 2 per source).
  - Candidates: stories ready since `covers_until` of the last digest, or the last 24 hours for the first one.
  - Left out: clusters the person opened or saved, and clusters that were in an earlier digest.
  - Why lines in English or German (`rank.WhyIn`).
  - "Recommended to you": the count of new unread inbox recommendations since the last digest, plus up to 3, passed through the inbox policy. Friends never change the list.
- **Impressions**: they count as shown. They don't count as read: `ReadClusters` ignores digest impressions, so the stream still shows those stories as new.
- **Nothing new**: with no new story and no new recommendation, no email; recorded as `skipped nothing_new`. Recommendations alone still send, with the subject "Your morning: 1 new recommendation from a friend".
- **The email** (`digest.Email`, `resources/views/mails/digest.html` and `.txt`):
  - HTML and text parts, in English or German (by the summary language).
  - Subject "Your morning: <top title> and 6 more", with the title cut at 80 characters.
  - Layout: tables, at most 600 px, one column below 480 px, no web fonts, no images, no tracking pixel, a preheader.
  - Per story: title link, source and time, the summary or excerpt, three signal bars with numbers ("not scored" when missing, "AI unsure" below the confidence threshold), and the Why line.
  - Footer: why they get it, "Change the time" (`/settings#digest`), Unsubscribe.
  - Headers: `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click`.
- **Email styles from tokens.** `go generate ./digest` (`scripts/emailstyle`) reads `resources/design-system/tokens.json` and writes `digest/email_style_gen.go`: colours with their references resolved, type and radii. `digest/style.go` turns them into inline styles and a `prefers-color-scheme: dark` block.
  - Tests fail when the generated file is stale, when a text colour is below WCAG AA in light or dark, or when a dark override is missing.
- **Links** (`internal/digest/links.go`, keys derived with HKDF from `EMAIL_HMAC_KEY`, one key per purpose):
  - **Story links** `/d/{token}` (user, item, day; HMAC-SHA256; throttled to 120 a minute).
    - In time and signed out, or signed in as that person: the link records an `open` with `meta.from=digest` and redirects.
    - Older than 14 days, or signed in as someone else: it redirects and records nothing.
    - Forged or altered: 404.
  - **Unsubscribe** `/digest/unsubscribe/{code}`: GET shows a page with a button; POST (outside CSRF, for one-click) turns the digest off.
- **Hook for phase 8**: `digest.SuppressFor(ctx, userID, reason)` turns the digest off and Settings says why; turning it on again clears it. Noted in the plan's phase 8 carry-overs.
- **Previews**:
  - `/dev/mail/digest` (local only, signed in): HTML, `?format=text`, `?language=de`; records nothing.
  - `make digest-preview handle=… [language=de]` sends through the log mailer.
  - `go run . digest:run [--at=RFC3339]` runs the scheduler once at a given time and sends in-process: the fake clock for trying DST by hand. Refused in production.
- **Components**: `resources/js/components/Digest.tsx` (`DigestOffer`, `DigestFields`), both listed on `/dev/components`. Pages: Stream (card), Settings (section), `DigestUnsubscribes/Show`. Only `@ds` components and tokens.
- **Tests**:
  - `internal/digest`: DST tables for Berlin and New York on both switch days, Kolkata, weekdays only, late, links, tokens with one spelling, timezone validation.
  - `digest`: style freshness, contrast, dark overrides.
  - `internal/rank`: German Why lines.
  - `tests/feature/digest_test.go` (19 tests): opt-in, the stream card, the stream's order across blocks and sources, rules/filters/opened/saved/friends, nothing new, recommendations alone, idempotency, late skip, DST through the scheduler with a fake clock (Berlin and New York weekdays), story links, unsubscribe and headers, escaping and German, the Why setting, off after queued, Settings, suppression, mailer retries, `digest:run`, and the dev preview.
  - `tests/feature/digest_concurrency_test.go`: 4 schedulers and 4 jobs at once on a committing database send one email.
  - `tests/feature/digest_bench_test.go`: the benchmarks below.

## Decisions taken without the product owner

1. **Scheduler + job + unique row, not a durable workflow per person.** The unique `(user_id, local_date)` row and the row lock give the idempotency. Changing the time is an update, and a lost job is found by a query. A workflow per person would keep 100,000 sleeping workflows and need a signal for every Settings change, with no gain in robustness. Architecture §10 now says so.
2. **The scheduler runs every minute**, not every 5. The due query with nobody due costs p95 0.7 ms, and a digest set to 07:00 goes out at 07:00, not up to 07:04.
3. **`next_digest_at` moves when the digest is queued, not after the send or skip.** Otherwise the next run, a minute later, would take the person again while their job waits. The unique row makes the move safe.
4. **The mail is sent inside the transaction that holds the row.** A second job (a retry, a duplicate, a lost-job re-queue) waits on the lock, then finds `sent`. The price is a database connection held during the mailer call (2 minutes at most, the job timeout), and a small window: if the commit fails after the provider took the mail, the retry sends it again. I took that over the opposite risk (marking it sent first and losing the email on a mailer error).
5. **Lost jobs**: a row `queued` for 15 minutes is queued again (for rows of the last 48 hours). A backlog longer than 15 minutes therefore adds duplicate jobs. They do nothing (the row is `sent`), but they double that part of the queue.
6. **Expired or someone else's story link still redirects**, recording nothing, instead of a 404. An old email's links keep working as links. A forged link is a 404.
7. **The unsubscribe code doesn't expire.** An unsubscribe link must keep working in old emails.
8. **Clusters from an earlier digest are left out too**, not only opened and saved ones. A story that gained a new member after a digest doesn't come back the next morning.
9. **Digest impressions don't count as read** for the stream's read clusters. The spec says they count as shown but not as read. The stream's own impressions keep their meaning.
10. **The email language is the summary language** (English or German). With no translation yet, the summary is shown in the article's language, as the stream does. Without any summary, the excerpt.
11. **The Why line follows "Show "Why?" on every tile"** (Settings → Ranking and signals). There is no other "Show Why?" setting.
12. **The stream card's *Turn on* uses the browser's timezone, or UTC** when the server doesn't know the name. Saving Settings without touching the digest section is not an answer to the card.
13. **`items.ready_at`** is a new column, set by `MarkReady`. `created_at` is when the item was fetched, which can be hours before it is ready.
14. **Email styles are generated into a committed Go file** (`go generate`), checked by a test for freshness, rather than read from the JSON at runtime. The binaries need no design files, and a token change shows up in review.
15. **One column below 480 px.** At 620 px the 600 px desktop view stacked the signal bars.
16. **The timezone database is compiled in** (`time/tzdata`, about 450 KB per binary). A slim container would otherwise refuse every timezone and the worker would fall back to UTC.
17. **The unsubscribe page is English only.** See the limitations.

## Smoke run results

The real binaries (`bin/web`, `bin/worker`, `schedule:work`) ran on the development database with the `log` mailer. The reader was @smoke_reader (27 sources, real feed data). Playwright at deviceScaleFactor 2.

1. **Stream card**: shown at the top of the stream. *Turn on* (browser timezone Europe/Berlin) → the card gone, and Settings said **"Next one: tomorrow at 07:00, Europe/Berlin"**.
2. **Due → sent**: `next_digest_at` set to now. The scheduler's `digest:queue-due` took about 5 ms; the worker's `digest.send` took 38 ms. The worker's log showed the mail "Your morning: Inflation Eased… and 6 more" (7 stories), and `events` had 7 impressions with `meta.from=digest`.
3. **Story link**: `curl` on a `/d/…` link from the email → 302 to the article, and an `open` with `meta.from=digest`.
4. **Forged link** (found by this smoke run, fixed in `cc8978d`): a token with the unused low bits of its last base64 character changed was accepted, recorded an open and redirected. Tokens are now decoded strictly, so each token has one spelling. After the fix and a rebuild, the altered link gave **404** and the real one 302. A test covers it.
5. **Unsubscribe**: GET showed the page and the digest stayed on. The button (POST) said "Done" and the digest was off. A one-click `curl -X POST` gave 200 "The morning digest is off."
6. **On again** in Settings at 07:30 → next 2026-12-12 06:30 UTC.
7. **Nothing new**:
   - The first attempt sent a second digest (2 stories) instead of skipping. The worker was still working the `enrich` queue and had made 8 Nature articles ready in those minutes. That was correct.
   - A third run, after the worker was stopped, sent the 4 stories made ready since.
   - Then, with nothing ready since, `digest:run` gave **`skipped nothing_new`**: no mail in the log, and `next_digest_at` moved to the next morning.
8. **DST by the fake clock**:
   - Setup: 07:30 Europe/Berlin, due 2027-03-27 06:30 UTC.
   - `digest:run --at=2027-03-27T06:30:30Z` → due 06:30 UTC (07:30 CET), next **2027-03-28 05:30 UTC**.
   - `--at=2027-03-28T05:29:30Z` → 0 due.
   - `--at=2027-03-28T05:30:30Z` → due 05:30 UTC (07:30 CEST), next 2027-03-29 05:30.
   - Both runs were `skipped nothing_new`, as expected: no stories exist in 2027.

   **Found by this step** (fixed in `a6dad44`, with a test that fails without the fix): `digest:run --at` in the future queued every row twice. The rows were stamped with the app clock, so the lost-job check took them for lost. No second email went out, but the command reported two sends.
9. **Preview**: `make digest-preview handle=mara language=de` → "Dein Morgen: How a small-town library became a repair café und 5 weitere" (6 stories) in the log. For @smoke_reader it said "Nothing new … no email would go out now", which was right.

Afterwards web, worker and scheduler were stopped. The smoke reader's rows stay in the development database.

**Observation**: two different New York Times articles with the same title (different URLs, not clustered) were both in the first digest. That is the dedup's behaviour (the stream shows both too), not the digest's.

| Screen | File |
| --- | --- |
| Stream card | [stream-card](phase-07/stream-card.png) |
| Settings, Morning digest | [settings-digest](phase-07/settings-digest.png) |
| Unsubscribe page | [unsubscribe](phase-07/unsubscribe.png) |
| Email, English, 600 px, light / dark | [light](phase-07/email-en-desktop-light.png) · [dark](phase-07/email-en-desktop-dark.png) |
| Email, English, 375 px, light / dark | [light](phase-07/email-en-phone-light.png) · [dark](phase-07/email-en-phone-dark.png) |
| Email, German, 600 px, light / dark | [light](phase-07/email-de-desktop-light.png) · [dark](phase-07/email-de-desktop-dark.png) |
| Email, German, 375 px, light / dark | [light](phase-07/email-de-phone-light.png) · [dark](phase-07/email-de-phone-dark.png) |

The email screenshots are the rendered output of a test fixture: 7 stories, one without signals, one title with `<b>& more</b>` to show the escaping, and two recommendations. They are not from the smoke reader's data, and were taken in Chromium with `prefers-color-scheme` light and dark.

## Benchmarks

This sandbox: 4 cores, 15 GB, Postgres 17 + pgvector in Docker (`shared_buffers` 128 MB). Database `newsgeister_digest_bench`: the stream benchmark's seed plus 20 sources (50 in all) and the people each benchmark needs. It was dropped afterwards.

| Benchmark | Result | Target |
| --- | --- | --- |
| **Build one digest** (50 subscriptions; 28,195 items ready in the last 24 h): ranking only | p50 128.8 ms, **p95 158.5 ms**, max 172.3 ms | p95 < 500 ms: **met** |
| The same, plus rendering the email | p50 130 ms, **p95 159.7 ms**, max 173.1 ms | p95 < 500 ms: **met** |
| **Due query**, 100,000 people with the digest on, 1,000 due, batches of 500 | p50 1.8–1.9 ms, **p95 3.2–3.9 ms**, max 7.4 ms | p95 < 50 ms: **met** |
| Due query, nobody due | p50 0.5 ms, **p95 0.7 ms**, max 1.0 ms | |

**Morning peak**: 1,000 people due in the same minute, each with the 50 sources. Database queue, one worker process with N job slots, log mailer.

| | 4 slots | 8 slots |
| --- | --- | --- |
| Queued (scheduler) | 50 ms | 39 ms |
| **Time to the last email** | **47.6 s** (21 per s) | **38.7 s** (25.8 per s) |
| One job | p50 185 ms, p95 253 ms, max 317 ms | p50 291 ms, p95 473 ms, max 700 ms |
| Transactions | 20,054 | 18,429 |
| Rows returned / fetched | 138.5 M / 86.6 M | 113.8 M / 101.4 M |
| Buffer hits / disk reads | 40.1 M / 437 k | 63.6 M / 178 k |
| Active connections | mean 8.3, max 12 | mean 11.6, max 16 |

**What 10,000 at 07:00 needs.** On this box one digest costs about 155 ms of machine time, and doubling the slots from 4 to 8 bought only 23 %: Postgres (same machine) is the limit, not the workers. At about 26 per second, 10,000 take **about 6.5 minutes**.
- That is well inside the 3-hour late limit, so nobody is skipped.
- But the last person's 07:00 digest arrives about 07:06.
- To get 10,000 out in about 2 minutes, plan on roughly **4× this capacity**, and the database must grow with it: for example 2–3 worker processes with 8 slots each, next to a database server with more cores than this sandbox. More slots on one box won't do it.

The load per digest is large: about 138,000 rows returned. Every build reads all of the person's candidates since the last digest (28,000 here, a busy seed) to rank them as the stream does.

**`GET /stream` unchanged.** I compared main and this branch on the same database and person over HTTP, p50/p95 in ms, with 0, 5 and 20 rules:

| Round | 0 rules | 5 rules | 20 rules |
| --- | --- | --- | --- |
| main 1 | 119 / 176 | 124 / 157 | 132 / 187 |
| branch 1 | 107 / 173 | 121 / 167 | 133 / 160 |
| main 2 | 110 / 158 | 119 / 141 | 137 / 168 |
| branch 2 | 112 / 156 | 126 / 149 | 137 / 173 |
| main 3 | 118 / 172 | 129 / 166 | 143 / 171 |

- The two are the same within the noise: the card is a lazy prop and the candidates query only gained an unused parameter.
- **Both miss** the stream's p95 budget on this container. The in-process rank right after seeding was p95 198.6 ms against its 150 ms target.
- That is the known GC tail, carried to phase 8, and not changed here.

## What the product owner should look at

1. **The email** (screenshots): layout, the signal bars, the Why line, the "Recommended to you" block and the footer, in light and dark. Also the subject wording, "Your morning: <title> and 6 more" and "Dein Morgen: … und 6 weitere".
2. **The stream card's wording** and that it shows once, at the top of the first page.
3. **The 3-hour late limit** and what a late morning means: skipped, not sent at noon.
4. **Recommendations alone send a digest** (the spec's rule). If someone has no new stories but a friend recommended something, they get an email with only that.
5. **An expired story link still goes to the article** (it just records nothing). Is that what you want, or a page saying the link expired?
6. **The morning peak numbers.** 10,000 people at the same minute need more database than this sandbox to arrive within a couple of minutes (above).
7. **The unsubscribe page is English only.**

## How to test it

1. **Locally**:
   ```sh
   make start && go run . migrate
   make dev            # web, worker (with the digest queue), Vite
   make scheduler      # digest:queue-due every minute
   ```
   - Sign in. The stream shows the card: *Turn on*.
   - Make it due with `update digest_settings set next_digest_at = now() at time zone 'utc' where user_id = …`.
   - The worker's log shows the email within a minute. Open a story link from it, then the unsubscribe link.
2. **Preview**: `make digest-preview handle=mara [language=de]`, or `/dev/mail/digest` (`?format=text`, `?language=de`) while signed in, with `APP_ENV=local`.
3. **Fake clock**: `go run . digest:run --at=2027-03-28T05:30:30Z` (the DST example is in the how-to).
4. **Tests** (no internet; mail goes to the fake):
   ```sh
   go test ./internal/digest ./internal/rank ./digest
   go test ./tests/feature -run 'Digest|Recommendation'
   go test -race ./digest ./internal/digest ./tests/feature -run 'Digest'
   ```
5. **Benchmarks**: "Benchmarks" in `docs/how-to/digest.md` (needs the stream benchmark's database).

Checks run before this report, on the final commits:
- `make lint` and `make test` pass.
- `npm run check` and `npm run build` pass.
- `go test -race -count=1` passes on `digest`, `internal/digest`, `internal/rank` and the feature tests for digest, stream and settings.
- **CI "Binaries start"**: run from a clean `git archive HEAD` copy with only the workflow's environment (`DATABASE_URL` to a fresh database, `AWS_BUCKET`, `EMAIL_HMAC_KEY`, no `APP_ENV`, so production). It ran gofmt, `go vet`, the internal-imports check, and the four binaries. Migrate ran 37 migrations, including the digest tables. Then `fetcher --once`, `eval`, `queue:ping`, and `worker --stop-when-empty` received the ping. The Mollie test key was refused as before. **No new required configuration.**
- **Clean checkout** (`git archive HEAD`, no `.env`, fresh database): `npm ci`, `npm run build`, `npm run types:check`, `go vet ./...` and `go test -count=1 ./...` pass.
- Every temporary database was dropped by name, and every process I started was stopped.

## Known limitations and follow-ups

- **No real email provider and no real mail clients.** The HTML follows email-client rules (tables, inline styles, no web fonts, an MSO wrapper), but it was only seen in Chromium. Phase 8 should send it to Gmail, Outlook (desktop and web) and Apple Mail, light and dark, and check that `List-Unsubscribe-Post` works with the provider.
- **Bounces and complaints**: `digest.SuppressFor` exists and is tested; nothing calls it yet (phase 8 webhooks).
- **Possible duplicate**: if the database commit fails after the provider accepted the mail, the retry sends the digest again (decision 4).
- **Lost-job re-queue during a long backlog** adds no-op duplicate jobs after 15 minutes (decision 5).
- **The unsubscribe page is English only.** It was not translated. The code names the person, so their summary language could pick the page's language.
- **A summary in the article's language** appears when the translation isn't made yet, as on the stream.
- **Two articles with the same title** from one source can both appear (dedup, not digest).
- **The recommendation count** counts every unread, unblocked recommendation since the last digest. The up to 3 listed also pass the inbox policy, so in a rare case the count can be higher than what the inbox shows.
- **The build reads every candidate since the last digest** (about 138,000 rows returned per digest on the busy seed). Fine at 1,000 a minute here. For 10,000 at once, a pre-filter on the score or a shared candidate pass per source would cut the database load.
- **The stream's p95 tail** misses its budget on this container, on main as on this branch (phase 8).
- **The "Show "Why?" on every tile" setting** also decides the email's Why lines. A separate setting would be one more field.

## Review findings and fixes
