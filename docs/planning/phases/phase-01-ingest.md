# Phase 1 – Ingest (spec)

Goal: articles from a list of RSS/Atom feeds arrive reliably, with extracted main content, deduplicated. Feeds only; page watching comes after launch.

Read first: `AGENTS.md`, `docs/architecture.md` §5 (ingest pipeline), §9 (data model), ADR 0002, ADR 0005. Use the Laravel Go skills in `.agents/skills/` and the installed framework docs; don't guess APIs.

## Scope

1. **Domain (internal/, framework-free)**
   - `internal/domain`: `Source`, `Item`, item states (`discovered → fetched → extracted → ready`, plus `failed`, `duplicate`; `enriched` comes in phase 2, so for now `extracted → ready`), source health (`ok`, `failing`, `paused`; `layout_changed` reserved).
   - `internal/ingest`:
     - feed fetching and parsing with `github.com/mmcdole/gofeed`; conditional GET (ETag / Last-Modified, 304 handling)
     - robots.txt check (use a maintained package, e.g. `github.com/temoto/robotstxt`), cached per host
     - per-domain politeness: at most one request per host at a time and a minimum delay between requests to the same host (configurable, default 2 s)
     - adaptive interval: based on how often a source publishes, bounded 10 min – 6 h; exponential backoff on failures; `health = failing` after N consecutive failures (default 5), back to `ok` on success
     - article fetching and main-content extraction with `github.com/go-shiori/go-readability` (clean text + minimal HTML, extractor version string)
     - URL canonicalisation (strip tracking params like `utm_*`, `fbclid`; use `<link rel=canonical>` when present) to avoid duplicate items
     - simhash (64-bit) over the extracted text; near-duplicate = Hamming distance ≤ 3 against items of the last 7 days → state `duplicate`, pointing to the original (`cluster_id` = original's id for now)
     - estimated reading minutes (words / 220, min 1)
   - Interfaces for storage defined in `internal/` and implemented in `internal/store` (pgx or the framework's DB access through an adapter outside internal/ — whichever keeps internal/ free of Laravel Go; check `scripts/check-internal-imports.sh`).
   - HTTP client: timeouts, max body size (e.g. 5 MB), User-Agent `NewsGeisterBot/0.1 (+https://newsgeister.example/bot)` configurable via env. No personal data in requests.

2. **Fetcher (`cmd/fetcher`, command `fetcher:run`)**
   - loop: claim due sources with `SELECT … FOR UPDATE SKIP LOCKED` on `next_fetch_at`, small batches, configurable concurrency; safe with several fetcher instances
   - new feed entries → `items` rows (`discovered`) → queue a job per item
   - `--once` processes all currently due sources and exits (for tests and manual runs)

3. **Worker jobs** (database queue): idempotent per item id
   - fetch article → store raw HTML in object storage (MinIO locally, key `raw/YYYY/MM/DD/<item_id>.html`) → extract → `item_contents` → dedup → state `ready` (until phase 2 adds enrichment)
   - retry with backoff; after max attempts `failed` with an error message
   - raw HTML retention: scheduled task (framework scheduler) deletes objects older than 30 days (configurable)

4. **Schema changes** (new migrations, forward-only): whatever is missing, e.g. `sources.last_fetched_at`, `sources.consecutive_failures`, `sources.last_error`, `items.error`, `items.duplicate_of`, unique index on `(source_id, canonical_url)`, `items.guid`. Keep architecture §9 in sync (update the doc).

5. **Seed sources**: a seeder reading `database/seeders/data/sources.json` with ~25 feeds, German and English, mixed kinds (news, tech, science, some hype-heavy ones useful for later scoring). Verify each URL is reachable and parses; drop dead ones. Suggested starting list:
   - DE: tagesschau, heise (Atom), netzpolitik.org, golem, t3n, Spiegel Schlagzeilen, Zeit, Deutschlandfunk Nachrichten, taz, FAZ aktuell, Süddeutsche Topthemen, Übermedien
   - EN: Guardian World, BBC News, Ars Technica, The Verge, Hacker News front page (hnrss.org), NPR News, Al Jazeera, TechCrunch, Wired, Nature News, Simon Willison, LWN headlines, Product Hunt

6. **Admin page** (Inertia + React): `/admin/sources` list with title, url, kind, health, last fetched, last error, next fetch, items total / last 24 h / failed / duplicates; `/admin/sources/{id}` with its latest items and their states; a "fetch now" action. Auth doesn't exist yet: protect `/admin` with HTTP Basic auth from env (`ADMIN_USER`, `ADMIN_PASSWORD`), disabled (404) when unset. Phase 3 replaces this with real admin users. Keep the UI plain and tidy (Tailwind), no design work beyond that.

7. **Make targets**: `make fetcher` runs the loop; add `make fetch-once`, `make seed`. Keep `make help` accurate.

8. **Docs**: `docs/how-to/ingest.md` (how sources are fetched, how to add seeds, how to run once, how to read the admin page), extend `docs/troubleshooting.md` with what you hit.

## Tests

- Unit tests in `internal/ingest` with `httptest` servers and fixture feeds/pages (RSS 2.0, Atom, broken feed, 304, robots disallow, redirect, oversized body), canonicalisation, simhash/dedup, interval/backoff.
- Feature tests: fetcher `--once` against an `httptest` feed → items created → jobs processed → contents stored → duplicates detected; admin page requires basic auth.
- No test may hit the real internet. A separate manual smoke run against the real seeds is part of verification.

## Done when

- `make test` and `make lint` pass; CI green.
- Smoke run: seeds loaded, fetcher + worker run for at least 20 minutes against the real feeds; report counts per source (items, ready, failed, duplicates), extraction failures and their causes, and fix systematic issues.
- `docs/` updated.
