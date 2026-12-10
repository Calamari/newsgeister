# Phase 1 – Ingest: result (draft)

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-01-ingest.md`.

## What was built

- **Domain and core** (`internal/domain`, `internal/ingest`, no Laravel Go imports): Source and Item with their states and health; feed fetching with conditional GET; robots.txt per host; one request per host at a time with a 2 s gap; adaptive interval (10 min – 6 h) and exponential backoff, `failing` after 5 failures; article extraction (text, minimal HTML, extractor version); URL canonicalisation; 64-bit simhash dedup (≤ 3 bits, 7 days); reading minutes. Storage interfaces live in `internal/ingest/store.go`, implemented in `internal/store` (plain SQL through the framework's `db.From`, passed in from `services`).
- **Fetcher** (`cmd/fetcher`, `fetcher:run`, `--once`): claims due sources in batches with a lease (`FOR UPDATE SKIP LOCKED`), polls them concurrently (default 4), inserts new entries as `discovered` items and queues one `items.process` job each, spaced by the host delay.
- **Worker job** `items.process`: fetch article → raw HTML to `raw/YYYY/MM/DD/<id>.html` on the `s3` disk (MinIO) → extract → `item_contents` → dedup → `ready` / `duplicate` / `failed`. Continues from the item's state after a crash; releases itself while the host is busy; retries network and server errors (30 s, 2 min, 10 min), fails for good after 4 errors. Daily `raw-html.prune` job (03:17) deletes raw HTML after 30 days.
- **Schema**: one migration adding `sources.last_fetched_at`, `consecutive_failures`, `last_error`; `items.guid`, `fetched_at`, `error`, `duplicate_of`; unique `(source_id, canonical_url)`; indexes on `items.created_at` and `(source_id, created_at)`. Architecture §5 and §9 updated.
- **Seeds**: 26 feeds (11 German, 15 English) in `database/seeders/data/sources.json`, 4 of them the product owner's (`"origin": "owner"`).
- **Admin**: `/admin/sources` and `/admin/sources/{id}` with Fetch now, behind Basic auth (`ADMIN_USER` / `ADMIN_PASSWORD`, 404 when unset), built from the design system.
- **Design system wiring**: `@ds` alias (Vite + TypeScript) to `resources/design-system/components/src`; `app.css` loads `tokens.css`, `components/bundle.css` and our `components.css`. Tailwind is kept only for the template welcome page, in its own `welcome.css` loaded by that page (welcome rebuild left for phase 3). The error page is rebuilt from design system parts. Design system files are unchanged.
- **Component library**: `/dev/components` (only with `APP_ENV=local`, 404 otherwise, feature-tested) shows every design system component grouped core / product / charts / layout, then our own. `make components` builds and serves it. AGENTS.md now asks for every new component to be added there.
- **Make**: `make fetch-once`, `make seed`, `make components`; `make fetcher` help updated.
- **Docs**: `docs/how-to/ingest.md`, troubleshooting entries, local setup (seed, fetcher, component library).
- **Tests**: unit tests in `internal/ingest` (RSS 2.0, Atom, broken feed, 304, robots disallow and 5xx, redirect, oversized body, HTTP errors, private address refusal, user agent and no personal headers, canonicalisation, simhash, reading time, interval, backoff, health, politeness, extraction incl. legacy charset and non-article pages) and feature tests (fetcher `--once` → database queue → worker → contents, raw HTML on a fake disk, duplicate detected; unchanged feed; failing feed with backoff; 404 articles; busy host release; raw HTML pruning; seeding; admin 404 / 401 / pages / fetch now; component library local-only).

### Components

From the design system: Logo, PageHeader, Card, DataTable, StatTile, StatusBadge, Chip, Button (plus everything on `/dev/components`). AppShell and SideNav were not used for admin: AppShell needs a person's handle and feed visibility, and SideNav is limited to the six product areas.

Our own, in `resources/js/components/` (CSS in `resources/css/components.css`, tokens only), all on `/dev/components`:

| Component | Why |
| --- | --- |
| `AdminShell` | Frame for `/admin`: the AppShell look (reuses its `ng-shell` classes and `Logo`) without handle, visibility or SideNav. |
| `Notice` | Flash message or last error: a small `Card` with a `StatusBadge`. Composed, no new styling. |
| `FactList` | Label/value grid for a source's details inside a `Card`; no design system component shows key/value pairs. |
| `TextLink` | Inertia link styled `ink`, `accent` on hover; the design system has no plain link component. |
| `Stack`, `Row`, `CardHeading`, `Lines` (`Layout.tsx`) | Layout helpers the README describes in words (wrapping rows of cards with `space-20`, `title-section` card headings, stacked lines in a table cell). |
| `HealthStatus`, `ItemStatus` (`SourceStatus.tsx`) | Map source health and item state to `StatusBadge` / `Chip` with their words. |

## Decisions taken without the product owner

- **go-readability from `codeberg.org/readeck/go-readability/v2`** instead of `go-shiori/go-readability`: the go-shiori module is deprecated in favour of this maintained fork.
- **robots.txt with `github.com/jimsmart/grobotstxt`** (Google's parser ported) instead of `temoto/robotstxt`: temoto wrongly blocked `uebermedien.de/feed/` (it lets `Disallow: */feed/` beat a longer-or-equal `Allow`, RFC 9309 says the opposite). Status handling is ours: 4xx = allow all, 5xx = disallow all for 10 min.
- **Feeds disallowed by robots.txt are dropped from the seeds**, not exempted: ZEIT (`Disallow: /` for all agents, plus a §44b UrhG text-and-data-mining reservation) and netzpolitik.org (`Disallow: /feed/`). Respecting robots.txt for feeds was the safer default.
- **SSRF guard** (`code.dny.dev/ssrf`): no requests to private, loopback or link-local addresses, since source URLs will come from users later. The configured HTTP proxy is allowed. Tests switch it off with `INGEST_ALLOW_PRIVATE_NETWORKS`.
- **Minimal HTML via `bluemonday`**: keeps text structure, links (`rel=nofollow`) and images; drops classes, styles, scripts and embeds.
- **Simhash over the distinct words of the text**, not word shingles (too fragile: one edited word pushed 40% of copies past 3 bits) and not word frequencies (function words made unrelated articles look alike in the smoke run). FNV-1a plus a MurmurHash3 finalizer for even bits. Measurements under Benchmarks.
- **Texts under 50 words are not deduplicated** (too little text for a stable simhash).
- **The original of a duplicate** is the oldest ready item within 3 bits from the last 7 days (or an extracted one with a lower id); `cluster_id` of an original is its own id.
- **Same canonical URL in the same source = duplicate**; a `<link rel=canonical>` to a site's home page is ignored (some sites point every page there).
- **Pages that fail readability's "readerable" check fail with `no article text`** (found in the smoke run: tagesschau video and live pages extracted to identical menus and became duplicates of each other).
- **Feed entries older than 7 days are skipped**, so a new source doesn't pull its archive.
- **Interval** = half the mean gap between the latest ten dated entries, bounded 10 min – 6 h; backoff 10, 20, 40 … min up to 6 h.
- **Claiming by lease**: the fetcher sets `next_fetch_at` to now + 10 min inside the `SKIP LOCKED` claim, so the lock is short and a crashed fetcher's sources come back after the lease.
- **Politeness is per process**: the fetcher and each worker process keep their own per-host slot; two processes may hit one host at the same time. Cross-process limits wait for a measured need.
- **Busy hosts**: a job waits up to 5 s for its host (or not at all when another job is already waiting for it), then releases itself with a random extra delay of up to a minute (releases are not errors). The fetcher spaces a source's new jobs by the host delay. Without this, the database queue (oldest job first) had all workers waiting on one host: the smoke run went from about 0.6 to about 3 items a second with the change.
- **Item jobs**: 4 errors at most within 6 h (`RetryFor` + `MaxErrors`), backoff 30 s / 2 min / 10 min, 2 min timeout.
- **Raw HTML** is stored as fetched; retention deletes whole day folders.
- **Fetch now** only makes the source due; the running fetcher picks it up within 15 s (no fetching in the web request).
- **Admin data** comes from `internal/store` queries, not Laravel models (the store already has the SQL; no duplicate models).
- **Basic auth middleware is our own** (a dozen lines): the framework has none.
- **Storage interfaces sit with their consumer** (`ingest.Store`), not in `domain`; `domain/doc.go` and architecture §4.1 say so now.
- **Extractor version** = `go-readability <module version> / <our revision>` (revision 2 since the readerable check).
- **Local admin credentials in `.env.example`** (`admin` / `newsgeister-admin`), marked local only.
- **Component library groups** follow the design system's code split (core, product, charts, layout), as asked, rather than the manifest's seven groups.

## Smoke run results

Fresh database, `db:seed sources`, then `fetcher:run` and `queue:work --concurrency=8` against the real feeds from 15:22 to 15:50 UTC on 10 Dec 2026 (fetcher 27 minutes; the worker was restarted twice to pick up the fixes below). 55 feed fetches, none failed, 3 answered 304. 1,094 items: 864 ready, 209 failed, 16 duplicates, 5 still retrying.

| Source | Origin | Health | Items | Ready | Failed | Duplicates | Pending | Failure causes |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | --- |
| Deutschlandfunk Nachrichten | suggested | ok | 38 | 38 | 0 | 0 | 0 | – |
| FAZ aktuell | suggested | ok | 133 | 132 | 0 | 1 | 0 | – |
| Golem.de | suggested | ok | 41 | 41 | 0 | 0 | 0 | – |
| heise online | suggested | ok | 152 | 152 | 0 | 0 | 0 | – |
| SPIEGEL Schlagzeilen | suggested | ok | 32 | 24 | 0 | 8 | 0 | – |
| Süddeutsche Topthemen | suggested | ok | 15 | 2 | 13 | 0 | 0 | HTTP 403 Forbidden (13): bot protection |
| t3n | suggested | ok | 19 | 19 | 0 | 0 | 0 | – |
| tagesschau | suggested | ok | 68 | 64 | 0 | 4 | 0 | – |
| taz | suggested | ok | 51 | 51 | 0 | 0 | 0 | – |
| Übermedien | suggested | ok | 7 | 7 | 0 | 0 | 0 | – |
| ZDFheute Nachrichten | owner | ok | 132 | 69 | 63 | 0 | 0 | no article text (63): video pages and phoenix media player embeds |
| Al Jazeera | suggested | ok | 25 | 0 | 25 | 0 | 0 | disallowed by robots.txt (25): articles are disallowed, the feed is not |
| Ars Technica | suggested | ok | 20 | 20 | 0 | 0 | 0 | – |
| BBC News | suggested | ok | 32 | 31 | 1 | 0 | 0 | no article text (1): video page |
| Hacker News front page (daily) | owner | ok | 6 | 0 | 6 | 0 | 0 | no article text (6): the daily digest page is a list of links |
| LWN.net headlines | suggested | ok | 15 | 1 | 14 | 0 | 0 | no article text (8): subscriber-only articles show a short notice; HTTP 403 Forbidden (6) |
| Nature | suggested | ok | 75 | 74 | 0 | 1 | 0 | – |
| NPR News | suggested | ok | 10 | 0 | 5 | 0 | 5 | robots.txt of www.npr.org fails: HTTP/2 INTERNAL_ERROR (5, curl gets the same; 5 still retrying) |
| Product Hunt | suggested | ok | 41 | 0 | 41 | 0 | 0 | HTTP 403 Forbidden (41): bot protection |
| Simon Willison's Weblog | suggested | ok | 26 | 9 | 17 | 0 | 0 | no article text (17): short link and quote posts fail the readerable check |
| TechCrunch | suggested | ok | 20 | 20 | 0 | 0 | 0 | – |
| The Guardian World | suggested | ok | 47 | 46 | 0 | 1 | 0 | – |
| The New York Times | owner | ok | 24 | 0 | 24 | 0 | 0 | HTTP 403 Forbidden (24): bot protection |
| The Verge | suggested | ok | 10 | 10 | 0 | 0 | 0 | – |
| TLDR Tech | owner | ok | 5 | 5 | 0 | 0 | 0 | – |
| WIRED | suggested | ok | 50 | 49 | 0 | 1 | 0 | – |
| **Total** | | | **1094** | **864** | **209** | **16** | **5** | |

Health stayed `ok` for every source: all feeds load; the failures are article pages.

**Failure causes** (209): no article text 95 (video, live, digest, subscriber-only and very short pages), HTTP 403 84 (bot protection at Product Hunt, NYT, Süddeutsche, some LWN pages), robots.txt 25 (Al Jazeera disallows its article paths), NPR 5 (its `www` host resets HTTP/2 requests for robots.txt, from Go and from curl).

**Duplicates** (16): tagesschau 4 were video pages whose extracted menus matched (before the readerable fix); SPIEGEL 8 and FAZ 1 are interactive or "storytelling" pages where readability finds only a feedback box or the menu (the FAZ story is hidden with `visibility: hidden` until JavaScript runs), so their texts are identical; WIRED, Guardian and Nature 1 each were unrelated articles 3 bits apart, which the final simhash fixes (see below). No true copy showed up in 27 minutes: the seeds rarely republish within one source, and cross-outlet "same story" isn't simhash's job.

**Systematic issues found and fixed during the run**

1. Workers queued on one host: the database queue serves the oldest job first, so after the first fetch every worker waited for the same host and throughput was about 0.6 items/s. Jobs now wait at most 5 s, never queue behind another waiter, and are released with a random delay: about 3 items/s afterwards.
2. Video and live pages (tagesschau, ZDF, BBC) extracted to navigation and became duplicates of each other: pages that fail readability's readerable check now fail with `no article text`. In a 300-page sample this hit only such pages, but in the full run it also hit 17 short Simon Willison posts (see "look at").
3. Unrelated articles within 3 bits: simhash over word frequencies lets function words dominate. Re-measured offline on the 867 extracted texts of this run: with distinct words no unrelated pair is within 5 bits (13 pairs were within 3 before). The run's numbers above are from the earlier hash; the fix landed after it.

Fetch intervals after the run adapted from 10 min (news sites) to 6 h (Übermedien, the daily digests); NYT 12 min, WIRED 20 min, The Verge 52 min, Ars Technica 64 min, Simon Willison 2 h, LWN 3.9 h.

## Benchmarks measured

| What | Result |
| --- | --- |
| First fetch of all 26 feeds (4 at a time) | 19 s, 1,080 new items |
| Worker throughput, 8 concurrent, 2 s per host | ~0.6 items/s before the busy-host fix, ~3 items/s after (bounded by the per-host gap) |
| Extraction (`Extract`) on 300 real pages (median page 236 KB) | 8.5 ms average |
| `BenchmarkExtract` (synthetic 10 KB page) | 0.8 ms/op |
| `BenchmarkSimhash` (5 KB text) | 0.15 ms/op |
| Near-duplicate query, 200,000 items, 100,000 in the 7-day window | 20 ms (index on `created_at`, then a scan with `bit_count`) |
| Dedup quality, 867 texts / 375,000 pairs | final hash: 0 unrelated pairs within 5 bits; a copy with a teaser line and 1 edited word stays within 3 bits 68% of the time, within 5 bits 88% |

## What the product owner should look at

- **Robots.txt for feeds.** We drop ZEIT and netzpolitik.org because their robots.txt disallows the feed. Feed readers usually ignore robots.txt for feeds a person subscribed to; do we want the same for user-added feeds later (articles would still respect robots.txt)? Related: several German publishers declare a text-and-data-mining reservation (§44b UrhG); summarising articles with an LLM in phase 2 needs a legal look.
- **Sources that block us**: NYT (owner feed) and Product Hunt answer 403 to every article, Süddeutsche too; Al Jazeera's robots.txt disallows its articles. Keep them (headline-only items, no text) or remove them? We don't fake a browser.
- **The two daily-digest feeds** (Hacker News front page, TLDR) give one item a day that points to a digest page, not to stories. hnrss.org's front-page feed lists the stories; switch?
- **Non-article pages fail with `no article text`**: right for ZDF and tagesschau videos, but it also drops short posts (17 of 26 from Simon Willison) and LWN subscriber pages. Options: keep such items with the feed's own summary/content (feeds like Simon Willison's carry the full post) — our suggestion for phase 2 — or accept the loss.
- **Dedup threshold**: the spec's 3 bits holds up (no false matches with the final hash), but catches lightly edited copies only 68% of the time; 5 bits catches 88% with still no false matches in this sample. Keep 3 or move to 5?
- **Hosting fonts**: Lexend from Google Fonts (design system) needs self-hosting before launch (GDPR).
- The admin pages and `/dev/components` as screens: http://localhost:8000/admin/sources and http://localhost:8000/dev/components.

## How to test it

```shell
make setup && make start && make migrate
make seed
make fetch-once                      # "Fetched 26 sources: … new items, … failed."
go run ./cmd/worker --concurrency=8  # Ctrl+C when the queue is empty
make web                             # or make dev
```

- Admin: http://localhost:8000/admin/sources, user `admin`, password `newsgeister-admin` (from `.env.example`). Open a source, press Fetch now, watch "Last fetched" change after the fetcher's next round (`make fetcher` running).
- Component library: `make components`, then http://localhost:8000/dev/components (needs `APP_ENV=local`, the default in `.env.example`).
- Tests: `make test`, `make lint`.
- Data: `make psql`, queries in `docs/how-to/ingest.md`.
- In sandboxes that export `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`, unset them first (troubleshooting).

## Known limitations and follow-ups

- **Lexend is loaded from Google Fonts** by the design system's `bundle.css` (`@import url(https://fonts.googleapis.com/…)`), so every page view sends the visitor's IP to Google. Under GDPR (LG München, 2022) that needs self-hosting before launch: a launch-readiness item. The welcome page also still loads Instrument Sans from fonts.bunny.net.
- Politeness is per process; several workers on one host can exceed one request at a time per host.
- The first fetch of all seeds queues about 1,000 articles; draining takes a while because each host is fetched one page at a time with a 2 s gap.
- Daily-digest feeds (Hacker News front page, TLDR) yield one item per day that links to a digest page, not to stories.
- Sites that block bots (HTTP 403) fail; we don't disguise the user agent.
- Simhash catches copies, not "same story from another outlet"; that needs embeddings (phase 2+).
- Non-article pages fail with `no article text`; they could be skipped quietly instead of counted as failures.
- The framework's pagination views use Tailwind classes; we have no paginated screen yet, so they're unstyled if used.
- Welcome page still uses Tailwind and the Laravel template look; rebuild in phase 3.
- `raw-html.prune` needs the scheduler (`schedule:run` via cron, or `schedule:work` locally) to run.
