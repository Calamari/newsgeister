# Morning digest

An email in the morning with the top new stories from a person's sources, in the order their stream ranks them. It is **opt-in**: nobody gets one until they turn it on. Both plans include it (`domain.Plan.Entitlements().MorningDigest`).

## What the reader sees

- **Stream card.** The first page of the stream shows a card once: "Get your top stories every morning?". *Turn on* saves 07:00, every day, 7 stories, in the timezone the browser reports (UTC when the server doesn't know the name). *No thanks* records the answer and the digest stays off. Either way the card never comes back; Settings can change it at any time.
- **Settings → Morning digest** (`/settings#digest`): on or off, the time (05:00 to 11:00 in 30-minute steps), every day or weekdays only, 5, 7 or 10 stories, and the timezone (filled in from the browser, checked against the IANA database on the server). Under it: "Next one: tomorrow at 07:00, Europe/Berlin".
- **The email**, in the person's summary language (English or German):
  - Subject: "Your morning: <top title> and 6 more" ("Dein Morgen: … und 6 weitere").
  - Per story: title, source and time, the summary (the excerpt when there is none yet; the summary in the article's language when the translation isn't there yet), the three signals with "not scored" for a missing one, the Why? line when Settings → Ranking and signals → "Show "Why?" on every tile" is on, and the title as a link.
  - "Recommended to you": how many new recommendations from friends, and up to three of them, with a link to Friends. Friends never change which stories are in the list or their order.
  - Footer: why they get it, a link to change the time, and an unsubscribe link.
  - HTML and text parts. No web fonts, no images, no tracking pixel.

## Which stories

`digest.Build` asks the stream for candidates with the stream's own code (`stream.NewCandidates`, `rank.Rank`, `stream.Order`), so the person's rules, filters, source settings and mix rules apply as on the stream. Candidates are stories that became **ready** (`items.ready_at`) since the previous digest (`digest_sends.covers_until`), or in the last 24 hours for the first one. Left out:

- stories the person opened or saved;
- stories (and clusters) that were in an earlier digest.

A digest counts as an impression for each story ("shown" in Stats) with `meta.from=digest`, but not as read: the stream still shows those stories as new.

**Nothing new: no email.** With no new story and no new recommendation, the digest is recorded as `skipped` with reason `nothing_new`. New recommendations alone still send it (subject "Your morning: 2 new recommendations from friends").

## Scheduling

Every minute the scheduler runs `digest:queue-due` (`make scheduler`, on one runner):

1. It claims up to 500 people whose `digest_settings.next_digest_at` has come (`FOR UPDATE SKIP LOCKED`, so two schedulers never take the same person), and repeats while batches are full.
2. For each it inserts a `queued` row in `digest_sends`. `(user_id, local_date)` is unique, so a person gets at most one digest per local day, whatever runs twice.
3. It moves `next_digest_at` to the next local morning.
4. After the commit it pushes one `digest.send` job per new row on the `digest` queue.

The job builds the digest outside any transaction, then, holding the row (`FOR UPDATE`), checks it is still `queued` and the digest still on, sends, and records `sent` with the impressions. A second job for the same row finds it `sent` and does nothing.

**Time zones and daylight saving** (`internal/digest`, table tests in `schedule_test.go`): the time is local. On the day the clocks spring forward, a time in the gap (02:30 doesn't exist) moves to the first minute after it. On the day they fall back, a time that happens twice is the first one, so the digest goes out once. Weekdays only means Monday to Friday local.

**Late:** a digest more than 3 hours after its time (scheduler or workers down, a long backlog) is skipped with reason `late`; nobody wants the morning email at noon.

**Lost jobs:** a row still `queued` 15 minutes after it was queued or last re-queued (a worker crashed, the queue lost the job) is queued again by the next scheduler run, for rows of the last 48 hours. A backlog longer than 15 minutes also re-queues: that adds jobs that find the row sent and do nothing.

**Mailer errors** are retried with backoff (1, 5, 15, 30 minutes) for up to 3 hours, then the digest is recorded as `failed` with reason `mailer`. The stored error never holds the address.

Statuses: `queued`, `sent`, `skipped` (`nothing_new`, `late`, `off`, `no_address`), `failed` (`mailer`). Rows older than 90 days are pruned daily (`digest.Prune`, 04:37).

## Links

- **Story links** `/d/{token}`: the token carries the user, the item and the day, signed (HMAC-SHA256) with a key derived from `EMAIL_HMAC_KEY` for this purpose only. Opening it records an `open` with `meta.from=digest` and redirects to the article; it works signed out. After 14 days the link still redirects but records nothing; the same when someone else is signed in. A forged or altered token is a 404.
- **Unsubscribe** `/digest/unsubscribe/{code}`: GET shows a page with a button (mail scanners that follow links turn nothing off); POST turns the digest off. The email carries `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click`, so mail apps can unsubscribe with one POST. The code is signed with its own derived key and doesn't expire.
- **Suppression:** `digest.SuppressFor(ctx, userID, reason)` turns the digest off because the address can't take it (a hard bounce, a complaint) and Settings says so; turning it on again clears it. Phase 8's bounce and complaint webhooks are meant to call it; nothing calls it yet.

No setting of its own is needed: the keys come from `EMAIL_HMAC_KEY` (a key derived from `APP_KEY` outside production), the links start with `APP_URL`, and the mail goes through `MAIL_MAILER`.

## Workers

The `digest` queue is in the default worker's list (`make worker`, after `mail` and `billing`). In production, put `digest` in the list of the worker that serves things people wait for, and with many readers give it a worker of its own:

```shell
worker --queue=digest --concurrency=8
```

Measured on the development container (phase 7 result file): one digest takes about 150 to 250 ms of work, most of it in Postgres. 1,000 digests due in the same minute went out in 48 s with 4 job slots and 39 s with 8. For 10,000 due in one minute, plan on several worker processes and a bigger database rather than one worker with more slots; the database is the limit.

## Trying it locally

- **Preview:** `make digest-preview handle=mara [language=de]` sends the person's digest now through the `log` mailer, recording nothing. Signed in, `/dev/mail/digest` shows the same as a page (`?format=text`, `?language=de`); local only.
- **A real send:** turn it on in Settings, then make it due: `update digest_settings set next_digest_at = now() at time zone 'utc' where user_id = …`. With `make scheduler` and `make worker` running, the worker's log shows the mail within a minute.
- **A fake clock:** `go run . digest:run --at=2027-03-28T05:30:30Z` runs the scheduler once at that time and sends what it queued in the same process. It is refused in production. Example, the Berlin switch to summer time: set `next_digest_at = '2027-03-27 06:30'`, `next_digest_day = '2027-03-27'` for a person at 07:30 Europe/Berlin, run `--at=2027-03-27T06:30:30Z`; `next_digest_at` moves to `2027-03-28 05:30` (07:30 CEST). The stories come from the real database, so a future date usually gives `skipped nothing_new`.
- **Tests:** `go test ./tests/feature -run Digest` (mail goes to a fake), `go test ./internal/digest`.

## Email styles

The email can't use the app's CSS. Its colours, type sizes and radii come from `resources/design-system/tokens.json`: `go generate ./digest` writes `digest/email_style_gen.go` (`scripts/emailstyle`), and `digest/style.go` turns them into inline styles plus a `prefers-color-scheme: dark` block. A test fails when the generated file is stale or a text colour falls below WCAG AA contrast in light or dark. Run `go generate ./digest` after changing the tokens.

The template is `resources/views/mails/digest.html` (tables, at most 600 px wide, one column below 480 px) and `digest.txt`.

## Benchmarks

On the stream benchmark's database (fill it first with `STREAM_BENCH_DATABASE_URL=… go test ./tests/feature -run StreamBenchmark`, `docs/how-to/stream.md`):

```shell
DIGEST_BENCH_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:5436/newsgeister_bench \
  go test ./tests/feature -run 'TestDigest.*Benchmark' -v -timeout 60m
```

- `TestDigestBuildBenchmark`: one digest for a person with 50 subscriptions (target p95 below 500 ms).
- `TestDigestDueQueryBenchmark`: the due query among 100,000 people (target p95 below 50 ms).
- `TestDigestPeakBenchmark`: 1,000 people due in one minute, through the database queue with 4 and 8 job slots; prints the time to the last email and the database load.
