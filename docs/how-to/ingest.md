# Ingest: feeds, fetcher and worker

Phase 1 collects articles from RSS and Atom feeds: the fetcher polls feeds and queues one job per new entry, the worker fetches each article, keeps its raw HTML, extracts the text and marks copies as duplicates. Architecture: `docs/architecture.md` §5.

## Run it locally

```shell
make start        # Postgres, MinIO, Mailpit
make migrate
make seed         # the feeds in database/seeders/data/sources.json
make fetch-once   # poll every due feed once, queue new items, exit
make worker       # process the queued items (Ctrl+C to stop)
```

For a continuous run, start `make fetcher` and `make worker` in two terminals. Then open http://localhost:8000/admin/sources (`make web` or `make dev`) signed in as an admin (`docs/how-to/accounts.md`).

The worker takes `queue:work` options, e.g. `go run ./cmd/worker --concurrency=8`.

## What happens to an item

`discovered` (from the feed) → `fetched` (article downloaded, raw HTML stored) → `extracted` (text and minimal HTML in `item_contents`; passed dedup when it has a `cluster_id`) → `enriched` → `ready` (scoring: `docs/how-to/scoring.md`), or `duplicate` (with `duplicate_of`), `skipped` (no article text, see below) or `failed` (with `error`). A newsletter issue that an expander turned into its linked articles is `expanded` (`docs/how-to/expanders.md`).

- Each step can run again: a job that crashed continues from the item's state. When the raw HTML of a `fetched` item is gone, the item is fetched again.
- 4xx answers (except 408, 425, 429), robots.txt refusals, pages over 5 MB, non-HTML pages and private addresses fail an item at once. Network and server errors are retried after 30 s, 2 min and 10 min; after the fourth error the item is `failed`.
- While another request to the same host runs (or the 2 s gap after it), a job waits up to `INGEST_ARTICLE_MAX_WAIT` and then puts itself back on the queue with a random delay of up to a minute; when another job of the same worker is already waiting for that host, or another process (worker or fetcher) is fetching from it, it goes back at once. The turns are shared between processes in the `host_turns` table. These releases don't count as errors. The worker log shows them as `released`.
- A lost job (its push after the database commit failed, or a queue was wiped) leaves an item unfinished. The `items.sweep` job re-queues unfinished items that no job has touched for `ITEM_SWEEP_AFTER` (15 min), every 5 minutes; items waiting for enrichment only after `ITEM_ENRICH_SWEEP_AFTER` (6 h), since they can queue for hours behind Laya. Every attempt of an item's job touches the item, so items that are only waiting for a busy host are left alone.
- Digest issues (`sources.is_digest`) are never shown as one article and never fall back to their feed entry: an expander turns them into the articles they link to, or they fail (`docs/how-to/expanders.md`).
- Feed content fallback: when the article page can't be fetched for good (403, robots.txt, other 4xx) or has no article text (video, live, list pages: readability's "readerable" check fails), the feed entry's own content (`content:encoded`, else the description) stands in if it has at least `INGEST_MIN_FEED_WORDS` (15) words; `items.content_origin` is then `feed` instead of `page`. Often that is only a teaser: the New York Times feed, for example, carries one or two sentences per article. Feeds like hnrss.org's carry only links and points (about 11 words), which don't count.
- Without usable feed content, a page without article text becomes `skipped` (with the reason in `error`); the admin counts it as "No text", not as a failure. A page that couldn't be fetched stays `failed`.
- Duplicates: same canonical URL in the same source, or a simhash at most 3 bits from an item of the last 7 days that passed dedup. Texts under 50 words are never compared.
- Feed entries older than 7 days (`INGEST_MAX_ENTRY_AGE`) are skipped, so a new source doesn't pull its whole archive.
- Text and data mining reservations (TDMRep, ADR 0009). Before an article page is fetched, the origin's `/.well-known/tdmrep.json` is read and cached for a day, with the same user agent, robots.txt and host turns as any request. The page's `tdm-reservation` header and then its `<meta name="tdm-reservation">` supersede the file. A reservation in the file is final: the page isn't fetched. A file that answers with a server error or times out leaves the reservation unknown: the item waits and is retried like a network error, without storing anything or calling a model. A reserved item:
  - keeps its title, its link and its feed entry cut to 200 characters;
  - gets `items.tdm_reserved = true`;
  - has no raw HTML and no `item_contents` row;
  - goes to `ready` without signals, embedding, summary or labels: no model reads it.

  Its source gets `sources.tdm_reserved_at` (and `tdm_policy`), and `/admin/sources` shows the reservation.

Raw HTML lives on the `RAW_HTML_DISK` disk (MinIO locally) under `raw/YYYY/MM/DD/<item_id>.html`. The daily purge (`privacy:prune`, 03:17, `docs/how-to/accounts.md`) deletes day folders older than `RAW_HTML_RETENTION_DAYS`. Both scheduled jobs need the scheduler: `make scheduler` (`go run . schedule:work`).

## Pictures

After an item is extracted, its picture (the feed entry's, else the page's `og:image`) is fetched on the `images` queue (`items.image`, `internal/images`), so tiles can show it from our own host. Legal reasoning: ADR 0009, "Pictures".

- **Fetch**: the article fetcher's client (bot user agent, robots.txt of the picture's host, host turns, no private addresses), at most `IMAGES_MAX_BYTES` (10 MB). Not for items whose source has pictures off (`/admin/sources/{id}`, "Pictures") or whose article reserves TDM. The picture's own reservation counts too: its host's `/.well-known/tdmrep.json` (checked before the request) and the response's `tdm-reservation` header; a reserved picture gets no copy.
- **Check before decoding**: from the headers alone, a picture is refused when it is under 200×100 px, over 16 megapixels, a JPEG with more than 64 scans, a progressive or CMYK JPEG over 10 megapixels, or when its estimated working memory is over 192 MiB. The estimate counts what Go's decoder keeps for the format and mode (progressive coefficients, 16-bit and interlaced PNG, CMYK, lossless WebP) plus the scaling and the file; measured against the peak heap of each kind, it is never below it (`docs/planning/results/followup-images-mosaic-rerun.md`, "Review findings and fixes").
- **Process**: JPEG, PNG, GIF (first frame) and WebP; not AVIF or SVG. One picture is decoded at a time per process (`IMAGES_DECODERS`, 1): a decode keeps its slot until it has really ended, also after its 15 s are up, so a slow picture can't let a second one start beside it. A picture waits up to 10 s for the slot, else its job is released for later. EXIF orientation is applied, shapes wider than 3:1 or taller than 1:2 are cut to the middle, then it is scaled to at most 480 and at most 960 px wide (never up; the 960 copy only for pictures at least 600 px wide) and re-encoded as WebP (quality 75) without metadata. Measured peak heap: about 35 MiB for a 1200 px photo, 74 MiB for a 10 MP camera photo, at most 171 MiB for the largest accepted inputs, in 0.1–0.8 s.
- **Store**: `images/<aa>/<key>-480.webp` and `-960.webp` on `IMAGES_DISK`, named by size slot (the real widths are in `item_images.widths`, for `srcset`). The key is the first 128 bits of the SHA-256 of the largest variant, so items sharing a picture share the files. `item_images` records each item's outcome: `ready`, `failed` or `skipped`, with a `reason`. Reasons: `robots`, `http_<status>`, `size`, `type`, `small`, `pixels`, `scans`, `memory`, `decode`, `timeout`, `busy`, `address`, `url`, `redirects`, `network`, and `off` / `tdm` / `picture_tdm` for skipped.
- **Failures are remembered**: a picture URL that failed for a reason of its own (`type`, `size`, `small`, `pixels`, `scans`, `memory`, `decode`, `timeout`, `picture_tdm`) isn't fetched again for any item for 7 days after it was checked (`item_images.checked_at`); the other items get the same record.
- **Serve**: `GET /img/<key>-480.webp` or `-960.webp` (no session; per address, in the web process's memory: 50 a second, bursts of 500), `Content-Type: image/webp`, cached for a year (`immutable`), `nosniff`, `Cross-Origin-Resource-Policy: same-origin`. Tiles use `srcset` with both sizes and fall back to the generated cover when there is no picture or it doesn't load.
- **Errors**: 4xx, robots.txt, wrong type or size fail at once. Server and network errors are tried again after 2 and 15 min; after the third error the picture is `failed`. Busy decoders and busy hosts release the job without counting. The item itself never fails over its picture.
- **Prune**: `privacy:prune` deletes records older than 30 days (`domain.RetainItemImages`), of items that are gone and of sources with pictures off. A picture's files go first, under its lock (an advisory lock on the key, which a fetch storing the same picture also takes), when no other record names them; then the record. Then it sweeps `images/` for files no record names, older than an hour.
- **Backfill**: `make images-backfill` (`SINCE=30d`, `FAILED=1` to try failed and skipped ones again) queues items without a picture record; then run `make worker`. Preview items ("Add a source") get no picture.

```sql
-- make psql
select status, reason, count(*) from item_images group by 1, 2 order by 3 desc;
```

## Sources

- **Health**: `ok`; `failing` after 5 failed fetches in a row (`INGEST_FAILURES_UNTIL_FAILING`), back to `ok` after a successful one; `paused` sources are skipped. The admin page shows the last error.
- **Interval**: half the mean gap between the latest ten entries, between 10 min and 6 h. After a failure the next try waits 10 min, then 20, 40 … up to 6 h.
- **Fetch now** on `/admin/sources/{id}` sets the source due; the running fetcher picks it up in its next round (within `FETCHER_IDLE`, 15 s).
- Several fetchers may run at once: each claims a batch of due sources with a lease (`FETCHER_LEASE`) using `FOR UPDATE SKIP LOCKED`.

### Add or remove a seed feed

Edit `database/seeders/data/sources.json` (`origin`: `owner` for the product owner's feeds, `suggested` for ours), check the feed loads and that robots.txt allows it, then `make seed`. Seeding updates title, kind and language of known URLs and never deletes sources; remove one with `make psql` (`delete from sources where url = '…'`; its items go with it).

## Settings

All in `.env` (see `.env.example`):

| Setting | Default | Meaning |
| --- | --- | --- |
| `INGEST_USER_AGENT` | `NewsGeisterBot/0.1 (+https://newsgeister.example/bot)` | Sent with every request; robots.txt rules are matched against `NewsGeisterBot` |
| `INGEST_HOST_DELAY` | `2s` | Minimum gap between two requests to one host, across all processes |
| `INGEST_TIMEOUT` | `20s` | Per request |
| `INGEST_MAX_BODY_BYTES` | `5242880` | Larger answers are refused |
| `INGEST_MIN_INTERVAL` / `INGEST_MAX_INTERVAL` | `10m` / `6h` | Bounds of the polling interval and the backoff |
| `INGEST_FAILURES_UNTIL_FAILING` | `5` | Failed fetches in a row before a source is `failing` |
| `INGEST_MAX_ENTRY_AGE` | `168h` | Older feed entries are skipped |
| `INGEST_ARTICLE_MAX_WAIT` | `5s` | How long a job waits for a busy host before it is released |
| `INGEST_ALLOW_PRIVATE_NETWORKS` | `false` | Allow private and loopback addresses (tests only) |
| `INGEST_HTTP_PROXY` | unset | Send feed and article requests through this proxy. `HTTPS_PROXY` / `HTTP_PROXY` are ignored on purpose (see troubleshooting) |
| `FETCHER_CONCURRENCY` / `FETCHER_BATCH_SIZE` | `4` / `10` | Feeds fetched at once / claimed per batch |
| `FETCHER_LEASE` / `FETCHER_IDLE` | `10m` / `15s` | Claim lease / pause when nothing is due |
| `RAW_HTML_DISK` / `RAW_HTML_RETENTION_DAYS` | `s3` / `30` | Where raw HTML goes and for how long. The app doesn't start when the disk doesn't exist (`s3` needs `AWS_BUCKET`) |
| `IMAGES_DISK` / `IMAGES_MAX_BYTES` | `RAW_HTML_DISK` / `10485760` | Where our copies of pictures go / larger pictures are refused |
| `IMAGES_DECODERS` | `1` | Pictures decoded at once per process; each takes up to 192 MiB |
| `ITEM_SWEEP_AFTER` | `15m` | Unfinished items untouched this long are re-queued |
| `ITEM_ENRICH_SWEEP_AFTER` | `6h` | The same for items waiting for enrichment |
| `EXPANDER_MAX_STEPS` / `EXPANDER_TIMEOUT` | `10000000` / `2s` | Limits of one expander run (`docs/how-to/expanders.md`) |

## Look at the data

```sql
-- make psql
select state, count(*) from items group by 1;
select s.title, i.state, count(*) from items i join sources s on s.id = i.source_id group by 1, 2 order by 1;
select error, count(*) from items where state = 'failed' group by 1 order by 2 desc;
select title, health, consecutive_failures, last_error, next_fetch_at from sources order by title;
```

The fetcher logs one line per feed (`Feed fetched.` / `Feed fetch failed.`); the worker logs one line per job. See `docs/troubleshooting.md` for common failures.
