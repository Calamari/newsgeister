# The Digest

An email once a day, at the time the person picks, with the top new stories from a person's sources, in the order their stream ranks them. It is **opt-in**: nobody gets one until they turn it on. Both plans include it (`domain.Plan.Entitlements().MorningDigest`).

## What the reader sees

- **Stream card.** The first page of the stream shows a card once: "Get The Digest?", with a Time select (every half hour of the day, 07:00 to start with). *Turn on* saves the picked time, every day, 7 stories, in the timezone the browser reports (UTC when the server doesn't know the name), and the toast says which ("The Digest is on, at 07:00 Europe/Berlin time.", or "… at 07:00 UTC: your browser didn't tell us your timezone.") with a link to Settings. *No thanks* records the answer and the digest stays off. Either way the card never comes back; Settings can change it at any time.
- **Settings → The Digest** (`/settings#digest`): on or off, the time (00:00 to 23:30 in 30-minute steps), every day or weekdays only, 5, 7 or 10 stories, and the timezone (filled in from the browser, checked against the IANA database on the server). Time, timezone, days and stories are disabled while the digest is off. Under them: "Next one: tomorrow at 07:00, Europe/Berlin". Saving Settings without changing the time, the days or the timezone keeps the next digest as it is, even one that is due and not yet taken by the scheduler; changing them sets the next one from now.
- **The email**, in the person's summary language (English or German):
  - Subject: "The Digest: <top title> and 6 more" ("Der Digest: … und 6 weitere"). Line breaks and tabs from feeds are folded into single spaces in every field.
  - Per story: title, source and time, the summary (the excerpt when there is none yet; the summary in the article's language when the translation isn't there yet), the three signals with "not scored" for a missing one, the Why? line when Settings → Ranking and signals → "Show "Why?" on every tile" is on, and the title as a link.
  - "Recommended to you": how many new recommendations from friends, and up to three of them, with a link to Friends. Friends never change which stories are in the list or their order.
  - Footer: why they get it, a link to change the time, and an unsubscribe link.
  - HTML and text parts. No web fonts, no images, no tracking pixel.

## Which stories

`digest.Build` asks the stream for candidates with the stream's own code (`stream.NewCandidates`, `rank.Rank`, `stream.Order`), so the person's rules, filters, source settings and mix rules apply as on the stream:

- Candidates are the clusters with a story that became **ready** (`items.ready_at`) since the previous digest (`digest_sends.covers_until`), or in the last 24 hours for the first one. Each cluster comes with the story the stream picks for it, which can be an older one that scores better.
- The stream's read state orders them as on the stream: stories the person was shown on the stream (an impression, not opened) come after the unseen ones.

Left out:

- stories the person opened or saved;
- stories (and clusters) that were in an earlier digest.

A digest counts as an impression for each story ("shown" in Stats) with `meta.from=digest`, but not as read: the stream still shows those stories as new.

**Nothing new: no email.** With no new story and no new recommendation, the digest is recorded as `skipped` with reason `nothing_new`. New recommendations alone still send it (subject "The Digest: 2 new recommendations from friends").

## Scheduling

Every minute the scheduler runs `digest:queue-due` (`make scheduler`, on one runner):

1. It claims up to 500 people whose `digest_settings.next_digest_at` has come (`FOR UPDATE SKIP LOCKED`, so two schedulers never take the same person), and repeats while batches are full.
2. For each it inserts a `queued` row in `digest_sends`. `(user_id, local_date)` is unique, so a person gets at most one digest per local day, whatever runs twice.
3. It moves `next_digest_at` to the person's time on the next local day.
4. After the commit it pushes one `digest.send` job per new row on the `digest` queue.

The job works as an **outbox**, so a retry never sends a second email and no transaction waits on the provider:

1. It builds the digest and renders the email outside any transaction.
2. One transaction takes the person's digest lock and the row (`FOR UPDATE`), checks the row is still `queued` and reads the settings again (still on, still entitled, still sending on that day; someone who unsubscribed while it was built gets nothing: `skipped off`). It stores the rendered email on the row (`digest_sends.email`), with an email ID derived from the row's ID, marks the row `sending` and records the impressions. Then it commits.
3. With no transaction or lock held, it hands the stored email to the mailer and marks the row `sent`.

The email ID goes to the provider as its idempotency key (Resend's `Idempotency-Key`, and the `Message-ID`). A retry of a `sending` row, by the job's own backoff or by the scheduler's sweep, delivers the stored email again under the same ID, so a failure after the provider took it (the worker died, marking it `sent` failed) sends no second email. A delivery holds a short lease on the row (`delivering_until`, 3 minutes) so two jobs don't deliver at once. A job for a row that is `sent` or `skipped` does nothing.

**Time zones and daylight saving** (`internal/digest`, table tests in `schedule_test.go`): the time is local. On the day the clocks spring forward, a time in the gap (02:30 doesn't exist) moves to the first minute after it. On the day they fall back, a time that happens twice is the first one, so the digest goes out once. Weekdays only means Monday to Friday local.

**Late:** a digest more than 3 hours after its time (scheduler or workers down, a long backlog) is skipped with reason `late`; nobody wants the 07:00 email at noon. A time that a daylight saving gap skips moves to the first minute after the gap, or to the last minute before it when the gap runs to midnight (Greenland: 23:00 and 23:30 go out at 22:59 that day).

**Lost jobs:** the next scheduler run queues a job again for rows of the last 48 hours that seem lost (a worker crashed, the queue lost the job): a row still `queued` 15 minutes after it was queued or last re-queued, a `sending` row whose delivery never failed and holds no lease after 15 minutes, and a `sending` row whose delivery failed after 40 minutes (longer than the longest backoff, so the sweep doesn't run ahead of the job's own retries). Only open rows are read, through a partial index (`digest_sends (due_at) where status in ('queued', 'sending')`): about a millisecond on 3 million rows (phase 7 result file). A backlog longer than 15 minutes also re-queues: that adds jobs that find the row sent and do nothing.

**Mailer errors** are retried with backoff (1, 5, 15, then every 30 minutes) for up to 3 hours after the digest's time; each failed delivery counts in `attempts` and keeps the last error (addresses replaced by `[address]`, whatever their case or script). After 3 hours a row still `sending` is `failed` with reason `mailer`; one still `queued` (never built: the workers were down) is `skipped` with reason `late`. A job that fails for another reason before the email was stored marks the row `failed` with reason `error`.

Statuses: `queued`, `sending`, `sent`, `skipped` (`nothing_new`, `late`, `off`, `no_address`), `failed` (`mailer`, `error`). The daily purge (`privacy:prune`, 03:17, which runs `digest.Prune`) closes rows still open two days after their time, deletes the story links' hit records older than a day and rows older than 90 days.

## Links

- **Story links** `/d/{token}`: the token carries the user ID, the item ID and the link's expiry (14 days after the digest), signed (HMAC-SHA256) with a key derived from `EMAIL_HMAC_KEY` for this purpose only. The IDs are sequential and readable by whoever has the email; that is acceptable, since the signature keeps anyone from making a link for another person or story, and the link only leads to a public article. A token with any character outside `A-Z a-z 0-9 - _` and the separator (a line break a mail app added, `%0A`) is refused before it is decoded: a 404, like a forged or altered one. Opening it redirects to the article and works signed out; it records an `open` with `meta.from=digest`, except:
  - a `HEAD` or `OPTIONS` request (link previews): redirect only;
  - an expired link, or one opened while someone else is signed in;
  - a link of a deleted account: it still leads to the article;
  - a **scanner burst**: when 3 or more links of the same digest are opened within 2 seconds (a mail scanner following every link), the burst's opens are not recorded and those already recorded in it are taken back. A person opening one story, or a second one a few seconds later, counts;
  - a client over 120 story links a minute: it is still redirected, the opens just aren't counted.
- **Digest opens count half for taste.** In a source's affinity (the stream's source mix) an open from a digest link weighs half of one from the stream: clicking a headline in an email says less than choosing it among the stream's. For "read" (the stream's new and seen), Stats' "opened" and leaving a story out of the next digest, it is a whole open. The taste vector learns only from votes, so opens don't touch it.
- **Unsubscribe** `/digest/unsubscribe/{code}`: GET shows a page with a button (mail scanners that follow links turn nothing off), in English or German after the person's summary language; POST turns the digest off. The email carries `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click`, so mail apps can unsubscribe with one POST. The code is signed with its own derived key, checked for the same characters as a story link, and doesn't expire. Each code may be used 10 times a minute; one client (address) up to 600 times a minute, since one mail provider's servers send the one-click POSTs of many people.
- **Suppression:** `digest.SuppressFor(ctx, userID, reason)` turns the digest off because the address can't take it (a hard bounce, a complaint) and Settings says so; turning it on again clears it. Phase 8's bounce and complaint webhooks are meant to call it; nothing calls it yet.

No setting of its own is needed: the keys come from `EMAIL_HMAC_KEY` (a key derived from `APP_KEY` outside production), the links start with `APP_URL`, and the mail goes through `MAIL_MAILER`.

## Workers

The `digest` queue is in the default worker's list (`make worker`, after `mail` and `billing`), one job at a time. In production give it a worker of its own, which works the digest queue alone with **2 job slots**:

```shell
worker digest                    # queue:work --queue=digest --concurrency=2
worker digest --concurrency=4    # more slots: a big morning goes out sooner, the stream slows meanwhile
```

and leave `digest` out of the other workers' `--queue` lists, so no other worker adds slots to the morning's burst.

**The trade-off.** A digest is mostly Postgres work, the same queries as a stream page. Every slot is one more such query at once, so a burst of digests slows the stream for everyone reading at that moment. Measured on the development container with 1,000 digests due in one minute (`TestDigestPeakBenchmark`, phase 7 result file), while another reader loaded `/stream` over and over (p95 179 ms on a quiet database):

| Slots | Mailer latency | Last email after | /stream p95 meanwhile | 10,000 would take |
|---|---|---|---|---|
| 2 | 0 ms | 87 s | 243 ms | 15 min |
| 4 | 0 ms | 67 s | 350 ms | 11 min |
| 8 | 0 ms | 56 s | 633 ms | 9 min |
| 2 | 300 ms | 225 s | 204 ms | 38 min |
| 4 | 300 ms | 123 s | 241 ms | 21 min |

2 slots keep the stream under 250 ms; more slots buy little speed and cost the stream a lot, because the database is the limit. A provider's latency is spent outside any transaction (the email is sent after the commit), so it holds a worker slot but no database connection: with a slow provider (300 ms), 4 slots load the database about as much as 2 do with an instant one. For 10,000 due in the same minute, the last ones go out 15 to 40 minutes after their time with one digest worker; to do better, give the database more cores and add a digest worker per core rather than more slots per worker. Digests later than 3 hours are skipped.

## Trying it locally

- **Preview:** `make digest-preview handle=mara [language=de]` sends the person's digest now, recording nothing: to Mailpit (http://127.0.0.1:8125) when the app sends there, otherwise to the `log` mailer, never to a real inbox. Signed in, `/dev/mail/digest` shows the same as a page (`?format=text`, `?language=de`); local only.
- **A real send:** turn it on in Settings, then make it due: `update digest_settings set next_digest_at = now() at time zone 'utc' where user_id = …`. With `make scheduler` and `make worker` running, the mail is in Mailpit within a minute (in the worker's log with `MAIL_MAILER=log`).
- **A fake clock:** `go run . digest:run --at=2027-03-28T05:30:30Z` runs the scheduler once at that time and sends what it queued in the same process. It and `digest:preview` run only with `APP_ENV=local` or `testing`; anywhere else, staging included, they are refused (the scheduler sends the digests there). Example, the Berlin switch to summer time: set `next_digest_at = '2027-03-27 06:30'`, `next_digest_day = '2027-03-27'` for a person at 07:30 Europe/Berlin, run `--at=2027-03-27T06:30:30Z`; `next_digest_at` moves to `2027-03-28 05:30` (07:30 CEST). The stories come from the real database, so a future date usually gives `skipped nothing_new`.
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

- `TestDigestBuildBenchmark`: one digest for a person with 50 subscriptions (target p95 below 500 ms) and one with 200, each on a usual morning and back after 14 days away.
- `TestDigestDueQueryBenchmark`: the due query among 100,000 people (target p95 below 50 ms).
- `TestDigestLostQueryBenchmark`: the sweep for lost jobs on 3 million digest records, with the partial index and without it (target p95 below 50 ms).
- `TestDigestPeakBenchmark`: 1,000 people due in one minute, through the database queue, with `DIGEST_BENCH_SLOTS` job slots (default 2; e.g. `2,4,8`) and a mailer that takes `DIGEST_BENCH_MAIL_LATENCY` per email (default `0s,300ms`); prints the time to the last email, a 10,000 estimate and the database load. With `DIGEST_BENCH_MARKER=<file>` it writes `start` and `done` to the file, so a load script can time the stream for another reader meanwhile.
- `DIGEST_EXHAUSTIVE=1 go test ./internal/digest -run Exhaustive`: checks the next-time calculation against a minute-by-minute search in every timezone on the system for two years (about 10 s; not part of `go test ./...`).
