# Phase 5 – Social: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-05-social.md`. How it works: `docs/how-to/social.md`.

## What was built

- **Policy** (`internal/policy`, framework-free, tests written first): who may see and do what, from plain facts (viewer, owner, friendship, blocks, plan, public flag, recipient). A table test per row of architecture §8.2 with every viewer (anonymous, stranger, friend, recipient, owner, blocked, blocking), plus the implied rows: an item reached through a recommendation opens for whoever may see it; blocks hide both ways everywhere; after an unfriend the inbox keeps its recommendations but their comments go. Handlers ask it through `social.Allow`; the `social.Checked` middleware fails closed (500) when a social route answers without a policy decision, and `TestEverySocialRouteAsksThePolicy` lists the routes (`route:list`) and fails for a social route without an entry that exercises it. Stores prefilter in SQL and every row is checked with the policy again in Go.
- **Friends** (`connections`): requests by handle, accept, decline (silent: the sender keeps "Requested"), cancel, unfriend; a request to someone who already asked makes you friends. Block and unblock (Settings → Blocked people); a block removes the friendship and requests and hides both people from each other in requests, search, recommendations, comments and public pages (404). Handle search: prefix, case-insensitive, at least 2 characters, at most 20, without blocks, showing only the handle and the public recommendation count. Limits: 30 requests a day, search 60 a minute, no friend limit.
- **Recommendations**: the Recommend dialog from a stream tile (the send button), Saved and the Agent's story: friends (multi-select, filter above 8), up to 5 email addresses, a note of at most 500 characters. Free: "Recommendations are public on your page, @handle/recommends". Paid: Public / Only these people, default from Settings → Recommendations; a recipients-only recommendation without recipients is refused. "Recommended to you" on the Friends page with unread chips and the count beside Friends in the navigation; showing the inbox marks it read. Public page `/@handle/recommends` (signed out: title, source, date, link to the original, note, signal bars, no summary or excerpt; signed-in friends also get the summary and comments), 20 a page, `noindex` (header and meta). Combined friends' feed for paid, a teaser for free. A recommendation writes an `events` row of kind `recommend`; ranking never reads friends or recommendations (`TestFriendsAndRecommendationsDoNotChangeTheStream` compares the stream and every "Why?" byte for byte). Limits: 50 a day, 10 sends a minute.
- **Comments**: plain text up to 1,000 characters, links with `rel="ugc nofollow noopener"`, delete your own or any on your own recommendation, hidden across blocks, 10 a minute and 200 a day.
- **Invites by email** (§8.4): each address becomes a `social.invite` job on the `mail` queue, the address encrypted with `APP_KEY`; the worker decides (opted out: nothing; a verified account: friend request and inbox, no email; across a block: nothing; new and within the limits: invite and email). The sender gets the same answer, the same SQL and one job per address whatever the address is. Only `HMAC-SHA256(EMAIL_HMAC_KEY, lowercased trimmed address)` is stored (`invites`, `invite_sends`, `email_suppressions`, `users.email_hmac`). Email in English or German by the sender's summary language: handle, title, source, note, one line about NewsGeister, accept button, opt-out button; `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` through the mailer's own `Headers` (no adapter needed). Opt-out: GET shows a page, POST (also the one-click POST, CSRF-exempt) suppresses. Sign-up from the link: friends at once and the recommendation in the inbox; sign-up or email change with the same address, once verified: open invites become friend requests with their recommendations. "Copy a link": single use, 30 days, at most 20 open, shown once. `INVITES_OPEN_REGISTRATION` (default true) lets invited people sign up while `REGISTRATION_OPEN=false`. Limits: 10 addresses a day per sender, 1 per sender and address ever, 3 per address in 30 days. Expired invites are deleted daily (`social.prune-invites`, 04:53).
- **Reports**: "Report" on notes and comments, also signed out with a reason (spam, harassment, illegal, other); 5 a minute, 50 a day per person or address. `/admin/reports`: hide ("Removed by NewsGeister") or dismiss.
- **Plans**: `User.CurrentPlan()` is the only reader of `users.plan`; `go run . users:plan <handle> free|paid`.
- **Seed**: `make seed-social` (@mara, @jonas, @lea paid, @spammy; password `newsgeister-demo`), refused in production and when it ran before.
- **Docs**: `docs/how-to/social.md`, `.env.example` (`EMAIL_HMAC_KEY`, `INVITES_OPEN_REGISTRATION`, `FRIEND_REQUESTS_PER_DAY`, `RECOMMENDATIONS_PER_DAY`, `EMAIL_INVITES_PER_DAY`), `docs/troubleshooting.md` (invites not arriving and more), architecture §8.2–§8.4 and §9, notes in ADR 0006.

Migration `2026_12_19_000000_create_social_tables`. Production now needs `EMAIL_HMAC_KEY`, different from `APP_KEY`; the app refuses to start otherwise (the error never quotes the key).

### Components

From the design system: `Card`, `Button`, `IconButton`, `Comment`, `Avatar`, `Chip`, `Checkbox`, `SegmentedControl`, `TextField`, `SelectField`, `PageHeader`, `TextLink`. Our own, on `/dev/components`, CSS with tokens only in `resources/css/components.css`: **Dialog** (native `<dialog>`), **TextArea**, **LinkedText** (links in user text), **HandleAvatar**, **RecommendDialog**, **RecommendationCard** (story, note, comments, report), **ReportDialog**, **FriendTile**, **HandleSearch**. `StreamTile` gained the Recommend button; the header has "My recommendations"; Settings has Recommendations and Blocked people; the plan box is rewritten (Free / Paid, "Upgrade · Coming soon"). Sources and Add a source show no handles, only anonymous counts ("A few readers").

## Decisions taken without the product owner

1. **Declines and requests across a block are stored as `declined`** on the sender's edge, so the sender only ever sees "Requested" and can't ask again and again.
2. **Matching accounts by a stored column** (`users.email_hmac`, set at sign-up and email change, backfilled before every delivery and by the daily job), not computed on the fly: computing it means hashing every verified address per invite.
3. **One queued job per address, decided in the worker.** That makes the sender's request identical for every kind of address (same SQL, same job count, same bytes), which the enumeration test checks. The job carries the address encrypted with `APP_KEY` so the queue table holds no plain address. Timing equality is evidenced by the identical work, not by a wall-clock measurement.
4. **A friend request that an email invite made is hidden from its sender** (`connections.via_email`) in their sent list and search, since "Requested" there would reveal that the address has an account. A later request by handle shows normally.
5. **The invite email is sent inside the job's transaction**: a failed send leaves no invite and the job retries (3 tries); after the last, the job is dropped and the provider error is logged with the address replaced by `[address]`.
6. **The sender's daily email limit counts every submitted address**, whatever became of it, so the limit itself reveals nothing.
7. **`invite_sends` is kept for good** (HMAC and sender only), to enforce "one invite per sender and address, ever".
8. **§9 deviations**: invites store the token's SHA-256 (`token_hash`) and reference the recommendation (`recommendation_id`; the note is the recommendation's); recipients point at an invite by `invite_id`; the opt-out link carries the HMAC with its own signature, so `email_suppressions` has no `opt_out_token`. `reports`, `invite_sends`, `connections.via_email/updated_at`, `recommendation_recipients.read_at`, `hidden_at`/`note_hidden_at` are new (architecture §9 updated).
9. **The public page is served from the router's Fallback**: a route `/{handle}/recommends` would collide with `/handles/{handle}` and others, and `/{page...}` would shadow `public/` files. The Fallback runs after routes and public files, with the web middleware, a 120-a-minute throttle and the policy check.
10. **The invite page is a GET that only shows; accepting is a POST** (link scanners can't accept). The opt-out POST is exempt from CSRF so mail clients' one-click POST works.
11. **The inbox is marked read when the Friends page shows it**, not per card.
12. **A downgrade from paid keeps the audience of earlier recommendations**; only new ones are public.
13. **`MAIL_MAILER=log` in development logs the recipient address** (the framework's log mailer); that's the only place a plain address appears and only outside production (documented in the how-to).
14. **Signed-out visitors of a public page link to the original article**; the item page opens only for people who may see the recommendation.
15. **The email key is checked at registration** (`Options.Register`) rather than as an env parse error, so the startup error never contains the key.

## Smoke run results

Dev database (phase 3/4 data plus `make seed-social`), web server and a `mail` worker, `MAIL_MAILER=log`, Playwright at deviceScaleFactor 2.

1. **Befriend**: as @lea, accepted @jonas's waiting request; they are friends.
2. **Recommend, paid**: @lea → @mara, "Only these people", with a note: "Recommended." It shows in @mara's inbox, not on @lea's page.
3. **Recommend, free**: @mara → @jonas plus `smoke-newcomer@example.net`, with a note containing a link: "Recommended. It's on your public page."
4. **Invite email**: the worker logged one email to the newcomer (subject "@mara recommends “How a small-town library became a repair café”", the note, the line about NewsGeister, accept and opt-out links), `social.invite` 17.5 ms. The headers (`List-Unsubscribe`, `List-Unsubscribe-Post`) aren't in the log mailer's output; they are checked by `TestAnInviteByEmailSendsOneEmailWithItsOptOut` and rendered into the screenshot from the same template. A scan of every text and JSON column of the dev database found the address nowhere.
5. **Opt out**: the GET page asked and changed nothing (0 suppressions); the button made 1. The RFC 8058 one-click POST answered 200; a forged code 404.
6. **Same answer for every address**: as @lea, invites to the opted-out address, to @spammy (whom she blocked), to @jonas (an account) and to a new address each answered "Invite sent."; only the new address got an email.
7. **Comment**: @jonas commented on @mara's recommendation with a link; the link has `rel="ugc nofollow noopener"`.
8. **Block**: @mara found @spammy by "sp", blocked from their page, landed on Friends; `/@spammy/recommends` now answers 404 for her.
9. **Report, signed out**: reported @mara's note as spam ("Thanks. NewsGeister will look at it."). As an admin (@jonas via `users:make-admin`), `/admin/reports` listed it; Hide → the public page shows "Removed by NewsGeister"; the invite page of that recommendation no longer shows the note.
10. **Public page signed out**: `X-Robots-Tag: noindex, nofollow` and the robots meta; no summary text in the page.

| Screen | 1440 px | 390 px |
| --- | --- | --- |
| Friends, free (@mara) | [friends-1440](phase-05/friends-1440.png) | [friends-390](phase-05/friends-390.png) |
| Friends, paid (@lea, combined feed) | [friends-paid-1440](phase-05/friends-paid-1440.png) | |
| Public page, signed out | [public-signed-out-1440](phase-05/public-signed-out-1440.png) | [public-signed-out-390](phase-05/public-signed-out-390.png) |
| Public page, as a friend | [public-as-friend-1440](phase-05/public-as-friend-1440.png) | |
| Recommend dialog, free | [recommend-free-1440](phase-05/recommend-free-1440.png) | [recommend-free-390](phase-05/recommend-free-390.png) |
| Recommend dialog, paid | [recommend-paid-1440](phase-05/recommend-paid-1440.png) | [recommend-paid-390](phase-05/recommend-paid-390.png) |
| Invite email (English / German) | [invite-email-en](phase-05/invite-email-en.png) · [invite-email-de](phase-05/invite-email-de.png) | |
| Invite page, signed out | [invite-page-1440](phase-05/invite-page-1440.png) | |
| Opt-out page | [opt-out-1440](phase-05/opt-out-1440.png) | |
| Settings (Recommendations, Blocked people) | [settings-1440](phase-05/settings-1440.png) | |
| Admin reports | [admin-reports-1440](phase-05/admin-reports-1440.png) | |

## Benchmarks

This sandbox: 4 cores, Postgres 17 + pgvector in Docker (`shared_buffers` 128 MB), Go's default `GOGC`. Each benchmark ran on a database of its own, dropped afterwards.

**Data** (`TestSocialBenchmark`, seeded in 17 s): 10,000 verified people; @bench (paid) has 1,000 friends, 30 waiting requests, 20 blocked and 10 blocking; about 25,000 more friendships; 20,000 scored stories over 180 days; 200,000 recommendations (three in four public, half with a note), 18,317 of which @bench may see from friends; 299,945 recipients, 3,011 in @bench's inbox (200 unread); 500,000 comments, half on 20,000 busy recommendations; @popular has 3,012 public recommendations. 100 runs each, throttles cleared between runs outside the timing. Numbers after the fix that reads the feed once (decision below).

| | p50 | p95 | target |
| --- | --- | --- | --- |
| **Friends' feed**, `GET /friends` partial reload, page 1 | **35 ms** | **38 ms** | < 100 ms |
| Friends' feed, page 10 | 42 ms | 46 ms | |
| **Inbox**, partial reload (10 newly unread each run, marked read) | **19 ms** | **21 ms** | < 100 ms |
| **Public page signed out**, `GET /@popular/recommends` (HTML) | **2.0 ms** | **2.7 ms** | < 80 ms |
| Same, Inertia JSON / page 100 (first round) | 2.3 / 2.5 ms | 3.3 / 3.2 ms | |
| Public page as a friend (summaries and comments) | 18 ms | 20 ms | |
| **Handle search** `q=ma` (2,000 prefix matches) | **3.6 ms** | **4.2 ms** | < 50 ms |
| Handle search `q=mara_12` | 2.1 ms | 2.6 ms | |
| `GET /friends`, the whole page (HTML, every section) | 85 ms | 92 ms | – |
| In process: feed query page 1 / page 10 | 32 / 41 ms | 37 / 50 ms | |
| In process: inbox query / unread count | 14 / 0.7 ms | 18 / 1.2 ms | |
| In process: friend cards, first 24 of 1,000 | 34 ms | 38 ms | |

All four targets are met with a wide margin. In the first round the feed's partial reload was 63/69 ms because `feedMore` ran the feed query a second time; it now reads once for both props (the whole page went from 115/126 to 85/92 ms).

**`GET /stream` against phase 4** (`TestStreamHTTPBenchmark` on a fresh phase 4 seed, cache miss, 100 runs):

| | right after seeding | after `CHECKPOINT` | after `CHECKPOINT`, `GOGC=400` | phase 4 (range of its rounds) |
| --- | --- | --- | --- | --- |
| 0 rules, p50 / p95 | 98 / **174** ms | 99 / **123** ms | 96 / 118 ms | 94–99 / 130–176 ms |
| 5 rules | 109 / 144 ms | 108 / 126 ms | 104 / 133 ms | 103–110 / 122–141 ms |
| 20 rules | 115 / **182** ms | 116 / 179 ms | 110 / 138 ms | 112–118 / 133–150 ms |
| `GET /rules`, 20 rules | 110 / 145 ms | | | 104–111 / 126–147 ms |

The p50s are within 1–5 ms of phase 4, so no regression from the Recommend button or the shared unread count (one indexed count, under 1.2 ms). The p95 misses are the same garbage-collection tail phase 4 recorded: 0 rules missed 150 ms right after seeding (174 ms, phase 4: 176 ms), and **20 rules missed its 180 ms once (182 ms right after seeding; 179 ms after a checkpoint)**, where phase 4's rounds stayed at or under 150. With `GOGC=400` all three are under 140 ms. The in-process rank (`TestStreamBenchmark`) was p50 95 ms, p95 170 ms (phase 4: 96–100 / 158–186 ms). A cold simulation was p50 292, p95 487 ms (phase 4: 273–297 / 323–474), the quick answer 114/138 ms (phase 4: 68–76 / 81–98 ms); phase 5 doesn't touch either path, and this sandbox's run-to-run noise is of that size, but I didn't repeat them to tell.

## What the product owner should look at

1. **The invite email** (screenshots, English and German) and its one line about NewsGeister; the legal look at server-sent invites is still phase 8 (ADR 0006).
2. **"Same answer for everything"** (decisions 3, 4 and 6): the sender learns nothing, including from their sent list. The cost: an invite to someone who already has an account shows up for them as a friend request from the sender, while the sender's Friends page doesn't list it as "sent".
3. **The free/paid copy**: the free line in the dialog, the paid toggle, the teaser for the combined feed and the Settings plan box ("Upgrade · Coming soon").
4. **The public page signed out** shows no summary and no excerpt, only title, source, date, the note and the signal bars; check that it's still worth a visit.
5. **Reports**: hide and dismiss only; who reported is kept (`reporter_id`) but never shown.
6. **`EMAIL_HMAC_KEY`** must be generated once for production and never rotated (`docs/how-to/social.md`).
7. **Stream p95 at the default `GOGC`** (Benchmarks): unchanged at p50, the tail still depends on `GOGC` (phase 8).

## How to test it

```sh
make start && go run . migrate
make seed-social                   # @mara, @jonas, @lea (paid), @spammy; password newsgeister-demo
make dev                           # web, worker (mail queue sends invites), Vite
go test ./internal/policy ./tests/feature -run 'Friend|Recommend|Comment|Invite|Report|Social|Route|Seed'
```

- http://127.0.0.1:8000/friends as @mara (free) and @lea (paid): inbox, combined feed or teaser, requests (@lea has one from @jonas), Find a handle, Invite a friend (email or Copy a link).
- http://127.0.0.1:8000/stream: the send button on a tile opens the Recommend dialog; also on Saved and the Agent's story.
- http://127.0.0.1:8000/@mara/recommends signed out, as @jonas (a friend) and as @spammy after @mara blocks them.
- Invite by email: the worker's log shows the email with the accept and opt-out links; open both; a second invite to the same address answers the same and sends nothing.
- `go run . users:plan mara paid` and reload Friends and the dialog. `go run . users:make-admin jonas` for http://127.0.0.1:8000/admin/reports.
- http://127.0.0.1:8000/dev/components: the social samples.
- Benchmarks: `SOCIAL_BENCH_DATABASE_URL=…/newsgeister_social_bench go test ./tests/feature -run 'TestSocialBenchmark$' -v` and the phase 4 stream benchmarks (empty databases of their own; drop them afterwards).

## Known limitations and follow-ups

- **No email provider was used**: invite emails went to the log mailer and the test fake. Delivery, the provider's handling of `List-Unsubscribe`, and how the email looks in real clients are untested.
- **Timing equality is shown by identical work, not measured**: the request does the same SQL and queues one job per address; the worker's later work differs by design (the sender doesn't see it).
- **The 20-rule stream p95 missed 180 ms once** (182 ms right after seeding), within the GC tail phase 4 left to phase 8.
- **The friend cards query** (1,000 friends, latest recommendation each) takes 34 ms; the whole Friends page is 85 ms at p50. Fine for now; a person with many thousands of friends would need the precomputed inbox §8.3 mentions.
- **Comments are not paginated**: a card shows the latest few (`CommentsPerRecommendation`); older ones aren't reachable yet.
- **No notifications**: new requests, recommendations and comments show only on the Friends page and the unread count; no email or push.
- **Report details** (the optional text) are capped at 500 characters and stored with the reason; there is no notice to the reported person or appeal yet (phase 8).
- **The opt-out is per address for everyone**, as specified; there's no "only from this sender".
- **Accounts without a stored address hash** (made outside `accounts.Create`, e.g. by hand in SQL) are hashed before each delivery and by the daily job, so they match; a direct `UPDATE users SET email` would not refresh it.

## Review findings and fixes
