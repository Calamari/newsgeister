# Phase 3 – Personal stream: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-03-stream.md`.

## What was built

- **Accounts** (framework auth): registration (which never says whether an address has an account, so it signs nobody in), email verification, email changes confirmed by link, login, logout, password reset; social login for Google, GitHub and Microsoft, each shown only when its keys are set; a new social account picks a handle at `/signup/handle` first. Account mail is queued on its own `mail` queue, which the worker takes first. `REGISTRATION_OPEN` closes sign-up. Dev mail goes to the `log` mailer; Resend for production is documented.
- **Handles**: citext, stored lowercase, 3–30 letters, digits or `_`; reserved words in `internal/domain/reserved_handles.txt` (a reserved word plus `_` is reserved too); live availability check (`GET /handles/{handle}`, throttled); the old handle stays reserved for its owner for 90 days after a rename (`handle_reservations`), so a handle changes at most once a day. `users.name` is gone. Pages see only id, handle and role; the email appears only in the owner's Settings.
- **Admins by role**: `users.is_admin`, `users:make-admin <handle> [--revoke]`. `/admin/*` answers 404 to non-admins and sends guests to sign in. Basic auth is removed.
- **Rate limits** on login, registration, reset links and resets, social callbacks and sign-ups, verification mail and links, Settings and email changes, the handle check, votes, events, and discovery (5 a minute and 30 an hour per user).
- **Shell**: `UserShell` (the design system's AppShell layout + SideNav, folded behind a Menu button on phones: Stream, Sources, Friends, Stats, Agent, Settings; handle and Sign out in the header; "Go ad-free" goes to the plan box). Friends, Stats and Agent show a calm "Coming soon" card. The landing page is rebuilt from the design system; the template welcome page, its Tailwind CSS and the Tailwind plugin are gone.
- **Sources**: subscriptions with a mode ("Everything that passes my filter" / "Only strong matches"), topics, pause and remove. The Sources page has My sources and Catalogue tabs, search, stories a week, average signals, status, anonymous reader counts ("a few readers" below five) and "Popular in the catalogue", which (with the "Something else?" card) only shows once two sources the person doesn't follow have at least three readers each.
- **Add a source**: a queued discovery (`discovery` queue) goes through the ingest client (SSRF guard, robots.txt, host delay). It finds feeds by the address itself, by `<link rel="alternate">` (section feeds included) and by common feed paths, trying at most ten addresses on at most three hosts. Found feeds become preview sources, which are neither fetched nor listed until someone subscribes. Their latest three entries are processed ahead of the backlog (`discovery` and `enrich-preview` queues) while the page polls. A known source is reused. Feeds without dates say so instead of "fewer than one story a week".
- **Translations**: a `translation` task in the AI gateway; `TranslateSummary` jobs on the `summaries` queue (deduplicated per item and language). Translations are off without an Anthropic key; nothing is faked.
- **Ranking v0** (`internal/rank`, framework-free):
  - hard filters: facts, and AI only when an LLM scorer gave it with enough confidence; a missing signal hides nothing
  - features: taste similarity, topic matches, source affinity, freshness, a high-hype penalty
  - one story per cluster, "only strong matches", at most two stories of a source per block of seven
  - taste vector: a decayed signed sum of embeddings, from 30-day half-lives; off unless the embedding model is listed as keeping its meaning in its first 256 dimensions
  - templated "Why?" lines, with one honest low-rank reason
  - weights and templates are in `docs/how-to/stream.md`.
- **Stream** (`stream/`, `handlers/stream`):
  - the ranking is computed once per visit and device and cached for an hour; unread stories (per cluster) come first; Show more continues without repeats after a change of sources or Settings
  - blocks of seven in the design system's `Mosaic` layouts; "Shuffle layout · n of 3"; Show more (Inertia merge prop)
  - tiles: cover image (https only) or `CoverArt`; source · time · reading minutes; the title links via `/items/{id}/open`; the "what" in the reader's language with a fallback and `lang`; type and label chips when the scorer was sure; signals with "not scored yet" and "AI ?"; Why?; save, like and dislike (optimistic)
  - header "N of M unread"
  - empty states point to Sources and the catalogue
- **Saved** view (`/saved`), reachable from the stream header, last saved first.
- **Events**: the `events` table is partitioned by month and gets three months ahead daily (`events.partitions`, under an advisory lock). It records impressions (≥ 50 % visible for 1 s, batched, at most 100 per request), opens (not from other sites), votes and saves/unsaves, and only for stories the person can see.
- **Settings**: profile (handle with the availability check and the rename rule; email "Never shown to other people", changed by link with the current password); the three Sliders with the explanation line and which AI values hide stories; "Show Why? on every tile"; summary language (English, Deutsch) and "What and why" as Coming soon; presentation (Mosaic current, the other two locked with "Private plan"); the plan box with a disabled "Go ad-free · Coming soon". One primary "Save changes".
- **Schema**:
  - users: `handle`, `is_admin`, `plan`, `settings`, `provider`/`provider_id`, `pending_email`
  - new tables: `handle_reservations`, `user_tastes`, `subscriptions`, `source_discoveries`, `votes`, `saves`, `events`
  - generated columns on `item_enrichments`: `taste_embedding halfvec(256)`, `facts`, `ai_confidence` (numbers only), `llm_scored`
  - expression statistics on the publication time
  - architecture §7.2 and §9 are updated
- **Docs**: `docs/how-to/accounts.md` and `docs/how-to/stream.md` (with the benchmark command). Troubleshooting covers mail in the worker log, a missing verification link, the Vite manifest, an empty stream, and summaries in another language. Local setup, `.env.example` (`STREAM_WINDOW_DAYS`) and the data model are updated.
- **Tests**:
  - feature tests: accounts (16), settings (8), sources and Add a source with fixture servers (8), stream (17), visibility (3), queues (1)
  - unit tests for the ranking features, the source mix, the Why? templates, affinity, taste and freshness
  - a Go benchmark of the scoring
  - the stream benchmark as a test that is skipped without `STREAM_BENCH_DATABASE_URL`

### Components

From the design system: AppShell, SideNav, PageHeader, Card, Button, IconButton, TextField, SelectField, Checkbox, Slider, SegmentedControl, OptionCard, DataTable, StatusBadge, Chip, SignalBars, CoverArt, Mosaic layouts (`MOSAIC_LAYOUTS`), Logo, Icon.

Our own, new in `resources/js/components/` (CSS in `resources/css/components.css`, tokens only), all on `/dev/components`:

| Component | Why |
| --- | --- |
| `UserShell` | The signed-in frame: the AppShell layout + SideNav + the handle in the header. SideNav links become Inertia visits. It uses AppShell's classes rather than the `AppShell` component, because it leaves out the "Public feed" chip (feeds aren't public), adds Sign out and, on phones, a Menu `Button` that folds the SideNav away (`aria-expanded`, focus to the first link, Escape closes). |
| `GuestShell` | The frame of the signed-out screens (logo, one narrow column), reusing the AppShell classes. |
| `HandleField` | A `TextField` that checks availability while typing and says so in its hint. |
| `SocialButtons` | One `Button` per configured social login; nothing without keys. |
| `StorySignals` | `SignalBars` for values that may be missing: "not scored yet" as one empty track, and "AI ?" when the AI confidence is low. The design system's bars need three numbers. |
| `StreamTile`, `StreamMosaic` | The design system's `StoryTile`/`Mosaic` need numeric signals, always show "Why?" in some sizes, have no `lang` and offer a "tell the agent" action that doesn't exist yet. These copy the tile sizes and parts (CoverArt, Chip, IconButton, the tile type classes) and add missing signals, the Why? setting, `lang` on translated text and the open link. Below 720 px a CSS media query puts the picture of a `side` tile on top (`app-tile--side`). |

## Decisions taken without the product owner

- **Unread and visits** (kept by the coordinator, D3): a visit starts when the stream's first page opens after 30 minutes without stream activity. Unread means no story of the cluster was opened, and none was shown (an impression) before the current visit, so stories seen in this visit stay unread until the next one. The ranking is cached per visit and device and takes only stories published before the visit started, so Show more continues the same order. Changing subscriptions or Settings drops the cached rankings; Show more then ranks the rest anew without the stories already shown (review F5).
- **Order: unread first, then the rest**, each part by score, at most 350 stories (50 blocks). Without this, read stories would sit between unread ones.
- **Taste similarity uses the first 256 of the 1024 embedding dimensions** (normalised, `halfvec`, a generated column kept in the row). The full vectors are TOASTed, and reading 50,000 of them alone took 600 ms. That only holds for embedding models whose leading dimensions stand on their own; they are listed in `nested_256_models`, and taste similarity is off for any other model (review item 11). The ranking needs order, not exact cosine. No vector index (the spec's "add one only if needed": not needed).
- **The SQL query applies the hard filters again** (facts, AI, strong-only) so that hidden rows never reach Go. `rank.Rank` still applies them, so the rules are tested in one place and SQL is an optimisation. The two must stay in step.
- **Weights and thresholds are hand-picked**: taste 1.0, topic 0.6, affinity 0.4, freshness 1.0 with an 18 h half-life, hype −0.8. "Close to stories you liked" needs similarity ≥ 0.5 and "Unlike stories you liked" ≤ −0.3. On the dev data, 256-dim similarities between random stories have a median of 0.19 and a p90 of 0.33, so 0.5 means clearly close. These numbers have not been checked against real votes yet.
- **"Only strong matches" without topics and before the first like shows nothing.** That is honest but could surprise; the Add a source step says what a strong match is.
- **Open is a GET** (`/items/{id}/open` records the event and redirects), so middle-click and "open in new tab" work. Only http/https URLs are followed.
- **Images are https only**; anything else gets `CoverArt` (no mixed content, no `data:` URLs).
- **Votes**: `PUT {value: -1|0|1}`, where 0 takes the vote back. The taste update is a job on the `reading` queue over the latest 500 votes, with a 30-day half-life.
- **Save events are recorded only when something changed**, so double clicks don't inflate the stats later.
- **Account mail on its own queue (`mail`)**: in the smoke run, verification mail waited behind ~900 ingest jobs on `default`.
- **Discovery "stories a week"** is `null` when the feed carries no dates. The Go blog showed "carry no dates", but it really had no story in the last week.
- **Show more keeps the URL at `/stream`** (`preserveUrl`). A reload starts from the first block of the same visit.
- **The Saved view** uses the stream's tiles and blocks, last saved first, without ranking.
- **Translations are queued when the stream renders** a story whose summary exists only in another language. They are deduplicated for an hour per item and language.
- **The "what and why" summary length** shows as Coming soon (coordinator D7): there is no "why" summary yet.
- **No fourth "tell the agent" action** on tiles until the Agent exists.
- **Below 720 px a `side` tile puts its picture on top** (CSS, coordinator D5): in one column, the side picture squeezed the text to a few words per line.

## Smoke run results

On the dev database with real feeds, Laya as the active scorer, Voyage through the proxy, and no Anthropic key. Processes: web, a worker started by hand with `--queue=mail,discovery,default`, the enrich worker (`enrich-preview,enrich`), the summaries worker and the fetcher. (At the time `make worker` took only some queues; since the review it takes every queue, see `docs/how-to/local-setup.md`.)

1. Playwright signed up `smoke_reader`. The verification link came from the worker's log (the `log` mailer); opening it landed on Sources. (Since the review, sign-up doesn't sign in: the link asks to sign in first.)
2. Subscribed to all 27 seed sources.
3. Stream: **811 stories, 808 unread** (3 were shown in an earlier visit), `hasMore` true. The tiles show real stories (Guardian, NYT, The Verge, heise, …) with signals from Laya, excerpts instead of summaries (no key), chips, and "Why? New from {source}." Of the 882 `ready` stories in the window, 574 were not scored yet (the Laya backlog). They show as "not scored yet" and are ranked by freshness. 55 of the 308 scored stories were hidden by AI > 85, and 2 by facts < 30.
4. Save, like and Show more: the save appears in Saved (total 1). The vote produced a taste vector (`user_tastes`, 1 vote). 13 impressions were recorded, and Show more added the second block (14 tiles).
5. Add a source with `https://go.dev/blog/`: it found "The Go Blog · Atom" and showed the three latest stories at once ("Not scored yet / Scoring…"). Laya scored them 1.5–2.3 minutes after discovery, ahead of the backlog.
6. Problems found and fixed along the way (separate commits): verification mail stuck behind ingest (now the `mail` queue); "carry no dates" shown for a quiet feed; squashed side tiles on phones; a second primary button on Sources and Settings.

These screenshots are from before the review; the screens changed by the review are in "Review findings and fixes".

Screenshots (deviceScaleFactor 2):

| Screen | 1440 px | 390 px |
| --- | --- | --- |
| Stream | [stream-1440](phase-03/stream-1440.png) | [stream-390](phase-03/stream-390.png) |
| Sources | [sources-1440](phase-03/sources-1440.png) | [sources-390](phase-03/sources-390.png) |
| Add a source | [add-a-source-1440](phase-03/add-a-source-1440.png) | [add-a-source-390](phase-03/add-a-source-390.png) |
| Settings | [settings-1440](phase-03/settings-1440.png) | [settings-390](phase-03/settings-390.png) |

## Benchmarks

Numbers after the review round; the first build's numbers and how they got there are kept below. On this sandbox (4 cores, Postgres 17 + pgvector in Docker), each database of its own and dropped afterwards.

The seed (`tests/feature/stream_bench_test.go`): 30 subscribed sources, 50,000 `ready` items spread over the last 71 hours (all in the 3-day window), 10 % in clusters, random 1024-dim embeddings, half with summaries, topics on some subscriptions, a taste vector, 200 votes and 3,000 events. The 200k database adds 150,000 older items outside the window, so `items` holds 209,400 rows and `item_enrichments` 200,000.

**Rank, in the test process** (100 runs after a warm-up; "rank" is everything the page does before rendering):

| Step | 50k p50 | 50k p95 | 200k p50 | 200k p95 |
| --- | --- | --- | --- | --- |
| Candidates query | 67.6 ms | 85.7 ms | 77.2 ms | 90.7 ms |
| Scoring in Go | 15.1 ms | 33.8 ms | | |
| Affinities and read clusters | 7.4 ms | 31.8 ms | | |
| **Rank, all of it** | **86.3 ms** | **114.6 ms** | **101.3 ms** | **131.4 ms** |
| Tiles of one block | 1.5 ms | 1.8 ms | | |

Affinities and read clusters run while the candidates query runs, so their time mostly hides in it.

**Through HTTP** (the reviewer's client: `cmd/web` built with `go build`, `APP_DEBUG=false`, signed in, the cached ranking deleted before every request; three series of 100 per kind at the final commit):

| `GET /stream`, no cached ranking | p50 | p95 | max |
| --- | --- | --- | --- |
| 50k, full page | 89–104 ms | 111–132 ms | 143–155 ms |
| 50k, Inertia visit | 91–105 ms | 114–130 ms | 128–185 ms |
| 200k, full page | 101–103 ms | 128–132 ms | 140–151 ms |
| 200k, Inertia visit | 102–107 ms | 126–137 ms | 138–151 ms |

At the start of the review round the same client measured p50 141 ms and p95 175 ms at 50k. Over the round, one of 26 series of 100 at 50k reached a p95 of 152.5 ms (a full page, measured while other benchmarks ran); the rest stayed at or below 145 ms. Other requests: the cached stream ~4 ms, Show more ~4 ms, a save ~2 ms, events and votes 3–4 ms, Sources 41–62 ms.

What changed (F8):

| Change | Effect |
| --- | --- |
| `SubscriptionCounts` dropped from the stream; "has sources" is a cheap `exists`, lazy, so Show more skips it | one query less per page |
| The candidates query is planned with its arguments (`pgx.QueryExecModeExec`) | the prepared statement's generic plan estimated ~250 rows for the window and used nested loops over 50,000; at 200k it read all of `item_enrichments`. With its arguments the estimate is 50,300 for 50,000, so no extended statistics are needed |
| Subscriptions passed as arrays instead of joined | a smaller plan |
| Rows scanned through a pgx connection of its own instead of `database/sql` | scanning 50,000 rows several times faster |
| The query runs in a read-only transaction with `parallel_setup_cost = 0`, `parallel_tuple_cost = 0.01` | a parallel hash join over `item_enrichments` at 200k |
| Affinities and read clusters concurrently with the candidates | ~7 ms off the critical path |

Tried and dropped: splitting the candidates by source or id over concurrent queries (worse p95), one aggregated row (much worse), `parallel_workers` on the tables (no effect). `GOGC=400` lowered the HTTP p95 by about 10 ms in one test; it is left to deployment.

### First build (before the review)

| Step | p50 | p95 | max |
| --- | --- | --- | --- |
| Candidates query (38,972 rows after the SQL filters) | 77–79 ms | 91–105 ms | 94–108 ms |
| Scoring in Go (36,290 stories after cluster dedup) | 16 ms | 21 ms | 22 ms |
| Affinities and read items | 3 ms | 17 ms | 18 ms |
| **Rank, all of it** | **107–111 ms** | **137–147 ms** (three runs: 138.7, 146.5, 136.9) | 145–155 ms |
| Tiles of one block (7 stories) | 1.4 ms | 1.6 ms | 2.2 ms |

These were measured in the test process only; through HTTP the reviewer measured a p95 of 175 ms, above the target. From 791 ms p95 at first: a `halfvec(256)` taste column in the row instead of TOASTed vectors (230 ms); summaries in their own query, a fenced subquery, faster Go scoring (~160 ms); generated `facts`/`ai_confidence` columns and expression statistics on the window (126–147 ms).

## What the product owner should look at

Points 1, 2, 4, 5, 6 and 8 of the first build were decided by the coordinator (D1–D7 below). Still open:

1. **Ranking weights and the taste thresholds** are hand-picked (Decisions). They need a look with real votes after a week of use.
2. **Laya's labels are often off** (a story about Israel's new prime minister with the chips "Interview, Climate, Economy"), and Laya is usually at least 0.8 sure of them, so D6 hides few of them. Consider hiding Laya's labels and type entirely until its rubric improves (phase 2).
3. **Sign-up no longer signs in** (F1): after the form, people open the link and sign in once. That's the price of not telling anyone which addresses have an account.
4. **The design system** needs two follow-ups: a collapsed navigation for phones in AppShell (we built a Menu button in `UserShell`, D4), and a phone layout for `side` tiles in `Mosaic` (ours is CSS in `components.css`, D5).

## How to test it

Automated (no keys, no Laya, no internet; Postgres from `make start`):

```shell
make lint
make test                      # go test ./... and the frontend type check
npm run check && npm run build
go test ./internal/rank ./tests/feature -run 'Stream|Saved|Impression|Vote|Opening|Summar|Event|Show|Empty|Settings|Source|Discover|Subscri|Regist|Handle|Login|Password|Verif|Social|Admin'
```

Benchmark (its own database; see `docs/how-to/stream.md`):

```shell
docker compose exec postgres createdb -U postgres newsgeister_bench
STREAM_BENCH_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:5436/newsgeister_bench go test ./tests/feature -run StreamBenchmark -v
docker compose exec postgres dropdb -U postgres newsgeister_bench
```

By hand:

```shell
make start && make migrate && make seed
make dev                       # web, the worker (mail, discovery, ingest) and Vite
make fetcher                   # new stories
make scoring                   # signals, embeddings (VOYAGE_API_KEY), summaries with ANTHROPIC_API_KEY; needs make laya without a key
```

Test account recipe:

1. Open http://127.0.0.1:8000/register and choose a handle (try a taken one, a reserved one such as `admin`, and `@Mixed_Case`), an email and a password.
2. Copy the `/email/verify/…` link from the worker's output (the `queue` lines of `make dev`), open it and sign in.
3. For the admin pages, run `laravel users:make-admin <handle>` (or `go run . users:make-admin <handle>`) and open http://127.0.0.1:8000/admin/sources.

Then try these:

- http://127.0.0.1:8000/sources: Catalogue tab → add a few sources. My sources: pause, remove, mode and topics.
- http://127.0.0.1:8000/sources/add: try `https://go.dev/blog/` or `https://www.theverge.com`; the three previews fill in their signals as scoring finishes. A private address such as `http://127.0.0.1` is refused.
- http://127.0.0.1:8000/stream:
  - "N of M unread"; Shuffle layout; Show more; save, like and dislike; the title opens the article
  - come back after 30 minutes: the stories you saw count as read and move down
  - change a subscription in another tab, then Show more: the next block follows without repeats
  - on a phone width (390 px): the Menu button opens and closes the side nav
- http://127.0.0.1:8000/saved: the saved stories; unsave removes one.
- http://127.0.0.1:8000/settings:
  - the sliders change what the stream hides on the next load of the stream or the next Show more
  - change the email: it needs the current password, and the new address counts once its link is opened
  - "Show Why? on every tile"; summary language
  - rename the handle: the old one stays yours for 90 days; a second rename the same day is refused
- http://127.0.0.1:8000/dev/components (`APP_ENV=local`): UserShell, GuestShell, HandleField, SocialButtons, StorySignals, StreamTile, StreamMosaic.
- Social login: set e.g. `GITHUB_CLIENT_ID`/`GITHUB_CLIENT_SECRET` and register the callback `APP_URL/auth/github/callback`; the button appears on sign-in and sign-up.

## Known limitations and follow-ups

- **No Anthropic key here**: no summaries and no translations were made for real. Tiles show excerpts, and the translation path is tested with the fake translator only.
- **Mail in dev is the `log` mailer** (Laravel Go v0.3 has no SMTP). Resend is documented but not tried.
- **Social login is tested with fakes only**; no real provider round trip. The first build's test linked an account with the same spelling of the email, so it missed the case bug the review found (F7).
- **The HTTP p95 (111–137 ms) leaves some headroom** under 150 ms on this sandbox. More subscriptions or a longer window will need precomputed candidates (architecture §7.2).
- **The candidates query bypasses the framework's query log**: it runs on a pgx connection of its own for speed. It also lowers the parallel costs for its own transaction only.
- **Topic matching still uses all labels**, also the ones the scorer was unsure of and the tile hides (D6).
- **Taste vectors on 256 dimensions** rank by an approximation of the full cosine. Fine for ordering, but not usable as an exact similarity elsewhere.
- **Visits live in the session**: each device has its own visit and cached ranking, though reading (opens, impressions) is shared.
- **Impressions from a closing tab** are sent with `keepalive` on `pagehide`. Browsers may still drop the last batch (at most 5 s of impressions).
- **`events` gets three months ahead**, but old partitions are not yet rolled up or dropped (Stats, phase 4+).
- **The catalogue is empty for someone subscribed to everything**; "Popular in the catalogue" is then hidden.
- **Design system**: no collapsed navigation on phones and no phone layout for `side` tiles (PO point 4); `StoryTile`/`Mosaic` can't show missing signals, so we have our own tile (Components).
- **The reserved handles list stays embedded** in the binary (`internal/domain/reserved_handles.txt`), as the review allowed (N4): a change needs a release.

## Review findings and fixes

An independent review found the points below; all are fixed on this branch. The reviewer's repro tests became the tests named here.

| Finding | Fix | Commit | Tests |
| --- | --- | --- | --- |
| F1 Sign-up told whether an email had an account | Sign-up answers the same either way and signs nobody in; the owner of a taken address gets a note (at most hourly). Email changes answer a taken address like a free one. | e6eda23 | `TestSigningUpWithATakenEmailGivesNothingAway`, `TestAnEmailChangeToATakenAddressGivesNothingAway`, `TestPeopleResetTheirPassword` (same answer for unknown addresses) |
| F2 An email change took effect at once | The new address waits in `users.pending_email` until a signed link (1 h) sent to it is opened; the change needs the current password or, without one, a fresh sign-in with the provider. Settings stay reachable before verification. Throttled: Settings 10/min, email changes 5/min, the link 6/min. No lockout. | e6eda23 | `TestANewEmailCountsOnceItsLinkIsOpened`, `TestAMistypedAddressCanBeCorrectedBeforeVerifying`, `TestAccountsWithoutAPasswordSignInAgainToChangeTheirEmail` |
| F3 Actions by id on any source or item | Subscribing takes only active sources or previews of the person's own discoveries; open, vote, save and impressions only for stories of their subscriptions (paused too), saves or own previews; anything else is a 404. Open follows only http(s) article URLs. | 63340b0 | `TestStoriesOfSourcesSomeoneDoesNotFollowStayOutOfReach`, `TestAPreviewIsOpenToThePersonWhoseDiscoveryFoundIt`, `TestSavedStoriesStayOpenAfterUnfollowing` |
| F4 Discovery fetched every linked feed | At most ten candidate addresses on at most three hosts (the page's and two others). | cb547e2 | `TestDiscoverTriesOnlyAFewOfTheFeedsAPageLinks`, `TestDiscoveryCandidatesStayOnAFewHosts` |
| F5 Show more repeated or skipped stories after a change or expiry | Candidates end at the visit start; the cache key holds the person, the visit (per device, in the session) and a generation that changes of sources or Settings raise. A Show more without a cached ranking ranks again without the clusters already shown in the visit; page 1 always ranks in full. | 3d1000d | `TestShowMoreContinuesAfterTheSubscriptionsChange`, `TestShowMoreContinuesWhenTheRankingExpiresInALongVisit`, `TestTwoDevicesKeepTheirOwnStream` |
| F6 Read state per item, not per story | A cluster is read once any of its items was opened, or shown in an earlier visit. | 3d1000d | `TestAStoryIsReadOnceAnyCopyOfItWasOpened` |
| F7 Social login missed accounts by email case | The provider's email is lowercased before the lookup and when stored; `socialsignups.Store` checks again that sign-up is open (N8). | ea090c0 | `TestSocialLoginLinksAnExistingAccountByEmail`, `TestClosingSignUpStopsAHalfFinishedSocialSignUp` |
| F8 HTTP p95 above 150 ms | See Benchmarks: `SubscriptionCounts` dropped, custom plans, pgx scanning, parallel workers, concurrent reads. 50k: p95 111–132 ms; 200k: 126–137 ms. | d119466, ba2294a, 3d1000d | the stream benchmark |
| F9 "What and why" | D7 | 48e5d44 | `TestSettingsRejectValuesOutOfRange` |
| N1 Taste updates waited behind ingest | `UpdateTaste` on the `reading` queue; `make worker` and `cmd/worker` take every queue (`jobs.Queues`), mail first. | 0387c8b | `TestATasteUpdateDoesNotWaitBehindIngest` |
| N2 | D5 | 51de3d2 | |
| N3 Partition race; opens from other sites | Partitions are created in a `DO` block under `pg_advisory_xact_lock` (four concurrent runs: no errors; without the lock: duplicate-table errors). Opens with `Sec-Fetch-Site: cross-site` redirect but record nothing; requests without the header count. | 68506fb | the open test asserts nothing is recorded cross-site |
| N4 Renames unthrottled | A handle changes once a day. The reserved list stays embedded. | e6eda23 | `TestTheOwnerMayTakeTheirOldHandleBack` |
| N5 "Often read" from one open; hype line too often | "You often read" needs three opens in 90 days; "High hype, so ranked low." only when the penalty cost the story a place. | 3d1000d | `TestHypeLoweredOnlyWhenItCostAPlace`, the Why? cases |
| N6 Sources with few readers sorted by exact count | Below five readers they sort as one group, by title, so the order doesn't leak counts. | 34d83cd | `TestTheCatalogueCountsReadersAnonymously` |
| N7 Queue docs | `docs/how-to/local-setup.md` lists every queue and has a production worker note. | 0387c8b | |
| N8 Cancel link; `UserShell` | Cancel is a design system `Button` with `href` (6c8cfcc). `UserShell` uses AppShell's classes instead of the component (Components table). | 6c8cfcc, ea090c0 | |
| N9 `ai_confidence` failed on a non-number | The generated column reads the value only when it is a JSON number. | 3d1000d | |
| 11 256 dimensions for any model | `nested_256_models` in the embedding task's defaults; other models switch taste similarity off with a warning; similarity and the taste only use embeddings of the configured model. | 92d4b6c, 3d1000d | `TestTasteNeedsAnEmbeddingModelWithNestedDimensions` |

Corrected claims of the first build: Show more did not always continue the same order (F5); "Changing Settings applies right away" held for a reload, not for Show more; side tiles are no longer switched in `StreamTile`; the smoke run's worker queues were set by hand, not by `make worker`; the benchmark was measured in the test process only, not through HTTP.

Screenshots after the review (deviceScaleFactor 2), on the dev database: the stream's first block now mixes five to six sources (before: seven from the Guardian World). At 390 px, Menu opens the nav with `aria-expanded="true"` and focus on "Stream"; Escape closes it and returns focus to Menu.

| Screen | 1440 px | 390 px |
| --- | --- | --- |
| Stream | [stream-1440-review](phase-03/stream-1440-review.png) | [stream-390-review](phase-03/stream-390-review.png), Menu open: [menu-390](phase-03/menu-390.png) |
| Settings | [settings-1440-review](phase-03/settings-1440-review.png) | [settings-390-review](phase-03/settings-390-review.png) |

## Decided by the coordinator

- **D1 Source mix**: at most two stories of one source per block of seven; the next best stories of other sources fill the block, and a source repeats only when nothing else is left (`rank.Mix`, `TestMixKeepsAtMostTwoStoriesOfASourcePerBlock`).
- **D2 Which AI values hide**: only an LLM scorer's AI value with a confidence of at least 0.5 hides a story at "Hide stories with AI above" (default kept at 85). Laya's AI value shows as "AI ?". Settings and `docs/how-to/stream.md` say so (`TestOnlyALanguageModelsAIValueHidesAStory`).
- **D3 Unread**: the definition and the 30-minute gap stay; unread holds per cluster (F6) and is documented.
- **D4 Phone navigation**: below 720 px the SideNav folds behind a Menu `Button` in `UserShell` (`aria-expanded`, `aria-controls`, focus to the first link, Escape closes and returns focus, a visit closes it). `UserShell` is on `/dev/components`.
- **D5 Side tiles**: switched by a CSS media query (`app-tile--side`), not `useNarrow`, so the first render is right. Design system follow-up: a phone layout for `side` tiles in `Mosaic`.
- **D6 Chips**: label and type chips only when an LLM scorer gave them or the confidence is at least 0.8 (`TestOnlySureLabelsShowOnTiles`).
- **D7 "What and why"**: shown as a disabled option, "Coming soon"; the stored length is always "what" (48e5d44).

- **Follow-up for phase 4: Laya's labels.** D6 hides few of Laya's chips, because Laya is usually at least 0.8 sure. Phase 4 reworks labels anyway, since agent rules become global labels. It should then show label and type chips only from the LLM scorer, and recheck Laya with the eval set.
- **The trailers of commit c26017a are malformed.** It stays as it is: the squash merge replaces it on main, and fixing it would need a force-push.
- **GOGC stays at the Go default.** Tuning it is a deployment choice for phase 8.
