# Phase 7 – Morning digest (spec)

**Goal:** a morning email with the person's top stories. It arrives at the time they chose, in their timezone, with the same ranking as their stream, and it only comes if they asked for it.

**Read first:**
- `AGENTS.md`, `docs/architecture.md` §2 (the digest is in both plans), §6 (ranking), §10 (email), and the open question on showing stored content (summary + excerpt + link out, no full text).
- The phase 3, 4, 5 and 6 result files, including the coordinator decisions:
  - phase 3: ranking, the visit cache, impressions and opens;
  - phase 4: rules and hard filters;
  - phase 5: the invite email template, opt-out links signed with a key of their own, List-Unsubscribe headers, the `mail` queue and the sync-queue rule;
  - phase 6: entitlements.
- The Laravel Go skills (scheduler, queues, durable workflows, mail, notifications).
- The design system tokens (`resources/design-system/tokens.json`).

## Scope

### 1. Settings and opt-in
- **Opt-in.** The digest is off for everyone until the person turns it on. A one-time card at the top of the stream offers it ("Get your top stories every morning?", with Turn on and No thanks), and Settings has a "Morning digest" section.
- **Settings:**
  - on/off;
  - time from 05:00 to 11:00 in 30-minute steps (default 07:00);
  - every day or weekdays only;
  - number of stories: 5, 7 or 10 (default 7);
  - timezone.
- **Timezone:** detected in the browser (`Intl.DateTimeFormat().resolvedOptions().timeZone`) when the person turns the digest on or opens Settings, stored as an IANA name, editable from a list. Validate on the server against Go's tz database.
- Settings shows when the next digest comes ("Next one: tomorrow at 07:00, Europe/Berlin").

### 2. Scheduling
- **Due time.** Store `next_digest_at` (UTC) per person, computed from their local time and timezone, with DST handled correctly. On the spring-forward day a time that doesn't exist moves to the next valid minute; on the fall-back day it goes out once.
- **Sending:**
  - The scheduler runs every minute (or every 5; decide and record) and queues a job on a new `digest` queue for every person who is due.
  - It is idempotent: `digest_sends(user_id, local_date)` is unique, so a person never gets two digests for one morning, even with two schedulers or a retry.
  - After a send or skip, `next_digest_at` moves to the next local morning (honouring weekdays only).
- **Late runs.** If a digest would go out more than 3 hours after its time (outage, backlog), skip it and record the skip. Nobody wants yesterday's morning email at noon.
- **Durable workflow or job.** The architecture mentions a durable workflow per user. Use a Laravel Go durable workflow only if it is simpler or more robust than scheduler + job + the unique send row; decide and record why.

### 3. Content
- **Same ranking as the stream.** Use the stream's ranking code (rules, hard filters, Settings thresholds, one story per cluster, the source spread), not a copy.
  - Candidates are stories that became ready since the last digest, or in the last 24 hours for the first one.
  - Leave out clusters the person has already opened or saved.
  - Take the top N.
  - A test checks that the digest's order equals the stream's order for the same candidates.
- **Per story:**
  - title, source and time;
  - our summary in the person's summary language, or the excerpt when there is no summary;
  - the three signals as small bars or numbers; a missing signal shows as "not scored";
  - the "Why?" line if "Show Why?" is on;
  - a link.
  - No full text (architecture open question 2).
- **Links:**
  - Each story link goes through `/d/{token}`, a signed link valid for 14 days that records the open for that person (an `events` open with `meta.from = digest`) and redirects to the original article. It works without being signed in, and records nothing if the signature is wrong or expired. Use a key of its own derived like the opt-out key.
  - No tracking pixel and no open tracking of the email itself.
- **Impressions.** Stories in a digest count as shown (impressions with `meta.from = digest`), so the stream's "N of M unread" and Stats stay right. They do not count as read.
- **Recommended to you.** A short separate section with new inbox recommendations since the last digest (count plus up to 3, sender handle and title). It links to the Friends page. Friends still never influence the ranked list.
- **Nothing new, no email.** If there are no stories and no recommendations, send nothing and record "skipped: nothing new".
- **Subject line:** plain and useful, e.g. "Your morning: <top story title> and 6 more". No clickbait wording, no emoji.

### 4. The email
- HTML and plain-text parts.
- **HTML rules for email clients:**
  - inline styles and table layout where needed;
  - colours and type generated from `tokens.json` at build time (hex in the generated email CSS is fine; the no-hex rule is about app code);
  - legible in dark mode;
  - no web fonts required (fallback stack);
  - max width about 600px in the email only.
- English and German by the person's summary language.
- **Footer:**
  - why they get it ("You turned on the morning digest");
  - a link to change the time;
  - a one-click unsubscribe that turns the digest off, plus `List-Unsubscribe` and `List-Unsubscribe-Post` headers (RFC 8058). GET shows a page with a button and POST does it, as for invites. The link is signed per person, with its own derived key.
- **Dev preview:** `/dev/mail/digest` (dev only, like `/dev/components`) renders the digest for the signed-in person with real data, in both languages, HTML and text. Plus a `make digest-preview` or command that sends one now through the log mailer.

### 5. Plans
- The digest is in both plans (architecture §2). Add it to the entitlements table as `morning_digest: true` for both, so a later change is one line.
- The Morning PDF stays "later" and is not built.

### 6. Delivery problems
- If the mailer returns an error, retry the job with backoff within the 3-hour window, then record the failure.
- Hard bounces and complaints from the provider (Resend or SES webhooks) are phase 8, when the provider is set up. Leave a clear hook (`digest.SuppressFor(user, reason)`) and a note.

## Tests
- DST: Europe/Berlin and America/New_York on both switch days; a timezone with a 30-minute offset (Asia/Kolkata); weekdays only across a weekend.
- **Idempotency:**
  - two scheduler runs in the same minute;
  - a job retry after a successful send;
  - concurrent jobs for one person → exactly one email.
- The late-run skip.
- **Ranking:**
  - the digest equals the stream's order;
  - rules and hard filters apply;
  - opened and saved clusters are left out;
  - friends don't change the list.
- Nothing new → no email.
- **Links:**
  - a signed link records an open and redirects;
  - a forged link records nothing;
  - an expired link records nothing;
  - the link can't be used to record opens for another person.
- **Unsubscribe:**
  - GET changes nothing;
  - POST turns the digest off;
  - the headers are present.
- Opt-in: nobody gets a digest without turning it on.
- **Email content:**
  - HTML escaping of titles and summaries;
  - the plain-text part;
  - both languages.
- Tests never hit the internet; mail goes to a fake.

## Benchmarks
- **Building one digest** (ranking + rendering) for a person with 50 subscriptions on the phase 4 seed: p95 < 500 ms.
- **Morning peak:** 1,000 people due in the same minute, the whole batch queued and built with the configured worker count. Report the time to the last email and the database load, and say how many workers 10k people at 07:00 would need.
- **The scheduler's due query** with 100k people: p95 < 50 ms.
- `GET /stream` unchanged (no regression from the impression writes or the stream card).

## Docs
- `docs/how-to/digest.md`:
  - how it's scheduled;
  - DST rules;
  - the late-run skip;
  - the preview;
  - the worker and queue setup;
  - how to test with a fake clock.
- `.env.example`: anything new (queue, limits).
- `docs/troubleshooting.md`: "my digest didn't come" (off, nothing new, late skip, mailer errors, worker for `digest` not running).
- Architecture §10 updated where the build differs.

## Done when
- A test person who turned the digest on gets it at their chosen local time (checked with a fake clock across a DST switch). It has the same order as their stream, and opening a story records the open.
- Screenshots of the digest email (HTML, desktop and phone width, light and dark, English and German), the stream opt-in card and the Settings section in `docs/planning/results/phase-07/`.
- `docs/planning/results/phase-07-digest.md` lists what was built, decisions, what to look at and what to test.

## Carried over
- No real email provider has run in this sandbox yet. Phase 8 sets up Resend or SES, the bounce and complaint webhooks, and sends real digests and invites to test inboxes.
- The stream's GC tail stays with phase 8.
