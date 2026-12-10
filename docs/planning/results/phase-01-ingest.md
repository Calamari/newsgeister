# Phase 1 – Ingest: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-01-ingest.md`.

## What was built

- **Domain and core** (`internal/domain`, `internal/ingest`, no Laravel Go imports): Source and Item with their states and health; feed fetching with conditional GET; robots.txt per origin, also for each redirect target; one request per host at a time with a 2 s gap, across all processes; adaptive interval (10 min – 6 h) and exponential backoff, `failing` after 5 failures; article extraction (text, minimal HTML, extractor version); URL canonicalisation; 64-bit simhash dedup (≤ 3 bits, 7 days); reading minutes. Storage interfaces live in `internal/ingest/store.go`, implemented in `internal/store` (plain SQL through the framework's `db.From`, passed in from `services`).
- **Fetcher** (`cmd/fetcher`, `fetcher:run`, `--once`): claims due sources in batches with a lease (`FOR UPDATE SKIP LOCKED`), polls them concurrently (default 4), inserts new entries as `discovered` items and queues one `items.process` job each, spaced by the host delay.
- **Worker job** `items.process`: fetch article → raw HTML to `raw/YYYY/MM/DD/<id>.html` on the `s3` disk (MinIO) → extract → `item_contents` → dedup → `ready` / `duplicate` / `failed`. Continues from the item's state after a crash; releases itself while the host is busy; retries network and server errors (30 s, 2 min, 10 min), fails for good after 4 errors. Scheduled jobs (`make scheduler`): `raw-html.prune` daily at 03:17 deletes raw HTML after 30 days; `items.sweep` every 5 minutes re-queues unfinished items whose job was lost.
- **Schema**: a migration adding `sources.last_fetched_at`, `consecutive_failures`, `last_error`; `items.guid`, `fetched_at`, `error`, `duplicate_of`; unique `(source_id, canonical_url)`; indexes on `items.created_at` and `(source_id, created_at)`. After the review: `host_turns` (cross-process politeness) and, on `items`, four generated simhash band columns with an index each plus `fetched_url` and `content_type`. Architecture §5 and §9 updated.
- **Seeds**: 26 feeds (11 German, 15 English) in `database/seeders/data/sources.json`, 4 of them the product owner's (`"origin": "owner"`).
- **Admin**: `/admin/sources` and `/admin/sources/{id}` with Fetch now and item counts of the last 7 days, behind Basic auth (`ADMIN_USER` / `ADMIN_PASSWORD`, 404 when unset, 429 after 5 wrong attempts a minute), built from the design system.
- **Design system wiring**: `@ds` alias (Vite + TypeScript) to `resources/design-system/components/src`; `app.css` loads `tokens.css`, `components/bundle.css` and our `components.css`. Tailwind is kept only for the template welcome page, in its own `welcome.css` loaded by that page (welcome rebuild left for phase 3). The error page is rebuilt from design system parts. Design system files are unchanged.
- **Component library**: `/dev/components` (only with `APP_ENV=local`, 404 otherwise, feature-tested) shows every design system component grouped core / product / charts / layout, then our own. `make components` builds and serves it. AGENTS.md now asks for every new component to be added there.
- **Make**: `make fetch-once`, `make seed`, `make components`, `make scheduler`; `make fetcher` help updated.
- **Docs**: `docs/how-to/ingest.md`, troubleshooting entries, local setup (seed, fetcher, component library).
- **Tests**: unit tests in `internal/ingest` (RSS 2.0, Atom, broken feed, 304, robots disallow and 5xx, redirects incl. robots.txt of the target and too many redirects, oversized body, HTTP errors, private address refusal with and without a proxy, environment proxy ignored, a turn per redirect host, user agent and no personal headers, canonicalisation, simhash, reading time, interval, backoff, health, politeness in and across processes, extraction incl. legacy charset and non-article pages) and feature tests (fetcher `--once` → database queue → worker → contents, raw HTML on a fake disk, duplicate detected; unchanged feed answered with 304; failing feed with backoff; 404 articles; host busy in another process; host turns in the database; near-duplicate matching, cluster roots, concurrent copies on a committing database; re-extraction with the stored charset and address; lost-job sweeper; raw HTML pruning; seeding; startup check of the raw HTML disk; admin 404 / 401 / 429 / pages / 7-day counts / non-numeric ids / fetch now; component library local-only). The tests need no `.env` and no AWS settings.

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
- **SSRF guard** (`code.dny.dev/ssrf`): no requests to private, loopback or link-local addresses, since source URLs will come from users later; refusals are permanent (no retries). The environment's `HTTPS_PROXY` is ignored; only `INGEST_HTTP_PROXY` sends requests through a proxy, after the target host has been resolved and checked. Tests switch the guard off with `INGEST_ALLOW_PRIVATE_NETWORKS`.
- **Minimal HTML via `bluemonday`**: keeps text structure, links (`rel=nofollow`) and images; drops classes, styles, scripts and embeds.
- **Simhash over the distinct words of the text**, not word shingles (too fragile: one edited word pushed 40% of copies past 3 bits) and not word frequencies (function words made unrelated articles look alike in the smoke run). FNV-1a plus a MurmurHash3 finalizer for even bits. Measurements under Benchmarks.
- **Texts under 50 words are not deduplicated** (too little text for a stable simhash).
- **The original of a duplicate** is the oldest ready item within 3 bits from the last 7 days; `cluster_id` of an original is its own id, a duplicate takes its original's cluster root. Candidates come from four 16-bit simhash bands (a hash within 3 bits shares at least one band); dedup holds Postgres advisory transaction locks on the item's four band values, so near-copies are deduplicated one after the other.
- **Same canonical URL in the same source = duplicate**; a `<link rel=canonical>` to a site's home page is ignored (some sites point every page there).
- **Pages that fail readability's "readerable" check fail with `no article text`** (found in the smoke run: tagesschau video and live pages extracted to identical menus and became duplicates of each other).
- **Feed entries older than 7 days are skipped**, so a new source doesn't pull its archive.
- **Interval** = half the mean gap between the latest ten dated entries, bounded 10 min – 6 h; backoff 10, 20, 40 … min up to 6 h.
- **Claiming by lease**: the fetcher sets `next_fetch_at` to now + 10 min inside the `SKIP LOCKED` claim, so the lock is short and a crashed fetcher's sources come back after the lease.
- **Politeness across processes** (after the review): an in-process queue per host, then a turn in `host_turns`, claimed with one conditional upsert on the database clock and a token. A turn of a dead process runs out after 3× the request timeout (60 s). Our own code: no maintained package shares per-host turns through Postgres, and advisory locks would pin a connection for the whole request.
- **Busy hosts**: a job waits up to 5 s for its host (or not at all when another job of its process is already waiting for it, or another process's request to the host is running), then releases itself with a random extra delay of up to a minute (releases are not errors). The fetcher spaces a source's new jobs by the host delay. Without this, the database queue (oldest job first) had all workers waiting on one host: the smoke run went from about 0.6 to about 3 items a second with the change.
- **Item jobs**: 4 errors at most within 6 h (`RetryFor` + `MaxErrors`), backoff 30 s / 2 min / 10 min, 2 min timeout.
- **Raw HTML** is stored as fetched; retention deletes whole day folders.
- **Fetch now** only makes the source due; the running fetcher picks it up within 15 s (no fetching in the web request).
- **Admin data** comes from `internal/store` queries, not Laravel models (the store already has the SQL; no duplicate models).
- **Basic auth middleware is our own** (a dozen lines): the framework has none.
- **Storage interfaces sit with their consumer** (`ingest.Store`), not in `domain`; `domain/doc.go` and architecture §4.1 say so now.
- **Extractor version** = `go-readability <module version> / <our revision>` (revision 2 since the readerable check).
- **Admin credentials are empty in `.env.example`** (after the review): `/admin` is a 404 until a developer sets their own in `.env`. Wrong credentials: 5 a minute per address (the framework's `rate` package), then 429.
- **Lost jobs**: every attempt of an item job touches the item; `items.sweep` re-queues unfinished items untouched for 15 min (`ITEM_SWEEP_AFTER`), at most 1,000 per run.
- **Admin counts cover the last 7 days** instead of all items, so the page stays fast as the table grows.
- **The app refuses to start without the raw HTML disk** (`RAW_HTML_DISK`, default `s3`, which needs `AWS_BUCKET`): recorded as a configuration problem, so Laravel lists it at startup. CI sets `AWS_BUCKET` for its "binaries start" step.
- **Component library groups** follow the design system's code split (core, product, charts, layout), as asked, rather than the manifest's seven groups.

## Review findings and fixes

An independent review of the first draft found the following. Each fix has a test (named in brackets).

| # | Finding | Fix |
| --- | --- | --- |
| 1 | **Blocker**: CI failed: 6 feature tests faked an `s3` disk that only exists with `AWS_BUCKET`; in production a missing bucket made every item fail. | Tests write raw HTML to a faked `local` disk set in `tests.New`; the suite passes in a clean `git archive` checkout without `.env` or `AWS_*`. The app refuses to start when `RAW_HTML_DISK` names no disk (`RAW_HTML_DISK is set to …` / `AWS_BUCKET is required`). CI sets `AWS_BUCKET` for the binaries' start check. (`TestTheAppDoesNotStartWithoutTheRawHTMLDisk`) |
| 2 | Near-duplicate lookup walked `items_pkey` through the whole table (`order by id limit 1`): 74 ms at 350k rows, 250–440 ms at 1.5M. | Four generated 16-bit simhash band columns with an index each; candidates must share a band (exact for ≤ 3 bits), inside a materialized CTE so the planner can't walk the primary key. 1.5M rows: 474–515 ms → 1.0–1.8 ms (EXPLAIN under Benchmarks). (`TestNearDuplicatesMatchOnlyReadyItems`) |
| 3 | SSRF guard bypassed with `HTTPS_PROXY`/`HTTP_PROXY`: the dial went to the proxy, the target was never checked. | The transport ignores the environment's proxy. `INGEST_HTTP_PROXY` sends requests through a proxy; its `Proxy` function resolves and checks each target host first. Refusals are permanent. (`TestGetIgnoresTheEnvironmentsProxy`, `TestGetChecksTargetsBeforeHandingThemToTheProxy`) |
| 4 | Canonicalisation dropped queries with `;` (`?id=7;foo` → bare path), so later articles collided on `(source_id, canonical_url)` and vanished. | `url.ParseQuery`; when it fails, the query text is kept and only tracking parameters are cut. (`TestCanonicalize`, `TestQueriesThatNetURLRejectsKeepTheirArticle`) |
| 5 | A lost job (failed push after commit) left items unfinished forever. | Each job attempt touches its item; `items.sweep` (every 5 min, one runner) re-queues unfinished items untouched for 15 min. (`TestTheSweeperRequeuesItemsWhoseJobWasLost`) |
| 6 | `.env.example` enabled `/admin` with a published password. | Empty there; local setup says to set your own. |
| 7 | Per-host politeness only per process. | Turns in `host_turns`, shared by all processes, after the in-process queue; release-with-jitter unchanged; architecture §5 updated. (`TestPolitenessIsSharedBetweenProcesses`, `TestASharedTurnThatIsNeverEndedRunsOut`, `TestAnItemWaitsWhileAnotherProcessUsesItsHost`, `TestHostTurnsAreKeptInTheDatabase`) |
| 8 | Redirects skipped robots.txt and politeness. | `Get` follows redirects itself (at most 10): robots.txt of each target origin, SSRF check, the host delay for a same-host hop, the new host's turn for another host. (`TestGetChecksTheRobotsTxtOfARedirectTarget`, `TestARedirectToAnotherHostTakesThatHostsTurn`, `TestGetGivesUpAfterTooManyRedirects`) |
| 9 | Duplicate chains fragmented clusters; failed/duplicate items could be originals; two copies deduplicated at once could both become ready. | Only ready items are originals; a duplicate takes the original's cluster root and items that had joined it move along; dedup runs in a transaction holding advisory locks on the item's four band values. (`TestDuplicatesJoinTheClusterOfTheirOriginal`, `TestTwoCopiesDedupedAtOnceBecomeOneReadyItemAndADuplicate` on a committing database, which fails without the locks) |
| 10 | Admin index counted all items on each load (755 ms at 1.5M). | Counts of the last 7 days through the `created_at` index: 616–629 ms → 15–17 ms at 1.5M. (`TestTheAdminCountsCoverTheLastSevenDays`) |
| nit | Future entry dates stretched the interval. | Ignored. (`TestIntervalFollowsHowOftenASourcePublishes`) |
| nit | IPv6 hosts lost their brackets. | Kept. (`TestCanonicalize`) |
| nit | Re-extraction from stored HTML lost charset and final URL. | `items.fetched_url` and `content_type`, used when re-extracting. (`TestStoredHTMLIsExtractedWithItsOriginalCharsetAndAddress`) |
| nit | `ItemWithCanonicalURL` matched failed items. | Skips them. (`TestAFailedItemDoesNotOwnItsCanonicalURL`) |
| nit | Pruning used a recursive listing. | Lists years, months, days one level at a time. (`TestPruningDeletesRawHTMLPastItsRetention`) |
| nit | Non-numeric admin ids gave a 500. | 404. (`TestAnAdminURLWithANonNumericIDIsNotFound`) |
| nit | No rate limit on Basic auth failures. | 5 wrong attempts a minute per address, then 429 (`rate.Check`/`rate.Hit`). (`TestWrongAdminCredentialsAreRateLimited`) |
| nit | `site_url` / `image_url` from feeds could be `javascript:` or `data:`. | Only http(s) kept. (`TestFetchFeedKeepsOnlyWebLinksForSiteAndImage`) |
| nit | Tests: sleep-based ordering, raw key from `time.Now()`, the 304 path not exercised. | Explicit wait on the waiter count (and a turn held "by another process"), the key from the item's `fetched_at`, the test site serves an ETag and counts 304s. |

The reviewer's load test had written synthetic pages over `raw/2026/12/10/1.html … 1000.html` in the dev bucket: the dev `raw/` folder was emptied and the dev database reset before the new smoke run.

## Smoke run results

### After the review fixes (10 Dec 2026, 16:45–16:55 UTC)

Dev bucket `raw/` emptied, `make db-reset`, `make seed`, then for 10 minutes: one `fetcher:run`, **two** `queue:work --concurrency=4` processes (so that per-host turns are shared between processes) and `schedule:work` (sweeper every 5 minutes), all through `INGEST_HTTP_PROXY` (the sandbox reaches the internet only through its proxy). 26 feed fetches, none failed (the next round was not due yet: minimum interval 10 min). 1,080 items: 816 ready, 213 failed, 5 duplicates, 46 still pending.

| Source | Origin | Health | Items | Ready | Failed | Duplicates | Pending | Failure causes |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | --- |
| Deutschlandfunk Nachrichten | suggested | ok | 39 | 39 | 0 | 0 | 0 | – |
| FAZ aktuell | suggested | ok | 128 | 128 | 0 | 0 | 0 | – |
| Golem.de | suggested | ok | 38 | 38 | 0 | 0 | 0 | – |
| heise online | suggested | ok | 153 | 153 | 0 | 0 | 0 | – |
| SPIEGEL Schlagzeilen | suggested | ok | 30 | 25 | 0 | 5 | 0 | – |
| Süddeutsche Topthemen | suggested | ok | 15 | 5 | 10 | 0 | 0 | HTTP 403 Forbidden (10) |
| t3n | suggested | ok | 19 | 19 | 0 | 0 | 0 | – |
| tagesschau | suggested | ok | 68 | 53 | 15 | 0 | 0 | no article text (video, live or index page) (15) |
| taz | suggested | ok | 50 | 50 | 0 | 0 | 0 | – |
| Übermedien | suggested | ok | 7 | 7 | 0 | 0 | 0 | – |
| ZDFheute Nachrichten | owner | ok | 134 | 70 | 64 | 0 | 0 | no article text (video, live or index page) (64) |
| Al Jazeera | suggested | ok | 25 | 0 | 25 | 0 | 0 | disallowed by robots.txt (25) |
| Ars Technica | suggested | ok | 20 | 20 | 0 | 0 | 0 | – |
| BBC News | suggested | ok | 31 | 30 | 1 | 0 | 0 | no article text (video, live or index page) (1) |
| Hacker News front page (daily) | owner | ok | 6 | 0 | 6 | 0 | 0 | no article text (video, live or index page) (6) |
| LWN.net headlines | suggested | ok | 15 | 1 | 14 | 0 | 0 | no article text (video, live or index page) (8); HTTP 403 Forbidden (6) |
| Nature | suggested | ok | 75 | 39 | 0 | 0 | 36 | – |
| NPR News | suggested | ok | 10 | 0 | 0 | 0 | 10 | – |
| Product Hunt | suggested | ok | 42 | 0 | 42 | 0 | 0 | HTTP 403 Forbidden (42) |
| Simon Willison's Weblog | suggested | ok | 26 | 9 | 17 | 0 | 0 | no article text (video, live or index page) (17) |
| TechCrunch | suggested | ok | 20 | 20 | 0 | 0 | 0 | – |
| The Guardian World | suggested | ok | 45 | 45 | 0 | 0 | 0 | – |
| The New York Times | owner | ok | 19 | 0 | 19 | 0 | 0 | HTTP 403 Forbidden (19) |
| The Verge | suggested | ok | 10 | 10 | 0 | 0 | 0 | – |
| TLDR Tech | owner | ok | 5 | 5 | 0 | 0 | 0 | – |
| WIRED | suggested | ok | 50 | 50 | 0 | 0 | 0 | – |
| **Total** | | | **1080** | **816** | **213** | **5** | **46** | |

- **Throughput**: 180–220 items a minute (about 3 a second) from 16:46 to 16:50 across both workers, the same as the single worker of the first run: the per-host gap is the limit, and the two processes shared it. 1,644 releases for a busy host, none counted as an error. After 16:51 only Nature (one host, 75 items) and NPR were left: a single host's backlog drains at 7–11 items a minute, because released jobs come back after a random delay of up to a minute (see limitations).
- **Pending**: Nature 36 (still draining, see above); NPR 10 (`www.npr.org` resets HTTP/2 requests for robots.txt, as in the first run; retried with backoff).
- **Failure causes** (213): no article text 111 (ZDF and tagesschau video pages, Simon Willison short posts, LWN subscriber notices, the Hacker News digest page), HTTP 403 77 (Product Hunt, NYT, Süddeutsche, LWN), robots.txt 25 (Al Jazeera). Same picture as the first run.
- **Duplicates** (5): five SPIEGEL interactive/history pages whose extracted text is the same boilerplate (known limitation). All five point at the same original and cluster (`cluster_id` 476): no chains. No unrelated articles were marked duplicate with the final hash.
- **Sweeper**: ran twice, found nothing to re-queue (no job was lost).
- Fixes during this run: two worker processes first spent their slots polling each other's hosts (about 1.7 items/s); jobs now release at once while another process's request to their host is running (commit "don't hold a worker slot …"), then about 3 items/s.

### First draft run (before the review fixes)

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
| Near-duplicate query, 200,000 items, 100,000 in the 7-day window (first draft) | 20 ms (index on `created_at`, then a scan with `bit_count`) |
| Near-duplicate query after the review, 1.5M synthetic items over 295 days (35,569 in the window), separate database, `EXPLAIN ANALYZE`, 3 warm runs | first draft's query (walks `items_pkey`, 1.5M rows filtered): no match 474–515 ms, match 3.4–4.5 ms. Banded query: no match 1.4–1.8 ms, match 1.0–1.3 ms (BitmapOr of the four band indexes, about 15–25 rows each, ANDed with the window). Fallback for a threshold above 3 bits (window scan): 14–18 ms |
| Admin sources index, same 1.5M items | all items: 616–629 ms (sequential scan). Last 7 days: 15–17 ms |
| Band indexes | 23 MB each at 1.5M rows (table with indexes: 1.08 GB) |
| Dedup quality, 867 texts / 375,000 pairs | final hash: 0 unrelated pairs within 5 bits; a copy with a teaser line and 1 edited word stays within 3 bits 68% of the time, within 5 bits 88% |

## Coordinator decisions on the open points

Taken so the build can continue; each can be changed later.

| Point | Decision for now | Where it continues |
| --- | --- | --- |
| robots.txt for feeds | Keep respecting it; ZEIT and netzpolitik.org stay out of the seeds. | Revisit when users add their own feeds (phase 3). |
| Sites that block article fetches (NYT, Product Hunt, Süddeutsche, Al Jazeera) | Keep them; phase 2 falls back to the feed's own text, so they deliver headline + feed summary. No browser disguise. | Phase 2 spec §6 |
| Short posts and non-article pages (`no article text`) | Same feed-content fallback; pages with no text at all keep failing. | Phase 2 spec §6 |
| Daily-digest feeds (Hacker News, TLDR) | Keep the owner's feeds; add hnrss.org's front-page feed as a suggested source next to them, so stories arrive individually. The owner can drop either. | Phase 2 (seed change) |
| Dedup threshold | Keep 3 bits; "same story from another outlet" is handled by embedding clusters in phase 2. | Phase 2 |
| Lexend from Google Fonts | Self-host before launch. | Phase 8 |
| Text-and-data-mining reservations (§44b UrhG) vs. LLM summaries | **Needs a legal look before launch** (see open questions in architecture §12). Building continues. | Phase 8 checklist |

## Review

An independent review found 1 blocker (CI without an S3 disk), 9 should-fixes and several nits; all are fixed with tests (section above). Verified after the fixes by the coordinator: `make lint` and `make test` pass; CI runs on the pull request.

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

- Admin: set `ADMIN_USER` and `ADMIN_PASSWORD` in `.env` (empty in `.env.example`), then http://localhost:8000/admin/sources. Open a source, press Fetch now, watch "Last fetched" change after the fetcher's next round (`make fetcher` running).
- Several processes: run `make fetcher`, two `go run ./cmd/worker` and `make scheduler` side by side; `select * from host_turns` shows the turns per host.
- Component library: `make components`, then http://localhost:8000/dev/components (needs `APP_ENV=local`, the default in `.env.example`).
- Tests: `make test`, `make lint`.
- Data: `make psql`, queries in `docs/how-to/ingest.md`.
- In sandboxes that export `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`, unset them first; where the internet is only reachable through a proxy, set `INGEST_HTTP_PROXY=$HTTPS_PROXY` (troubleshooting).

## Known limitations and follow-ups

- **Lexend is loaded from Google Fonts** by the design system's `bundle.css` (`@import url(https://fonts.googleapis.com/…)`), so every page view sends the visitor's IP to Google. Under GDPR (LG München, 2022) that needs self-hosting before launch: a launch-readiness item. The welcome page also still loads Instrument Sans from fonts.bunny.net.
- A single host's backlog (for example Nature's 75 items after the first fetch) drains at 7–11 items a minute instead of the 20–30 the 2 s gap would allow: busy jobs are released with up to a minute of random delay, which keeps workers free for other hosts. A per-host ready-queue (or a shorter jitter when few hosts are left) would fix it; not needed at today's volume.
- Through `INGEST_HTTP_PROXY`, the target host is resolved by us and again by the proxy; a host whose DNS answer changes in between (DNS rebinding) could still reach a private address. Without a proxy the dial itself is checked.
- Each request now costs one or two small queries on `host_turns` (claim and end of the turn); a waiting worker polls at most once a second.
- The sweeper counts an item as lost after 15 min untouched. A single feed with more than about 450 new items (jobs staggered by 2 s) would have its last items queued twice; the job is idempotent, so they are only processed once more.
- The first fetch of all seeds queues about 1,000 articles; draining takes a while because each host is fetched one page at a time with a 2 s gap.
- Daily-digest feeds (Hacker News front page, TLDR) yield one item per day that links to a digest page, not to stories.
- Sites that block bots (HTTP 403) fail; we don't disguise the user agent.
- Simhash catches copies, not "same story from another outlet"; that needs embeddings (phase 2+).
- Non-article pages fail with `no article text`; they could be skipped quietly instead of counted as failures.
- The framework's pagination views use Tailwind classes; we have no paginated screen yet, so they're unstyled if used.
- Welcome page still uses Tailwind and the Laravel template look; rebuild in phase 3.
- `raw-html.prune` and `items.sweep` need the scheduler (`schedule:run` via cron, or `make scheduler` locally) to run.
