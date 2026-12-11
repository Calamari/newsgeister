# Phase 7 – Morning digest: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-07-digest.md`. How it works, how to run and test it: `docs/how-to/digest.md`. Troubleshooting: "My morning digest didn't come" in `docs/troubleshooting.md`. Architecture §9 and §10 are updated.

**No real email provider was used.** As in phases 5 and 6, mail went to the `log` mailer in the smoke run and to the mail fake in the tests. The HTML was looked at in Chromium (screenshots below), not in Gmail, Outlook or Apple Mail. Phase 8 sets up the provider, the bounce and complaint webhooks, and sends real digests to test inboxes.

## What was built

- **Opt-in.** Nobody gets a digest until they turn it on.
  - **Stream card**: shown once, on the first page of the stream, to people who haven't answered yet. Text: "Get your top stories every morning?", with *Turn on* and *No thanks*. *Turn on* saves 07:00, every day, 7 stories, in the browser's timezone (`POST /digest/offer`, UTC when the name isn't valid); the toast names the timezone, says when it fell back to UTC, and links to Settings. Either answer removes the card for good. The card is an Inertia lazy prop, so "Show more" doesn't load it.
  - **Settings → Morning digest** (`/settings#digest`): on/off, the time (05:00 to 11:00 in 30-minute steps), every day or weekdays only, 5, 7 or 10 stories, and the timezone (a list of IANA names, filled in from `Intl` until one is saved, checked on the server). Time, timezone, days and stories are disabled while it is off. Under it, "Next one: tomorrow at 07:00, Europe/Berlin". A suppressed address is shown with its reason. Saving without changing the time, days or timezone keeps the next digest, even a due one.
  - **Entitlement**: `MorningDigest` is in `domain.Plan`, true for both plans.
- **Tables** (migrations `2026_12_22_000000`, and from the review `2026_12_23_000000` and `000001`):
  - `digest_settings`: on/off, minute, weekdays only, stories, timezone, `next_digest_at` (UTC) with its local `next_digest_day`, and the suppression. A partial index serves the due query.
  - `digest_sends`: one row per person and local day (unique), with status `queued|sending|sent|skipped|failed`, reason, counts, attempts, `covers_until`, the outbox (`email`, `delivering_until`), error and sent time. A partial index on `(due_at)` of queued and sending rows serves the sweeps.
  - `digest_link_hits`: the story links' hits of the last day, to tell a mail scanner from a reader.
  - `items.ready_at`: when an item became ready, so "new since the last digest" is exact; a covering index `items_source_ready_index` finds the new ones.
- **Schedule maths** (`internal/digest`, framework-free, table tests):
  - `Schedule.At` and `Next` for local time across daylight saving: a time in the spring-forward gap moves to the first minute after it, and a time that happens twice is taken once (the first).
  - Weekdays only; `Late` (3 hours); `When` for the "Next one" text.
  - The timezone database is compiled into the binaries (`time/tzdata`), so a host without `/usr/share/zoneinfo` still works.
- **Scheduler + job.** `digest:queue-due` runs every minute on one runner and claims up to 500 due people at a time (`FOR UPDATE SKIP LOCKED`). For each it inserts a `queued` row (`on conflict do nothing`) and moves `next_digest_at` to the next local morning. After the commit it pushes `digest.send` jobs on the new `digest` queue.
  - **The job is an outbox** (since the review): it builds and renders outside any transaction; one transaction then locks the person's digest and the row, checks the row is still `queued`, reads the settings again (on, entitled, sending that day), stores the rendered email with an ID derived from the row, marks it `sending` and records `covers_until` and one impression per story (`meta.from=digest`). After the commit, with nothing held, it delivers the stored email and marks the row `sent`. Retries and the sweep deliver the same email under the same ID (Resend's `Idempotency-Key`).
  - **Late and lost jobs**: 3 hours after its time a row still `queued` is `skipped late`, one still `sending` is `failed mailer`. The sweep queues again a `queued` row (or a `sending` one without a failure or lease) after 15 minutes, and a `sending` row after a failure after 40 minutes, longer than the longest backoff.
  - **Mailer errors** are retried with backoff (1, 5, 15, then every 30 minutes) within the 3 hours; every failed delivery counts in `attempts`. The stored error has anything shaped like an address replaced by `[address]`.
  - **Pruning**: `digest.Prune`, daily at 04:37, closes rows left open two days, drops link hits older than a day and rows older than 90 days.
  - **Workers**: `worker digest` works the `digest` queue alone with 2 job slots (production); `make worker` keeps it in the all-queues list.
- **Content** (`digest.Build`) uses the stream's own code: `stream.NewCandidates` (the stream's candidate query plus `ReadyAfter`), `rank.Rank` with the person's rules, filters and Settings thresholds, and `stream.Order` (the stream's `rank.Mix`, block size 7, at most 2 per source).
  - Candidates: clusters with a story ready since `covers_until` of the last digest, or the last 24 hours for the first one, whole, so each comes with the story the stream picks for it. Stories the stream showed (seen, not opened) come after the unseen ones, as on the stream.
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
  - **Story links** `/d/{token}` (user ID, item ID and the link's expiry; HMAC-SHA256). Every valid link redirects.
    - In time and signed out, or signed in as that person, on a GET: the link records an `open` with `meta.from=digest`.
    - Recorded nothing: older than 14 days, signed in as someone else, a deleted account, `HEAD`/`OPTIONS`, a scanner burst (3 or more links of one digest within 2 s, whose opens are taken back), more than 120 links a minute from one client.
    - Forged, altered, or with any character outside `A-Za-z0-9-_` and the separator: 404.
  - **Unsubscribe** `/digest/unsubscribe/{code}`: GET shows a page with a button, in English or German; POST (outside CSRF, for one-click) turns the digest off. 10 a minute per code, 600 a minute per client.
- **Hook for phase 8**: `digest.SuppressFor(ctx, userID, reason)` turns the digest off and Settings says why; turning it on again clears it. Noted in the plan's phase 8 carry-overs.
- **Previews**:
  - `/dev/mail/digest` (local only, signed in): HTML, `?format=text`, `?language=de`; records nothing.
  - `make digest-preview handle=… [language=de]` sends through the log mailer.
  - `go run . digest:run [--at=RFC3339]` runs the scheduler once at a given time and sends in-process: the fake clock for trying DST by hand. It and `digest:preview` run only with `APP_ENV=local` or `testing`.
- **Components**: `resources/js/components/Digest.tsx` (`DigestOffer`, `DigestFields`), both listed on `/dev/components`. Pages: Stream (card), Settings (section), `DigestUnsubscribes/Show`. Only `@ds` components and tokens.
- **Tests**:
  - `internal/digest`: DST tables for Berlin and New York on both switch days, Kolkata, weekdays only, late, links, tokens (strict base64 bits, and since the review only URL characters), timezone validation, address redaction; every sending day once for three years; `DIGEST_EXHAUSTIVE=1` adds a minute-by-minute check of every system timezone for two years (about 10 s).
  - `digest`: style freshness, contrast, dark overrides.
  - `internal/rank`: German Why lines.
  - `tests/feature/digest_test.go` (19 tests): opt-in, the stream card, the stream's order across blocks and sources, rules/filters/opened/saved/friends, nothing new, recommendations alone, idempotency, late skip, DST through the scheduler with a fake clock (Berlin and New York weekdays), story links, unsubscribe and headers, escaping and German, the Why setting, off after queued, Settings, suppression, mailer retries, `digest:run`, and the dev preview.
  - `tests/feature/digest_concurrency_test.go`: 4 schedulers and 4 jobs at once on a committing database send one email.
  - `tests/feature/digest_review_test.go` (14 tests): the review's findings, below.
  - `tests/feature/digest_bench_test.go`: the benchmarks below.

## Decisions taken without the product owner

1. **Scheduler + job + unique row, not a durable workflow per person.** The unique `(user_id, local_date)` row and the row lock give the idempotency. Changing the time is an update, and a lost job is found by a query. A workflow per person would keep 100,000 sleeping workflows and need a signal for every Settings change, with no gain in robustness. Architecture §10 now says so.
2. **The scheduler runs every minute**, not every 5. The due query with nobody due costs p95 0.7 ms, and a digest set to 07:00 goes out at 07:00, not up to 07:04.
3. **`next_digest_at` moves when the digest is queued, not after the send or skip.** Otherwise the next run, a minute later, would take the person again while their job waits. The unique row makes the move safe.
4. ~~The mail is sent inside the transaction that holds the row.~~ **Replaced in the review by the outbox** (coordinator's decision, below). The original claim that a second job "finds `sent`" was wrong: any failure after the provider took the email rolled the row back to `queued`, so every retry sent another copy, and the window was not small (the impressions insert, the commit, a worker killed mid-call).
5. **Lost jobs**: a row `queued` for 15 minutes is queued again (for rows of the last 48 hours). A backlog longer than 15 minutes therefore adds duplicate jobs. They do nothing (the row is `sent`), but they double that part of the queue. ~~Mailer errors back off 1, 5, 15, 30 minutes~~: the original said so, but the lost check re-queued a failed row after 15 minutes, ahead of the backoff; since the review a row whose delivery failed waits 40 minutes, longer than the longest backoff.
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
17. ~~The unsubscribe page is English only.~~ Since the review it is in English or German, after the person's summary language.

## Smoke run results

The real binaries (`bin/web`, `bin/worker`, `schedule:work`) ran on the development database with the `log` mailer. The reader was @smoke_reader (27 sources, real feed data). Playwright at deviceScaleFactor 2.

1. **Stream card**: shown at the top of the stream. *Turn on* (browser timezone Europe/Berlin) → the card gone, and Settings said **"Next one: tomorrow at 07:00, Europe/Berlin"**.
2. **Due → sent**: `next_digest_at` set to now. The scheduler's `digest:queue-due` took about 5 ms; the worker's `digest.send` took 38 ms. The worker's log showed the mail "Your morning: Inflation Eased… and 6 more" (7 stories), and `events` had 7 impressions with `meta.from=digest`.
3. **Story link**: `curl` on a `/d/…` link from the email → 302 to the article, and an `open` with `meta.from=digest`.
4. **Forged link** (found by this smoke run, fixed in `cc8978d`): a token with the unused low bits of its last base64 character changed was accepted, recorded an open and redirected. Tokens are now decoded strictly. (Not "one spelling" yet, as this said: the decoder still skipped line breaks, so `%0A` inside a token was accepted. Fixed in the review, `912b3aa`.) After the fix and a rebuild, the altered link gave **404** and the real one 302. A test covers it.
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

Afterwards web, worker and scheduler were stopped. (The smoke reader's rows stayed in the development database then; the review's smoke run below removed them and reset the password.)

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

**Morning peak**: 1,000 people due in the same minute, each with 30 of the 50 sources. Database queue, one worker process with N job slots, and the mail fake (no latency at all; the original said "log mailer", which was wrong). See the review's numbers below for 2 slots and a 300 ms mailer.

| | 4 slots | 8 slots |
| --- | --- | --- |
| Queued (scheduler) | 50 ms | 39 ms |
| **Time to the last email** | **47.6 s** (21 per s) | **38.7 s** (25.8 per s) |
| One job | p50 185 ms, p95 253 ms, max 317 ms | p50 291 ms, p95 473 ms, max 700 ms |
| Transactions | 20,054 | 18,429 |
| Rows returned / fetched | 138.5 M / 86.6 M | 113.8 M / 101.4 M |
| Buffer hits / disk reads | 40.1 M / 437 k | 63.6 M / 178 k |
| Active connections | mean 8.3, max 12 | mean 11.6, max 16 |

**What 10,000 at 07:00 needs** (as first written; superseded by the review's numbers below, which add a real mailer's latency and the stream's cost). On this box one digest costs about 155 ms of machine time, and doubling the slots from 4 to 8 bought only 23 %: Postgres (same machine) is the limit, not the workers. At about 26 per second, 10,000 would take about 6.5 minutes with an instant mailer; it did not count what 8 slots do to the stream (p95 633 ms, below) or a provider's 300 ms.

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
6. **The morning peak numbers.** With the stream kept fast (2 slots), 10,000 people at the same minute get their digest 15 to 40 minutes late on this box (review section). Is that acceptable, or should times be spread, or the database grow?
7. **Scanner handling and half weight** for digest opens (review section): the thresholds (3 links within 2 s) are guesses, to be checked against real traffic in phase 8.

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
- **Duplicates depend on the provider's idempotency.** The outbox delivers again under the same ID; Resend takes it as its idempotency key (for 24 hours). SES has no such key: with SES a redelivery after an accepted send would still be a second email. Phase 8 picks the provider.
- **Lost-job re-queue during a long backlog** adds no-op duplicate jobs after 15 minutes (decision 5).
- **The unsubscribe page's frame** (the guest navigation) stays English; the page itself is in the person's language.
- **A summary in the article's language** appears when the translation isn't made yet, as on the stream.
- **Two articles with the same title** from one source can both appear (dedup, not digest).
- **The recommendation count** counts every unread, unblocked recommendation since the last digest. The up to 3 listed also pass the inbox policy, so in a rare case the count can be higher than what the inbox shows.
- **The build reads every candidate since the last digest** (about 200,000 rows returned per digest on the busy seed). With 2 slots the stream stays under 250 ms, but 10,000 at once take 15 to 40 minutes on this box. A pre-filter on the score or a shared candidate pass per source would cut the database load; reading the stream's ranking cache was not used, since it is rarely fresh at 07:00 and holds only the first pages.
- **Picking each cluster's story as the stream does costs** about 20 to 40 ms per digest on a usual morning (the whole clusters are read); back after days away it costs nothing (the check is skipped).
- **The stream's p95 tail** misses its budget on this container, on main as on this branch (phase 8).
- **The "Show "Why?" on every tile" setting** also decides the email's Why lines. A separate setting would be one more field.

## Review findings and fixes

An independent review found 4 major issues, 8 minor ones and 10 nits, and no blocker. All are fixed. The reviewer's reproductions are kept as regression tests under proper names, most in `tests/feature/digest_review_test.go`. The ones I re-checked against the old code fail without their fix: m1, m3, n9, HEAD and the burst, by reverting the fix. The others are the reviewer's reproductions, which failed on `7b95b72`.

Commits: `912b3aa`, `f0db19a`, `1429425`, `00b8b49`, `5206afc`, `1f569b6`, `8b05e2c`, `90abc1e`, `857d75e`, `87fe28a`, `1564040`, `b53bd16` (tests), `57eebbd` (benchmarks), `48a1593` (docs).

### Decided by the coordinator

- **Outbox with stable IDs.** Render once, store the email and mark the row `sending` with the impressions in one transaction, then deliver after the commit with an ID derived from the row. A sweep redelivers under the same ID. After 3 hours a row still sending is `failed`, not `skipped late`. No connection or lock is held during the provider call.
- **Scanner handling and half weight.**
  - HEAD and OPTIONS redirect but record nothing.
  - 3 or more links of one digest within 2 s are a scanner: none of them counts, and opens already recorded are taken back.
  - Digest opens count half in source affinity. They stay whole for read, Stats and the next digest.
- **2 job slots** for the digest worker by default.
- **The stream's read-state ordering** in the digest.
- **`digest:preview` and `digest:run` in local and testing only.**
- **Unsubscribe limited per code** (10 a minute), with a 600-a-minute cap per client. Story links over their limit still redirect.

### Findings → fix → test

| # | Finding | Fix | Test |
| --- | --- | --- | --- |
| M1 | The email was sent inside the transaction. Any failure after the provider took it (impressions, commit) rolled the row back, and every retry sent another copy (R2). A slow provider held a connection and a row lock. | Outbox (`f0db19a`). One claim transaction: lock, still `queued`, settings re-read, rendered email stored with `emailID(row)`, `sending`, impressions. Then deliver with nothing held, under a 3-minute lease, and mark `sent`. Retries and the sweep deliver the stored email under the same ID. `attempts` counts every failed delivery. After 3 h: `failed mailer`. | `TestAFailureAfterTheProviderTookTheDigestSendsOneEmail` (one email when marking it sent fails); `TestAProviderThatHangsHoldsNoTransaction` (no `idle in transaction`, no row lock while the provider hangs); `TestTheSweepRedeliversWithTheSameIDAndLeavesTheBackoffAlone`; `TestAMailerErrorIsRetriedWithinTheWindowThenRecorded` (updated) |
| M2 | The lost-job query read every row of the last 48 hours. | Partial index `digest_sends_open_index on digest_sends (due_at) where status in ('queued','sending')`. | `TestDigestLostQueryBenchmark`: 3,001,000 rows. With the index: index scan, 0.39 ms execution, `LostDigests` p95 12.3 ms (it updates 500 rows). Without it: seq scan, 313 ms. |
| M3 | Story links recorded opens on HEAD and for link scanners. | HEAD and OPTIONS redirect only. `digest_link_hits` plus `DigestLinkOpen`, under a per-person lock: a burst of 3 or more links of the same digest within 2 s takes the burst's opens back. Digest opens weigh 0.5 in `SourceAffinities`. Taste learns only from votes. Documented in the how-to. | `TestStoryLinksCountReadersNotScanners` (HEAD; one open, then a second 3 s later, count; a burst of 5 doesn't); `TestADigestOpenCountsHalfForTheSource` |
| M4 | A burst of digests slowed /stream for everyone. `--concurrency=8` was recommended. | `worker digest`: the digest queue alone, 2 slots by default (`90abc1e`). The docs and help say so. The 8-slot advice is gone and the trade-off is measured. Per-digest work: whole clusters are skipped when back after days away; covering index `items_source_ready_index`. | `cmd/worker` `TestArguments`. Peak benchmark with /stream measured meanwhile (below): 2 slots give /stream p95 243 ms (target < 250 ms). |
| m1 | The digest ignored the stream's read state. | `stream.Order(stories, read, n)` is shared: seen-but-not-opened goes after unseen, then the mix. | `TestTheDigestPutsWhatTheStreamShowedAfterTheUnseen` (R5) |
| m2 | The lost check re-queued a row in backoff after 15 minutes (R4). | Only rows without a failure count after 15 minutes. A `sending` row after a failure counts after 40 minutes, longer than the longest backoff (30 minutes). | `TestTheSweepRedeliversWithTheSameIDAndLeavesTheBackoffAlone` |
| m3 | Saving Settings dropped a due, unclaimed digest (R6). | `Save` keeps `next_digest_at` while time, days and timezone are unchanged. | `TestSavingSettingsWhileTheDigestIsDueKeepsIt` |
| m4 | Unsubscribing during the build still sent. | The claim re-reads the settings under the digest lock: `skipped off`. | `TestUnsubscribingWhileTheDigestIsBuiltStopsIt` (committing; the unsubscribe waits on the lock) |
| m5 | A link from a deleted account gave 500. | It redirects and records nothing. A failure to record is logged and still redirects. | End of `TestStoryLinksCountReadersNotScanners` (R3) |
| m6 | The commands were refused only in production. | `developmentOnly`: local and testing only, so staging is refused too. | `TestTheDigestCommandsRunOnlyLocallyAndInTests` (both commands, production and staging) |
| m7 | `/d/` over its limit answered 429. Unsubscribe was limited per IP. | `/d/` always redirects; over 120 a minute it only stops recording. Unsubscribe: 10 a minute per code, plus a 600-a-minute cap per client. | `TestAStoryLinkOverItsLimitStillRedirects`; `TestUnsubscribesAreLimitedPerCodeNotPerAddress` (30 people from one IP all pass; the 11th use of one code is 429) |
| m8 | The peak ran with a zero-latency fake that the result called "log mailer". | `DIGEST_BENCH_MAIL_LATENCY`: 0 and 300 ms. The result file is corrected. | `TestDigestPeakBenchmark` (below) |
| n1 | A token with `%0A` was accepted. | Characters outside `[A-Za-z0-9_-]` and the separator are refused before decoding, for unsubscribe codes too (`912b3aa`). | `TestTokensRefuseLineBreaksAndForeignCharacters`; the `%0A` request in `TestStoryLinksCountReadersNotScanners` |
| n2 | The docs said the token carries the day. | The how-to now says user ID, item ID and expiry. Sequential IDs are acceptable, and it says why. | (docs) |
| n3 | Line breaks from feeds broke the text part. | `oneLine` on title, source, summary, Why and recommendations. | `TestTheEmailPutsEachFieldOnOneLine` |
| n4 | Dead `digestChoiceDefault`. | Removed. | — |
| n5 | This heading was empty. | Filled. | — |
| n6 | Days and Stories stayed active while the digest was off. | A frameless `<fieldset disabled>` (`app-switchable`). Its segmented buttons look disabled. | Smoke run: Playwright found "Weekdays only" and "10" disabled while off ([off](phase-07/settings-digest-off.png)) |
| n7 | The Turn on toast didn't name the timezone. | "The morning digest is on, at 07:00 Europe/Berlin time." or "… 07:00 UTC: your browser didn't tell us your timezone.", plus a "Change it in Settings" link (`Notice` `link`). | `TestTurnOnSaysWhichTimezone`; [toast](phase-07/turn-on-toast.png) |
| n8 | German copy. | "von einem Freund" for one recommendation. Short months "Jan.", "März", "Mai", "Sept." The unsubscribe page in English or German. | `TestGermanCopy`; `TestTheUnsubscribePageSpeaksThePersonsLanguage`; [German page](phase-07/unsubscribe-de.png) |
| n9 | A cluster came with its new item, not the stream's pick. | Candidates are whole clusters with a new item, so `bestOfClusters` picks as on the stream. | `TestTheDigestPicksEachClustersStoryAsTheStreamDoes` |
| n10 | Redaction matched the exact address only. | `RedactAddresses`: anything shaped like an address, any case, IDN and punycode. | `TestRedactAddressesTakesEveryAddressShape`; the upper-case address in `TestAMailerError…` |

The DST brute-force check from the review is kept behind a flag. `DIGEST_EXHAUSTIVE=1 go test ./internal/digest -run Exhaustive` checks every one of the 498 system timezones minute by minute for two years, in 9 to 10 s. `TestNextGivesEverySendingDayOnceForThreeYears` runs every time (0.2 s).

### Corrected claims

- **Decision 4 and the job description.** These said the mail was sent holding the row and a second job "finds `sent`". That is replaced by the outbox. The old wording hid R2.
- **Line 22**, "re-checks … then records `sent`". This is now the claim transaction, then delivery.
- **"Tokens with one spelling."** Line breaks were still accepted (n1).
- **"Log mailer" in the peak.** It was the zero-latency mail fake.
- **Decision 5's backoff.** The lost check ran ahead of the 15- and 30-minute waits (m2). The backoff stays at 30 minutes after the fourth retry.
- **The deleted-account link.** It answered 500, not a redirect (m5).
- **The token contents.** User ID, item ID and expiry, not "the day".

### Benchmarks (review round)

Same sandbox (4 cores, Postgres 17 in Docker, `shared_buffers` 128 MB), fresh database `newsgeister_p7fix_bench` (dropped afterwards). The stream benchmark's seed gave rank p95 190 ms right after seeding: this box was a little slower than in the review (170 ms).

**The reviewer's measurements** (branch at `7b95b72`):

| Measurement | Result |
| --- | --- |
| Build + render, 50 subscriptions | p95 164 ms |
| Build + render, 200 subscriptions (53,721 ready) | p95 261 ms |
| 14 days away, 50 / 200 subscriptions | p95 271 / 493 ms |
| Digest build benchmark | p95 198 ms |
| Due query / nobody due | p95 4.9 / 0.9 ms |
| Peak, 0 ms mailer, 4 slots / 8 slots | 40.9–49.3 s / 33.4–42.2 s |
| Peak, 300 ms mailer, 8 slots | 59.8 s, idle-in-transaction connections mean 5.2, max 8 |
| /stream A/B, main vs branch | p95 140–186 ms |

**Re-measured after the fixes:**

| Build + render (40 runs, p50 / p95) | Usual morning | 14 days away |
| --- | --- | --- |
| 50 subscriptions (28,200 ready in 24 h, 83,340 in the window) | 151 / **180 ms** | 175 / **223 ms** |
| 200 subscriptions (53,800 ready, 158,340 in the window) | 261 / **314 ms** | 323 / **568 ms** |

- Before the away shortcut, the same runs gave 535 ms and 779 ms for away.
- A/B of the whole-cluster read (n9) on a usual morning: it costs about 20–40 ms (p50 105 → 147 ms at 50 subscriptions, 187 → 263 ms at 200).
- Due query: p95 2.9 ms with 1,000 due, 0.7 ms with nobody due.
- Lost-job sweep on 3 million rows: p95 12.3 ms with the index, 313 ms without.

**Peak.** 1,000 due in one minute, `worker digest`-style slots. Meanwhile a second reader (@bench, 30 sources, 36,254 candidates) loaded `GET /stream` over and over, with the ranking cache dropped before each request. Quiet database: /stream p50 107 ms, p95 179 ms.

| Slots | Mailer | Last email after | Per digest p50 | /stream p50 / p95 meanwhile | Idle in transaction (mean / max) | 10,000 would take |
| --- | --- | --- | --- | --- | --- | --- |
| **2** | 0 ms | 87.4 s (11.4/s) | 171 ms | 190 / **243 ms** | 0.1 / 1 | 14.6 min |
| **2** | 300 ms | 225.4 s (4.4/s) | 447 ms | 136 / **204 ms** | 0.0 / 1 | **37.6 min** |
| 4 | 0 ms | 67.1 s (14.9/s) | — | 260 / 350 ms | 0.2 / 2 | 11.2 min |
| 4 | 300 ms | 123.3 s (8.1/s) | — | 170 / 241 ms | 0.1 / 2 | 20.5 min |
| 8 | 0 ms | 55.8 s (17.9/s) | — | 413 / 633 ms | 0.3 / 5 | 9.3 min |

- **2 slots meet the < 250 ms target** for another reader, with either mailer. 8 slots, the old advice, push /stream to p95 633 ms.
- The 300 ms provider call now holds no transaction: idle-in-transaction stays at 0–2 (the queue's own short transactions), where the reviewer saw a mean of 5.2 at 8 slots before the outbox. So with a slow provider, 4 slots stay under 250 ms too.
- **10,000 with a 300 ms mailer at 2 slots: about 38 minutes**, inside the 3-hour limit, but the last digest is 38 minutes late. That needs a product decision (above, item 6). More slots trade the stream for little speed. A bigger database with more digest workers, or spreading the times, would help.
- Per-digest work beyond the fixes was not reduced further. 2 slots met the target, and the stream's ranking cache is rarely fresh at 07:00.

### Smoke run (review round)

The real binaries (`web`, `worker`) ran on the development database (migrated: the two review migrations) with the `log` mailer. Reader: @smoke_reader. Playwright at deviceScaleFactor 2.

1. **Send**: smoke_reader's earlier smoke rows were deleted. The digest was made due, then `web schedule:run` (`digest:queue-due` 13.7 ms) and `worker digest --stop-when-empty`. The result: `sent`, 7 stories, `email` cleared, "Your morning: Can State Democrats Really Make American Life More Affordable? and 6 more". The log mailer's message ID `0bc548f7-cd17-8704-9405-875793bb6cbf` is the one derived from row 9.
2. **Story link**:
   - HEAD gave 302 to nytimes.com with 0 opens.
   - GET gave 302 and 1 open; a second link 3 s later gave 2 opens.
   - **Scanner burst**: four more links at once all gave 302, and still 2 opens.
   - A `%0A` in a token gave 404.
3. **Settings saved while due**: `next_digest_at` was set 30 s in the past, and Settings was saved unchanged in the browser ("Your settings are saved."). `next_digest_at` was unchanged. The next scheduler run queued it, and it ended `skipped nothing_new`, as nothing was new since the first one.
4. **Unsubscribe, English**: the page showed "Stop the morning digest email?" with `lang=en`. The button said "Done. The morning digest is off."
5. **Unsubscribe, German**: summary language set to de for the step, then restored. The page showed "Den Morgen-Digest per E-Mail abbestellen?" with `lang=de`. The button said "Erledigt. Der Morgen-Digest ist aus."
6. **Throttle and codes**: one-click `curl -X POST` gave 200 until the code's 10 a minute ran out, then 429. A code with `%0A` gave 404.
7. **Turn on**: the digest settings were removed, so the card showed. *Turn on* (browser Europe/Berlin) gave the toast "The morning digest is on, at 07:00 Europe/Berlin time." with a "Change it in Settings" link to `/settings#digest`. Turning it off in Settings disabled the Days and Stories buttons.

**Afterwards**:
- web and worker were stopped.
- smoke_reader's digest settings, digest rows, digest events, link hits and smoke sessions were deleted, along with the two jobs `schedule:run` queued.
- **smoke_reader's password was reset to a random one nobody knows** (bcrypt of 52 random characters). The phase 7 password no longer works.
- The temporary databases were dropped by name.

| Screen | File |
| --- | --- |
| Settings, digest on / off | [on](phase-07/settings-digest-on.png) · [off](phase-07/settings-digest-off.png) |
| Turn on toast | [turn-on-toast](phase-07/turn-on-toast.png) |
| Unsubscribe, English / German | [en](phase-07/unsubscribe.png) · [de](phase-07/unsubscribe-de.png) |

### Checks (review round)

- `make lint` passes: gofmt, `go vet`, the internal-imports check and `vp check`.
- `make test` passes: `go test ./...` and `tsc`.
- `npm run check` and `npm run build` pass.
- `go test -race -count=1` passes on `digest`, `internal/digest`, `internal/rank`, `internal/store`, `stream`, `cmd/worker`, `handlers/...` and on the feature tests for digest, stream, settings, story links and unsubscribe.
- **CI "Binaries start"**, from a clean `git archive HEAD` copy with only the workflow's environment (no `APP_ENV`):
  - gofmt, vet and the imports check pass.
  - The four binaries build. Migrate runs 39 migrations, including both review migrations.
  - `fetcher --once`, `eval` and `queue:ping` run. `worker --stop-when-empty` gets the ping, and `worker digest --stop-when-empty` starts on `database:digest`.
  - The Mollie test key is refused.
  - **No new required configuration.**
- **Clean checkout** (no `.env`, fresh database): `npm ci`, `npm run build`, `npm run types:check`, `go vet ./...` and `go test -count=1 ./...` pass.

### Still open

- **Provider idempotency.** The outbox gives each email one stable ID, but only a provider that honours it (Resend) turns a redelivery into one email. Phase 8 should confirm Resend's behaviour with a real key, or add a check for SES.
- **The scanner thresholds** (3 links within 2 s) and the half weight are reasonable guesses, not measured on real mail traffic.
- **10,000 digests at one minute** take 15–40 minutes on this box with the stream kept fast. Spreading the times or a bigger database is a product and hosting decision.
- **The whole-cluster read** costs about 20–40 ms per digest on a usual morning.


### Accepted by the coordinator after the fix round

- **Re-delivery is one email only with a provider that honours the email ID as an idempotency key** (Resend does, SES has no such key). Phase 8 picks the provider with this in mind and confirms it with a real key; with SMTP-only providers a rare re-delivery can still arrive twice.
- **Scanner thresholds** (3 links within 2 s, half weight in source affinity) are reasoned guesses. Revisit them once real traffic shows what scanners do.
- **10,000 digests due in one minute take 15–40 minutes on this 4-core box** with two digest slots, which keeps other readers' stream under 250 ms. Well inside the 3-hour window; phase 8 sizes the database and workers for the expected number of readers.
- **The unsubscribe page's surrounding guest navigation stays English.** Phase 8 checks German for the guest pages as a whole.
- **Stream p95 tail at the default `GOGC`.** Same as on main; phase 8.
