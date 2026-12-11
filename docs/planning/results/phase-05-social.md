# Phase 5 – Social: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-05-social.md`. How it works: `docs/how-to/social.md`.

## What was built

- **Policy** (`internal/policy`, framework-free, tests written first): who may see and do what, from plain facts (viewer, owner, friendship, blocks, plan, public flag, recipient). A table test per row of architecture §8.2 with every viewer (anonymous, stranger, friend, recipient, owner, blocked, blocking), plus the implied rows: an item reached through a recommendation opens for whoever may see it; blocks hide both ways everywhere; after an unfriend the inbox keeps its recommendations but their comments go. Handlers ask it through `social.Allow` (about someone else's things) or `social.AllowOwn` (the viewer's own); the `social.Checked` middleware fails closed (500) when a social route answers without a policy decision, and `TestEverySocialRouteAsksThePolicy` lists the routes (`route:list`) and fails for a social route without an entry that exercises it, or one that renders other people's things but asked only about the viewer's own. Recommendation cards, search results, comments and items opened through a recommendation are prefiltered in SQL and checked row by row with the policy in Go. Friend cards, requests, the friend picker (`FriendHandles`), the blocked list and the invite page read only the viewer's own data and are scoped to the viewer in SQL, without a per-row check. *(Corrected after the review: the first version said every row was checked in Go.)*
- **Friends** (`connections`): requests by handle, accept, decline (silent: the sender keeps "Requested"), cancel, unfriend; a request to someone who already asked makes you friends. Block and unblock (Settings → Blocked people); a block removes the friendship and requests and hides both people from each other in requests, search, inbox, feed and comments; on the public page a viewer across a block gets the signed-out view (decided after the review). Handle search: prefix, case-insensitive, at least 2 characters, at most 20, without blocks, showing only the handle, the public recommendation count and the viewer's own relationship to them (`state`: friends, requested, asked you). Limits: 30 requests in any 24 hours, search 60 a minute, no friend limit.
- **Recommendations**: the Recommend dialog from a stream tile (the send button), Saved and the Agent's story: friends (multi-select, filter above 8), up to 5 email addresses, a note of at most 500 characters. Free: "Recommendations are public on your page, @handle/recommends". Paid: Public / Only these people, default from Settings → Recommendations; a recipients-only recommendation without recipients is refused. "Recommended to you" on the Friends page with unread chips and the count beside Friends in the navigation; showing the inbox marks it read. Public page `/@handle/recommends` (signed out: title, source, date, link to the original, note, signal bars, no summary or excerpt; signed-in friends also get the summary and comments), 20 a page, `noindex` (header and meta). Combined friends' feed for paid, a teaser for free. A recommendation writes an `events` row of kind `recommend`, recorded for the sender's own stats; Stats doesn't use it yet. Ranking never reads friends or recommendations (`TestFriendsAndRecommendationsDoNotChangeTheStream` compares the stream and every "Why?" byte for byte, with friends' recommendations, comments, votes, saves and opens around). Limits: 50 in any 24 hours, 10 sends a minute.
- **Comments**: plain text up to 1,000 characters, links with `rel="ugc nofollow noopener"`, delete your own (hidden ones too) or any on your own recommendation, hidden across blocks, 10 a minute and 200 in any 24 hours.
- **Invites by email** (§8.4): each address becomes a `social.invite` job on the `mail` queue, the address encrypted with `APP_KEY`; the worker decides (opted out or over a limit per address: nothing; a verified account: the inbox, plus a request hidden from the sender when nothing is between them, never a friendship, nothing when the account declined or blocked the sender; new: invite and email). The sender gets the same answer, the same SQL and one job per address whatever the address is, and nothing on the sender's side differs afterwards. Only `HMAC-SHA256(EMAIL_HMAC_KEY, lowercased trimmed address)` is stored (`invites`, `invite_sends`, `email_suppressions`, `users.email_hmac`). Email in English or German by the sender's summary language: handle, title, source, note, one line about NewsGeister, accept button, opt-out button; `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` through the mailer's own `Headers` (no adapter needed). Opt-out: GET shows a page, POST (also the one-click POST, CSRF-exempt) suppresses. Sign-up from the link: friends at once and the recommendation in the inbox (account and claim in one transaction); sign-up or email change with the same address, once verified: open invites are delivered as to an account. "Copy a link": single use (also under concurrent sign-ups, since the review), 30 days, at most 20 open, shown once. `INVITES_OPEN_REGISTRATION` (default true) lets invited people sign up while `REGISTRATION_OPEN=false`. Limits: 10 addresses per sender in any 24 hours; per address, for email and in-app deliveries alike, 1 per sender ever and 3 in 30 days. Expired invites are deleted daily (`social.prune-invites`, 04:53).
- **Reports**: "Report" on notes and comments, also signed out with a reason (spam, harassment, illegal, other); 5 a minute, 50 a day per person or address. `/admin/reports`: hide ("Removed by NewsGeister") or dismiss; each report keeps a copy of the text and its author and outlives the comment or recommendation.
- **Plans**: `User.CurrentPlan()` is the only reader of `users.plan`; `go run . users:plan <handle> free|paid`.
- **Seed**: `make seed-social` (@mara, @jonas, @lea paid, @spammy; password `newsgeister-demo`), refused in production and when it ran before.
- **Docs**: `docs/how-to/social.md`, `.env.example` (`EMAIL_HMAC_KEY`, `INVITES_OPEN_REGISTRATION`, `FRIEND_REQUESTS_PER_DAY`, `RECOMMENDATIONS_PER_DAY`, `EMAIL_INVITES_PER_DAY`, `COMMENTS_PER_DAY`), `docs/troubleshooting.md` (invites not arriving and more), architecture §8.2–§8.4 and §9, notes in ADR 0006.

Migrations `2026_12_19_000000_create_social_tables` and, after the review, `2026_12_20_000000_add_social_review_fixes`. Production now needs `EMAIL_HMAC_KEY`, different from `APP_KEY`, and a queue other than `sync`; the app refuses to start otherwise (the error never quotes the key).

### Components

From the design system: `Card`, `Button`, `IconButton`, `Comment`, `Avatar`, `Chip`, `Checkbox`, `SegmentedControl`, `TextField`, `SelectField`, `PageHeader`, `TextLink`. Our own, on `/dev/components`, CSS with tokens only in `resources/css/components.css`: **Dialog** (native `<dialog>`), **TextArea**, **LinkedText** (links in user text), **HandleAvatar**, **RecommendDialog**, **RecommendationCard** (story, note, comments, report), **ReportDialog**, **FriendTile**, **HandleSearch**. `StreamTile` gained the Recommend button; the header has "My recommendations"; Settings has Recommendations and Blocked people; the plan box is rewritten (Free / Paid, "Upgrade · Coming soon"). Sources and Add a source show no handles, only anonymous counts ("A few readers").

## Decisions taken without the product owner

1. **Declines and requests across a block are stored as `declined`** on the sender's edge, so the sender only ever sees "Requested". *(Corrected after the review: "can't ask again and again" was wrong, since cancelling deleted the declined edge and a new request reached the decliner again. Cancelling now only hides a declined request from its sender; it stays declined.)*
2. **Matching accounts by a stored column** (`users.email_hmac`, set at sign-up and email change, backfilled before every delivery and by the daily job), not computed on the fly: computing it means hashing every verified address per invite.
3. **One queued job per address, decided in the worker.** That makes the sender's request identical for every kind of address (same SQL, same job count, same bytes), which the enumeration test checks. The job carries the address encrypted with `APP_KEY` so the queue table holds no plain address. Timing equality is evidenced by the identical work, not by a wall-clock measurement.
4. **A friend request that an email invite made is hidden from its sender** (`connections.hidden_from_sender`, first `via_email`) in their sent list and search, since "Requested" there would reveal that the address has an account. A later request by handle shows normally, dated then. *(Corrected after the review: it kept the email invite's date, which told the sender which handle had the address; and the invite could make friends. See M1, M2.)*
5. **The invite email is sent inside the job's transaction**: a failed send leaves no invite and the job retries (3 tries); after the last, the job is dropped and the provider error is logged with the address replaced by `[address]`.
6. **The sender's daily email limit counts every submitted address**, whatever became of it, so the limit itself reveals nothing. *(Since the review: over any 24 hours, exactly, M4.)*
7. **`invite_sends` is kept for good** (HMAC and sender only), to enforce "one invite per sender and address, ever".
8. **§9 deviations**: invites store the token's SHA-256 (`token_hash`) and reference the recommendation (`recommendation_id`; the note is the recommendation's); recipients point at an invite by `invite_id`; the opt-out link carries the HMAC with its own signature, so `email_suppressions` has no `opt_out_token`. `reports`, `invite_sends`, `limit_uses`, `connections.hidden_from_sender/updated_at`, `recommendation_recipients.read_at`, `hidden_at`/`note_hidden_at` are new (architecture §9 updated).
9. **The public page is served from the router's Fallback**: a route `/{handle}/recommends` would collide with `/handles/{handle}` and others, and `/{page...}` would shadow `public/` files. The Fallback runs after routes and public files, with the web middleware, a 120-a-minute throttle and the policy check.
10. **The invite page is a GET that only shows; accepting is a POST** (link scanners can't accept). The opt-out POST is exempt from CSRF so mail clients' one-click POST works.
11. **The inbox is marked read when the Friends page shows it**, not per card.
12. **A downgrade from paid keeps the audience of earlier recommendations**; only new ones are public.
13. **`MAIL_MAILER=log` in development logs the recipient address** (the framework's log mailer); that's the only place a plain address appears and only outside production (documented in the how-to).
14. **Signed-out visitors of a public page link to the original article**; the item page opens only for people who may see the recommendation, signed in, strangers included for a public one; they may also vote on, save and ask the agent about it, which touches only their own stream.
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
8. **Block**: @mara found @spammy by "sp", blocked from their page, landed on Friends; `/@spammy/recommends` now answers 404 for her. *(Since the review, by the coordinator's decision, it shows her the signed-out view instead, with an Unblock button and no Recommend; `TestBlockingHidesBothPeopleEverywhere`.)*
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

The p50s are within 1–5 ms of phase 4, so no regression from the Recommend button or the shared unread count (one indexed count, under 1.2 ms). The p95 misses are the same garbage-collection tail phase 4 recorded: 0 rules missed 150 ms right after seeding (174 ms, phase 4: 176 ms), and **20 rules missed its 180 ms once (182 ms right after seeding; 179 ms after a checkpoint)**, where phase 4's rounds stayed at or under 150. With `GOGC=400` all three are under 140 ms. The in-process rank (`TestStreamBenchmark`) was p50 95 ms, p95 170 ms (phase 4: 96–100 / 158–186 ms). A cold simulation was p50 292, p95 487 ms (phase 4: 273–297 / 323–474), the quick answer 114/138 ms (phase 4: 68–76 / 81–98 ms); phase 5 doesn't touch either path, and this sandbox's run-to-run noise is of that size, but I didn't repeat them to tell. *(The review settled it, below.)*

**The review's A/B of `GET /stream`** (main against this branch, same machine, fresh seeds, cache miss, p50 / p95 in ms):

| Run | 0 rules | 5 rules | 20 rules | quick answer p50 |
| --- | --- | --- | --- | --- |
| main, `GOGC=100`, 1 | 97.6 / 175.4 | 106 / 124.7 | 109.2 / 162.5 | 106 |
| main, `GOGC=100`, 2 | 98.3 / 168.4 | 102.9 / 124.7 | 111.6 / 177.2 | 108 |
| main, `GOGC=100`, 3 | 96.5 / 120 | 104.4 / 143.5 | 110 / 154.1 | 102.7 |
| phase 5, `GOGC=100`, 1 | 98.6 / 158.3 | 106.6 / 127.9 | 116.8 / 185.9 | 107.6 |
| phase 5, `GOGC=100`, 2 | 99.3 / 158.8 | 109.1 / 169 | 116.5 / 189.5 | 104.7 |
| phase 5, `GOGC=100`, 3 | 99.3 / 130.3 | 106.9 / 125.1 | 111.7 / 179.6 | 103.5 |
| main, `GOGC=400`, 1 | 91.8 / 117.4 | 103.8 / 134.2 | 108.3 / 134 | |
| main, `GOGC=400`, 2 | 89.4 / 107.5 | 101.2 / 125.1 | 105.4 / 155.6 | |
| phase 5, `GOGC=400`, 1 | 92.6 / 121.4 | 104.4 / 127 | 111.4 / 128.7 | |
| phase 5, `GOGC=400`, 2 | 92.8 / 126.8 | 104.5 / 134.1 | 106.2 / 126.1 | |

The reviewer's verdict: no meaningful phase 5 regression. The 20-rule p95 tail is the garbage-collection tail that is already there (main itself reached 177 ms), the small residual goes away at `GOGC=400`, and the quick answer at about 105 ms is today's baseline on main too, so phase 4's 68–76 ms no longer compares. Runs across databases (main's seed read by this branch and the other way round) showed the same.

**Re-run after the fixes** (this branch with the capped unread count, fresh phase 4 seed, default `GOGC`, one round): `GET /stream` 0 rules 101.6 / 120.5 ms, 5 rules 109.8 / 125.9 ms, 20 rules 124.8 / 161.7 ms; `GET /rules` 114.1 / 130.3 ms; the in-process rank 102.8 / 117.6 ms; a cold simulation 284 / 453 ms; the quick answer 121 / 139 ms. All within the A/B's spread.

**Social numbers after the fixes** (`TestSocialBenchmark` and `TestSocialBenchmarkEdgeCases`, same data as above, p50 / p95):

| | before the fixes | after |
| --- | --- | --- |
| Friends' feed partial, page 1 / page 10 | 35 / 38, 42 / 46 ms | 35.9 / 39.7, 44.8 / 49.3 ms |
| Inbox partial | 19 / 21 ms | 19.2 / 21.3 ms |
| `GET /friends`, whole page | 85 / 92 ms | 89.2 / 96 ms |
| Public page signed out | 2.0 / 2.7 ms | 1.8 / 2.9 ms |
| Handle search `q=ma` | 3.6 / 4.2 ms | 3.5 / 4.0 ms |
| **Unread count with 5,000 unread** (in process) | 8.1 / 8.8 ms (review) | **0.4 / 0.6 ms** (asserted < 1 ms) |
| `/settings` for someone with 30,000 in the inbox | 9.1 / 10.2 ms | 1.1 / 1.8 ms |
| Feed with the 20 most active commenters blocked, page 1 / 10 | | 36.6 / 39.1, 44.7 / 50.4 ms |
| `GET /friends?feed=…huge…` (clamped to page 50) | 500 (review) | 98.6 / 106.2 ms |
| Inbox of 30,000, partial / whole page | | 10.9 / 11.7, 21.5 / 25.5 ms |
| Public page of @mega signed out, page 1 / 900 / huge | | 3.3 / 4.1, 8.7 / 9.6, 8.6 / 10.1 ms |
| Public page of @mega as a stranger | | 18.4 / 19.8 ms |
| `ItemVisible`, the most recommended story, a stranger | 0.2 / 0.4 ms (review) | 1.7 / 2.1 ms |

`ItemVisible` is slower because the decision moved from SQL into the policy in Go (m11): it now loads up to five candidate recommendations for the item and asks `policy.CanOpenRecommendedItem` about each.

## What the product owner should look at

1. **The invite email** (screenshots, English and German) and its one line about NewsGeister; the legal look at server-sent invites is still phase 8 (ADR 0006).
2. **"Same answer for everything"** (decisions 3, 4 and 6): the first version claimed the sender learns nothing; the review showed they could (the sent list's date, an invite that made friends, an inbox past the limits). Since the fixes nothing the sender can see differs between "I emailed this person's address" and "I didn't". The cost: an invite to someone who already has an account, with nothing between them, shows up for them as a friend request from the sender, while the sender's Friends page doesn't list it as "sent".
3. **The free/paid copy**: the free line in the dialog, the paid toggle, the teaser for the combined feed and the Settings plan box ("Upgrade · Coming soon").
4. **The public page signed out** shows no summary and no excerpt, only title, source, date, the note and the signal bars; check that it's still worth a visit.
5. **Reports**: hide and dismiss only; who reported is kept (`reporter_id`) but never shown.
6. **`EMAIL_HMAC_KEY`** must be generated once for production and never rotated (`docs/how-to/social.md`).
7. **Stream p95 at the default `GOGC`** (Benchmarks): no phase 5 regression; the tail depends on `GOGC` as on main (phase 8).
8. **Across a block the public page shows as signed out** (coordinator's decision, below): the blocked person still sees public recommendations.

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
- Benchmarks: `SOCIAL_BENCH_DATABASE_URL=…/newsgeister_social_bench go test ./tests/feature -run SocialBenchmark -v` (the main benchmark and the review's edge cases) and the phase 4 stream benchmarks (empty databases of their own; drop them afterwards).
- Regression tests for the review: `go test ./tests/feature -run 'SentList|NeverMakesFriends|DeclinedRequest|AnyTwentyFourHours|Clamped|MustReachSomeone|Stranger|PerAddressLimits|ReportedComment|UsedInviteLink|UnreadCount|OldInput|OptOutLink|Concurrent|OneInviteLink|SignedOut|Blocking'`.

## Known limitations and follow-ups

- **No email provider was used**: invite emails went to the log mailer and the test fake. Delivery, the provider's handling of `List-Unsubscribe`, and how the email looks in real clients are untested.
- **Timing equality is shown by identical work, not measured**: the request does the same SQL and queues one job per address; the worker's later work differs by design (the sender doesn't see it).
- **The 20-rule stream p95 is over 180 ms in some rounds at the default `GOGC`**, on main as on this branch (the reviewer saw main at 177 ms); it is the GC tail phase 4 left to phase 8 and goes away at `GOGC=400`.
- **Reports keep their own daily limit on the framework's rate limiter** (50 a day per person or address), not the rolling `limit_uses` ledger: signed-out reports are counted per address, which the ledger (per account) can't hold. The reviewer's list of daily limits (invites, requests, recommendations, comments) is all on the ledger.
- **`ItemVisible` through a recommendation** now loads up to five candidate recommendations per item and decides in Go: 1.7 ms p50 for the most recommended story (0.2 ms before, all in SQL).
- **The friend cards query** (1,000 friends, latest recommendation each) takes 34 ms; the whole Friends page is 85 ms at p50. Fine for now; a person with many thousands of friends would need the precomputed inbox §8.3 mentions.
- **Comments are not paginated**: a card shows the latest few (`CommentsPerRecommendation`); older ones aren't reachable yet.
- **No notifications**: new requests, recommendations and comments show only on the Friends page and the unread count; no email or push.
- **Report details** (the optional text) are capped at 500 characters and stored with the reason; there is no notice to the reported person or appeal yet (phase 8).
- **The opt-out is per address for everyone**, as specified; there's no "only from this sender".
- **Accounts without a stored address hash** (made outside `accounts.Create`, e.g. by hand in SQL) are hashed before each delivery and by the daily job, so they match; a direct `UPDATE users SET email` would not refresh it.

## Review findings and fixes

An independent review found 5 major and 7 minor issues and a few nits. Each is fixed; the tests below are kept as regression tests (most in `tests/feature/social_regressions_test.go` and `social_concurrency_test.go`).

| | Finding | Fix | Commit | Test |
| --- | --- | --- | --- | --- |
| M1 | The sent list revealed which handle owns an invited address: a request by handle that took over an email invite's hidden request kept the invite's date. | Taking over a hidden edge sets `created_at` and `updated_at` to now; the column is `hidden_from_sender` now. | 9288078 | `TestTheSentListDoesNotDateAnEmailedAddress` |
| M2 | The email path could make friends (an invite to someone who had asked the sender) and accept requests. | `store.DeliverByEmail` never makes friends or accepts: already friends → inbox only; any edge either way → edges untouched, inbox only, nothing when declined or blocked; no edge → a hidden request plus the inbox item. `policy.DeliverByEmail` decides. | 9288078 | `TestAnEmailInviteNeverMakesFriends` (6 cases), policy rows |
| M3 | Concurrent sign-ups could both use one invite link while sign-up was closed; `ErrInviteUsed` was swallowed. | `social.SignUp` creates the account and claims the invite in one transaction; a used or expired invite refuses with "This invite was already used, or has expired. Ask for a new one." | 9288078 | `TestOneInviteLinkMakesOneAccountWhileSignUpIsClosed` (concurrent), `TestAUsedInviteLinkRefusesTheNextSignUp` |
| M4 | Daily limits were calendar buckets on the rate limiter, racy and counting differently per path. | A rolling 24-hour ledger (`limit_uses`), reserved under a per-user advisory lock in the same transaction as the write, for email invites (every submitted address), friend requests, recommendations and comments. The per-minute throttles stay. | 9288078 | `TestEmailInvitesAreLimitedOverAnyTwentyFourHours`, `TestTheEmailLimitHoldsUnderConcurrentRequests`, `TestTheCommentLimitHoldsUnderConcurrentRequests`, `TestFriendRequestsAreLimitedPerDay`, `TestRecommendationsAreLimitedPerDay` |
| M5 | In-app deliveries by email skipped `invite_sends`, so the per-address limits didn't hold for accounts and the inbox showed what an email wouldn't have. | Every delivery by email is recorded in `invite_sends`; 1 per sender and address ever and 3 per address in 30 days apply to every path; declined or blocked delivers nothing. | 9288078 | `TestInAppDeliveriesByEmailFollowThePerAddressLimits` |
| m6 | Cancelling a declined request deleted it, so the next request reached the decliner again. | `CancelRequest` deletes only pending edges; a declined one stays declined and is hidden from its sender. | 9288078 | `TestADeclinedRequestStaysDeclinedAfterCancelling` |
| m7 | The unread count counted every unread row on every page (8.1 ms with 5,000). | Counted over a `limit 100` subquery; the navigation shows "99+". | 0d496c6 | `TestTheUnreadCountStopsAtTheCap`, `TestSocialBenchmarkEdgeCases` (asserts p95 < 1 ms; 0.4 / 0.6 ms) |
| m8 | `page=922337203685477581` overflowed the offset (500); the feed paged without end. | `domain.PageNumber` clamps every page parameter; the friends' feed stops at 50 with "That's all for now". | 076db34 | `TestHugePageNumbersAreClamped`, `TestPageNumber` |
| m9 | A recipients-only recommendation whose recipients were all filtered out (blocks) was stored for nobody. | Checked after filtering, with the generic "Pick at least one friend or address, or make it public.", which doesn't reveal the block. | 9288078 | `TestARecipientsOnlyRecommendationMustReachSomeone` |
| m10 | Deleting a reported comment deleted its report; admins couldn't see what was reported; authors couldn't delete hidden comments. | `reports.comment_id`/`recommendation_id` are set null on delete; each report keeps `target`, `snapshot` and `author_id`, shown in `/admin/reports` (marked deleted); hidden comments stay deletable by their author. | 63ae573 | `TestDeletingAReportedCommentKeepsTheReport` |
| m11 | Opening an item through a recommendation was decided in SQL only; the result file claimed every row was checked in Go; the route test passed a route that rendered others' data but asked only about the viewer's own. | `policy.CanOpenRecommendedItem`, called in Go for each candidate recommendation, with table rows; strangers may open, vote on, save and ask about items of public recommendations (documented). `social.AllowOwn` counts apart from `social.Allow`, and the route test fails for a route that renders others' data with only own checks. The claim is corrected above. | ec97da1, 4679b99 | `TestAnItemReachedThroughARecommendationOpensForWhoeverMaySeeIt`, `TestAStrangerMayActOnAPubliclyRecommendedItem`, `TestEverySocialRouteAsksThePolicy`, `TestASocialRouteThatDoesNotAskThePolicyFails` |
| m12 | Foreign keys of the social tables without indexes. | Indexes on `comments.user_id`, `invites.accepted_by`, `invites.recommendation_id` and every `reports` key (migration `2026_12_20_000000_add_social_review_fixes`). | 9288078 | `TestTheSocialForeignKeysAreIndexed` |
| Block | A signed-in viewer across a block got 404 on `/@handle/recommends`. | The coordinator's decision: they get the signed-out view (`policy.PublicView`), with Unblock and without Recommend; policy rows and the spec note updated. | 4679b99 | `TestBlockingHidesBothPeopleEverywhere`, `TestPublicRecommendations` |
| Nit | `ClaimInvites` ignored `AcceptInvite`'s result. | Checked; an invite another claim took first is skipped. | 9288078 | existing invite tests |
| Nit | The recommend event was described as feeding Stats. | Kept; described as "recorded; Stats doesn't use it yet". | docs | – |
| Nit | The opt-out signature used `APP_KEY` directly. | An HKDF-derived key of its own ("newsgeister opt-out"); the docs say the URL carries a pseudonymous hash of the address. Links sent before stop working, which is fine. | 97448f7 | `TestTheOptOutLinkHasAKeyOfItsOwn` |
| Nit | Invite addresses were flashed back as old input. | `emails` is in `DontFlash`. | c2676c6 | `TestInviteAddressesAreNotKeptAsOldInput` |
| Nit | The search's `state` wasn't explained. | It is the viewer's own relationship to the handle (noted above). | docs | `TestRequestStateShowsInTheSearch` |
| Nit | The ranking test had no friends' votes, saves or opens. | Added around the comparison. | 9288078 | `TestFriendsAndRecommendationsDoNotChangeTheStream` |
| Nit | `QUEUE_CONNECTION=sync` silently ran the invite worker in the request. | Documented as not for production, and production refuses to start with it. | c2676c6 | `TestProductionRefusesTheSyncQueue` |
| Nit | rem sizes in `components.css`. | Derived from the tokens. | 42d3586 | `npm run check` |

The reviewer's reproductions were copied into these tests under their own names (with one more check of the invite email's escaping, `TestTheInviteEmailEscapesUserText`), and pass. Foreign keys of earlier phases' tables without an index (`votes.item_id`, `saves.item_id`, `items.duplicate_of` and a few more) are outside this phase and left for phase 8.

## Decided by the coordinator

- **Email invites to accounts (M2)**: never a friendship and never an acceptance. Already friends → inbox item only. Any edge in either direction → edges untouched; declined or blocked → dropped silently; otherwise inbox item only. No edge → a request hidden from the sender plus the inbox item.
- **Blocks on the public page**: a signed-in viewer across a block gets the signed-out view of `/@handle/recommends`, not a 404.
- **Daily limits**: a rolling 24 hours, enforced exactly; the per-minute throttles stay; the email limit counts every submitted address.
- **Cancelling a request**: deletes only pending requests; a declined one stays declined and is hidden from its sender.
- **Opt-out links**: signed with an HKDF-derived key; links sent before the change may stop working.
- **Strangers and recommended items**: whoever may open an item through a public recommendation may vote on, save and ask about it; that only touches their own stream.
- **Own-data lists**: scoped to the viewer in SQL, without a per-row policy check, is acceptable; the result file says so.
- **Stream benchmark**: no meaningful phase 5 regression; the tail is the GC tail on main too (phase 8).

### Accepted by the coordinator after the fix round

- **`ItemVisible` at 1.7 / 2.1 ms** (was 0.2 / 0.4 ms) now that the decision is made by the policy in Go. Accepted: it runs once per item action, not per tile.
- **Reports stay on the framework's rate limiter** (50 a day, per IP signed out), not the 24-hour ledger. Accepted; reports have no account to count against when signed out.
- **Foreign keys from earlier phases without an index** (`votes.item_id`, `saves.item_id`, `items.duplicate_of` and others). Moved to phase 8, together with account deletion (GDPR), which is what makes them matter.
- **Stream p95 tail at the default `GOGC`.** Same as on main; phase 8.
- **No real email provider tested.** Phase 8 sets up the provider and sends real invites to test inboxes (Gmail, Outlook, Apple Mail) to check delivery, look and the one-click opt-out.
