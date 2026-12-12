# Follow-up – Run a failed item again, article pictures from our host, a Mosaic without holes: result

Branch `claude/dazzling-dijkstra-j0pfjs`. How-tos updated: `scoring.md`, `admin.md`, `ingest.md` (new section "Pictures"), `stream.md`, `security.md`, `limits.md`, `legal.md`, `deploy.md`, `monitoring.md`, `local-setup.md`. ADR 0009 has a new section "Pictures" and open question 8. `docs/planning/design-changes.md` records the Mosaic change. Screenshots are in `docs/planning/results/followup-images-mosaic-rerun/`.

**No email was sent, no model was called, Mollie was not called.** Tests don't reach the internet: picture fetching is tested against `httptest` servers. The dev backfill against publishers could not run in this sandbox (see "Smoke run").

## What was built

### §1 Run one failed item again (`d3ddcde`)

- **`scoring:backfill --item=<id>`** (repeatable, or comma-separated) runs named failed items again, one line per item:
  - "queued for enrichment again (enrich queue)";
  - "queued to be fetched and extracted again (default queue). It had failed with: …";
  - "not found";
  - "not failed (it is ready); nothing to run again";
  - "failed at "x", which can't be run again here".

  It exits non-zero when any item wasn't queued. `--item` can't be combined with `--failed` or `--scorer`.
- **`make score-backfill`** takes `FAILED=1` and `ITEM=<id>[,<id>]`.
- **Admin "Run again"** (`POST /admin/items/{item}/runs`):
  - on every failed row of the source page;
  - in a new paginated **"Failed items"** card on `/admin/sources/{id}` (20 a page, `?failed=2`, newest failure first, with where it failed and the error).

  It sends the CSRF token, is limited to 30 a minute per admin (its own bucket), and is logged with the admin's handle, the item, the step and the old error. The button and the command use the same store function (`store.RunFailedItemAgain` through `jobs.RunFailedItemAgain`): it locks the row, resets the state and queues the job in one transaction.
- **Earlier steps can run again.** A failed enrichment goes back to `extracted`. A failure before it (`failed_step` empty: fetch, extract, dedup) goes back to `extracted` if its text is stored, else to `fetched` if its page is, else to `discovered`, on the `default` queue. Any other `failed_step` is refused with a message.
- **Found and fixed on the way: Retry did nothing.** **Retry** on a failed `items.enrich` / `items.process` job in `/admin/jobs` re-queued the job, but the job ignores items in state `failed`, so nothing happened. `RetryFailedJob` now revives the item in the same statement (`admin.md`).
- Tests in `tests/feature/rerun_test.go` (9) cover:
  - each command path;
  - a failed fetch (403, then 200);
  - running from stored text;
  - the admin button with its log line;
  - guests, readers and cross-site posts (login, 404 and 419);
  - the throttle (31st request: 429);
  - the paginated list;
  - Retry reviving its item.

### §2 Article pictures from our own host (`41165d4`)

- **Pipeline** (`internal/images`, `jobs.FetchItemImage`, queue `images`):
  - After extraction, the item's preview picture (feed enclosure or `og:image`) is fetched with the article fetcher's client: `NewsGeisterBot` user agent, robots.txt of the picture's host, host turns, private-address guard, at most 10 MB (`IMAGES_MAX_BYTES`), `Accept` without AVIF.
  - The type comes from the bytes, not the header: JPEG, PNG, GIF (first frame), WebP. Refused: under 200×100 px; over 32 megapixels or 32,768 px a side, checked from the header before decoding; decoding over 15 s. One decode at a time per process.
  - EXIF orientation is applied. Shapes wider than 3:1 or taller than 1:2 are cut to the middle. The picture is then scaled to 480 and 960 px (never up; a picture between them also keeps its own width, e.g. 480 + 900) and re-encoded as WebP at quality 75 with no metadata.
  - Files go to `images/<aa>/<key>-<w>.webp` on `IMAGES_DISK` (default: the raw-HTML disk). The key is 128 bits of SHA-256 of the largest variant, so items sharing a picture share files.
  - `item_images` records `ready` / `failed` / `skipped` with a reason, the size and the processing time (new migration `2026_12_30_000000_add_item_images`).
- **Errors are silent for readers.** 4xx, robots.txt, type and size fail at once. Server and network errors are tried again after 2 and 15 minutes, 3 tries in all. A busy host releases the job like article jobs do. The item never fails over its picture; its tile shows the generated cover.
- **Serving.** `GET /img/<key>-<width>.webp` is a bare route (no session, no cookie), limited to 1,200 a minute per address. Only names of that exact shape are served, always as `image/webp`, with `Cache-Control: public, max-age=31536000, immutable`, `nosniff`, the sandboxed CSP of stored files and `Cross-Origin-Resource-Policy: same-origin`. The CSP stays `img-src 'self' data: blob:`.
- **Frontend.** New component `StoryCover` (`resources/js/components/StoryCover.tsx`): the design system's cover markup with `srcset` / `sizes` per tile size, `loading="lazy"`, `decoding="async"`, an empty `alt` and `aria-hidden`, since the picture is decoration and the title names the story. It falls back to the generated sky, sun and hills when there is no picture or it fails to load. Used by the Mosaic, Grid and List tiles, and shown on `/dev/components` (our copy, generated cover, a failing picture).
- **Admin switch.** `/admin/sources/{id}` has a "Pictures" card showing ready and failed counts, with "Turn pictures off / on" (PATCH, CSRF, 30 a minute, logged with the handle). Off hides the source's pictures at once (stream query), stops new fetches (`skipped`, reason `off`) and lets the next prune delete the copies.
- **TDM.** An article that reserves text and data mining gets no picture (`skipped`, `tdm`), and its picture is never requested.
- **Retention.** `domain.RetainItemImages` = 30 days, a new row in the retention table (`legal.md`, `legal_test`). `privacy:prune` has a new step "pictures": it deletes records past retention, of items that are gone and of sources with pictures off, then the files no record names anymore. The privacy policy drafts (en, de) say the picture is a small copy we serve ourselves.
- **Backfill.** `images:backfill --since=7d [--failed] [--limit]` and `make images-backfill` (`SINCE`, `FAILED`).
- **Deploy.**
  - A new worker group `worker-images` (`--queue=images`, concurrency 2, `GOMEMLIMIT` 384 MiB), so a backfill never delays article fetches.
  - Added in `deploy.md`, the monitoring scrape list and the queue order in `local-setup.md`.
  - `IMAGES_DISK` / `IMAGES_MAX_BYTES` added to `.env.example` and the production example.
  - `/admin/jobs` and the queue-wait warnings know the queue (wait limit: 1 hour).
- **Legal.** ADR 0009 "Pictures":
  - BGH *Vorschaubilder I* (I ZR 69/08), *II* (I ZR 140/10) and *III* (I ZR 11/16);
  - `og:image` and feed pictures as the publisher's own choice of preview;
  - what we keep and for how long, and the TDM decision;
  - **open question 8 for the lawyer**.
- **Dependencies:**
  - `github.com/gen2brain/webp` v0.6.4: MIT; libwebp is BSD-3. libwebp is compiled to WebAssembly and transpiled to pure Go, so it needs no cgo and runs under `CGO_ENABLED=0`; with a dynamic binary it would use a system libwebp through purego. v0.6.4 was released 2026-07-01. It is a one-maintainer project (the same author publishes `gen2brain/avif`); if it stalls, the encoder sits behind one call in `internal/images/process.go`.
  - `golang.org/x/image` v0.49.0 (2026-12-09): BSD-3, maintained by the Go team. It provides the WebP decoder and the CatmullRom and bilinear scalers.
  - Together they add **4.1 MB** to the stripped binary (195.4 → 199.5 MB).
  - Not added: `gen2brain/avif`, +6.8 MB for AVIF input that publishers rarely send to bots.
- **Tests:**
  - `internal/images/process_test.go`:
    - every format to WebP, at the right widths;
    - no upscaling, own width between sizes;
    - one key for the same picture;
    - refused inputs: HTML, SVG, AVIF, icon, banner, a 100,000² PNG header bomb, broken JPEG;
    - decode timeout, cutting extreme shapes;
    - EXIF orientation 6, no Exif/GPS/XMP left;
    - `orient` corners, paths and names.
  - `tests/feature/images_test.go` (7):
    - a story's picture end to end: fetched with the bot UA, both files on the disk, `/img` headers, no cookie, the stream's `image` and `imageSrcset`;
    - six failure reasons, the item unharmed: `http_403`, `type`, `size`, `robots` (not requested), `small`, `http_404`;
    - a 503 tried again, then `failed`, then `images:backfill --failed` fixing it;
    - TDM-reserved: skipped, never requested;
    - the admin switch: stream, new items, prune, reader 404, unknown 404;
    - prune: retention, shared key, gone item;
    - `/img` serves only our names, always as `image/webp`.

### §3 A Mosaic without holes (`f9e42a4`)

- **Cause.** The design system's three layouts place exactly seven tiles on fixed grid slots. A block with fewer (the stream's last page, Saved, a page whose item went away) left those slots empty. The product owner's screenshot is layout 1 with 4 stories: the row beside the feature is empty, and so is the bottom left.
- **Fix.** `mosaicSlots(n, layout)` in `StreamTile.tsx` keeps the design system's layouts for 7 and uses its own arrangements for 1–6 stories (table below). They fill whole rows of the 6-column grid with the same tile sizes, best story first and in the biggest tile. Layouts are numbered 1–3 as on the stream's Shuffle button: layout 2 mirrors the arrangements, as its block of seven mirrors layout 1, and layout 3 keeps its half-width feature for 3 and 6. DOM order is rank order, so the one-column phone layout and screen readers read best first.

  | Stories | Rows |
  | --- | --- |
  | 1 | feature, full width |
  | 2 | feature (4) + tall (2) |
  | 3 | feature over two rows + tall and small stacked |
  | 4 | feature + tall; side (4) + text (2) |
  | 5 | feature + tall; text, small, text |
  | 6 | feature over two rows + tall and small; text, small, text |

- **Check.** `/dev/mosaic` (local only) renders all 21 blocks (sizes 1–7 × 3 layouts) in the stream's own shell with a realistic mix:
  - long and short titles, English and German;
  - with and without pictures, with and without summary;
  - excerpts, labels, unscored stories, long "Why?" lines.

  `make mosaic-check` (`tests/browser/mosaic-gaps.cjs`) loads it at 390, 768, 1280, 1440 and 1920 px. It rasterises each block every 2 px, ignoring the column and row gaps, and fails on any empty area over 24 × 24 px. It also fails if the tiles' DOM order isn't the rank order, or if, in the grid, the first story's tile isn't the biggest.
- **Docs.** `stream.md` ("Tiles"), `/dev/components` (two short blocks), `local-setup.md`. The design system's README stays unchanged (AGENTS.md). The proposed README text is in `design-changes.md` for the design system's owner.

### Commits

- `d3ddcde` feat(admin): run one failed item again
- `41165d4` feat(stream): show article pictures from our own host
- `f9e42a4` fix(stream): fill every row of a Mosaic block with fewer than seven stories
- this result file

## Decisions taken without the product owner

1. **Fetch and extract failures can be run again**, not only enrichment. It is one more polite request to the publisher; a page that still refuses fails again with the same reason. Other `failed_step` values are refused.
2. **TDM-reserved articles get no picture.** A preview copy isn't TDM, so this goes further than the law asks. A publisher that opts out of machine use probably doesn't want our copy either, and the generated cover costs nothing. Open question 8 asks the lawyer.
3. **Pictures are kept 30 days**, the same as raw HTML. Saved stories older than that show the generated cover.
4. **Our own copy, not a hotlink.** It keeps 8a's privacy promise: readers' browsers never contact a publisher. It also makes the picture work for t3n and the others (below).
5. **WebP only, 480 and 960 px, quality 75.** 960 covers the widest tile (the feature tile, about 660 CSS px at 1440) at 1.5× density. On 2× screens the feature tile is slightly soft; a 1440 px variant would add about 40 % storage.
6. **No AVIF input.** We don't ask for it (`Accept`) and the decoder would cost 6.8 MB. zdfheute, the one dev source that serves AVIF to browsers, sends JPEG when not asked for AVIF.
7. **A separate worker group** for pictures (memory and backlog isolation), rather than adding the queue to `worker-ingest`.
8. **No foreign key from `item_images` to `items`**, on purpose: when an item goes, prune still finds its record and can delete the files.
9. **The design system's Mosaic README is not edited.** The proposal is in `design-changes.md`.

## Smoke run

### Why the t3n pictures didn't show after phase 7

The question can't be settled after the fact. Checked on 2026-12-12:

- `cdn.t3n.de` answers 200 `image/jpeg` with and without a `Referer`, to a browser user agent and to ours. It sends no `Cross-Origin-Resource-Policy`, has no robots.txt (404) and sends `Vary: Accept, Origin` (Fastly image optimisation).
- Chromium loaded **21 of 21** dev t3n picture URLs from a localhost page with `loading="lazy" referrerpolicy="no-referrer"`, as phase 7's CoverArt did.

So hotlink protection, CORP and the referrer policy are ruled out today. The likeliest explanations are transient:

- the CDN's image optimiser answering a browser's `Accept: image/avif,…` differently at the time;
- ORB in the browser: Chromium blocked **tldr.tech**'s picture in the same test (`ERR_BLOCKED_BY_ORB`), so other sources were affected by that.

Phase 8a then removed hotlinking (`st.Image = ""`). With our own copies all of these stop mattering: our client asks once, sends no browser `Accept`, and the browser loads a same-origin WebP.

### The dev backfill could not run here

`images:backfill --since=60d` queued **933** items (items with a picture URL in states extracted, enriched or ready). The worker ran through the proxy (`INGEST_HTTP_PROXY`). Every request failed before leaving the machine:

- this sandbox's DNS now answers **192.31.196.254** for every outside name (e.g. `static01.nyt.com`, `platform.theverge.com`);
- the SSRF guard correctly refuses that address (`address`: "prohibited IP address … denied by 192.31.196.0/24").

20 items were recorded as `address` before I stopped it. In phase 1 the same setup reached publishers, so the sandbox has changed since.

The only way round it is `INGEST_ALLOW_PRIVATE_NETWORKS=true`, which switches the address guard off. The session's permission check refused that, and I didn't work around it. The queued jobs and the 20 records were deleted. **So there are no real counts by reason (robots, 403, type, size, timeout) and no measured t3n result through our pipeline yet.** To get them on a machine with normal DNS:

```shell
make migrate && make images-backfill SINCE=30d
go run ./cmd/worker --queue=images --concurrency=4 --stop-when-empty
make psql   # select status, reason, count(*) from item_images group by 1, 2 order by 3 desc;
```

### What I could check

- **Through the real pipeline and the web server.** Six real photos were processed with `images.Process`, stored on dev MinIO and recorded with `SaveImage`. They were attached to 695 of the smoke reader's 930 stories that have a picture URL; a quarter was left without, to see the mix.
  - `/stream`, signed in, at 1440 and on a phone (deviceScaleFactor 2): pictures load from `/img`, the browser picks the 960 variant (or the 900 / 600 own width) for 2× screens, and stories without a picture show the generated cover. Alt is empty and the cover is `aria-hidden`. Screenshots: `pictures-stream-1440.png`, `pictures-stream-phone.png`.
  - `curl -I /img/…` shows the headers listed in §2.
  - `make browser-check` (guest and signed-in pages): "No request to another host and no CSP violation."
  - Afterwards the 695 records and their MinIO files were deleted, and **the `smoke_reader` password, set for this run, was reset to a random one.**
- **Mosaic before and after**, at 1440 and on a phone, deviceScaleFactor 2: `before-*.png` and `after-*.png`. Cases: layout 1 with 4 stories (the reported one), layout 2 with 5, layout 3 with 2, and phone layout 1 with 4.

## Benchmarks

### Processing time and storage per picture

`images.Process` with the default limits, this sandbox (4 vCPUs), median and maximum of 5 runs. Inputs:

- real photos from Hugo's and `x/image`'s test data;
- the same photos re-encoded as JPEG (quality 85) at a typical `og:image` width (1200), a large one (2400) and a camera size (4000).

| Input | Size | Pixels | Median | Max | Stored (variants) |
| --- | --- | --- | --- | --- | --- |
| sunset.jpg | 88 KB | 900×562 | 78 ms | 93 ms | 24 KB (480: 5, 900: 18) |
| as JPEG 1200 px | 60 KB | 1200×749 | 120 ms | 122 ms | 24 KB (480: 5, 960: 19) |
| as JPEG 2400 px | 172 KB | 2400×1498 | 242 ms | 251 ms | 23 KB |
| as JPEG 4000 px | 371 KB | 4000×2497 | 324 ms | 335 ms | 24 KB |
| iss8079.jpg (detailed, square) | 114 KB | 1080×1080 | 208 ms | 212 ms | 124 KB (480: 30, 960: 93) |
| as JPEG 4000 px | 1031 KB | 4000×4000 | 537 ms | 540 ms | 119 KB |
| sunrise.webp | 93 KB | 1024×640 | 108 ms | 109 ms | 24 KB (480: 5, 960: 18) |
| yellow_rose.png | 122 KB | 400×301 | 27 ms | 47 ms | 15 KB (400 only) |
| as JPEG 1200 px | 72 KB | 1200×903 | 154 ms | 159 ms | 34 KB |
| blue-purple-pink-large.png | 249 KB | 600×400 | 57 ms | 66 ms | 43 KB (480: 17, 600: 26) |
| as JPEG 1200 px | 92 KB | 1200×800 | 144 ms | 145 ms | 57 KB (480: 16, 960: 40) |
| as JPEG 4000 px | 541 KB | 4000×2666 | 373 ms | 380 ms | 57 KB |

- **Time.** A typical 1200 px `og:image` takes **120–155 ms**; a 4000 px original up to 540 ms. The 960 px WebP encode is most of it. Halving before the good scaler keeps large inputs below linear growth.
- **Storage.** About **25–60 KB per item** for ordinary photos, up to about 125 KB for very detailed ones. At dev's rate (about 1,200 pictured items in the dev data), 30 days' retention is roughly 30–70 MB.
- **Memory.** The largest allowed picture (32 MP) decodes to about 48 MB (YCbCr), plus up to 32 MB for the first halving. With one decode per process, `worker-images` stays well under its 384 MiB limit.

## Checks

- `make lint` passes: gofmt, go vet, the `internal/` import rule, frontend lint and format.
- `make test` passes: 23 Go packages (`tests/feature` 40.1 s) and `tsc --noEmit`.
- `go test -race -count=1` passes on `tests/feature` (72.1 s), `internal/images`, `internal/ingest`, `internal/store` and `internal/domain`. The other touched packages (`jobs`, `commands`, `handlers/…`, `services`, `privacy`) have no tests of their own; `tests/feature` covers them.
- `npm run types:check`, `npm run check` and `npm run build` pass.
- `make browser-check` (guest and signed-in) passes.
- `make mosaic-check`:
  - **before:** 15 of 21 blocks with holes at 768, 1280, 1440 and 1920 px; the largest was 672 × 576 px;
  - **after:** 0 at all five widths, every block in rank order.
- `go mod tidy` marks the two new modules direct and upgrades `x/sys` and `x/text` (required by `x/image`).
- **CI replayed from a clean copy** (`git archive HEAD` under `env -i` with only the workflow's environment, a fresh `pgvector/pgvector:pg17` on 5432):
  - **go job:** gofmt, vet, the import rule, the four binaries, "Binaries start" (49 migrations), the Mollie, SMTP, operator-data and stub refusals, the unfilled example failing `app:doctor`, the filled example passing it ("The configuration is ready for production."), and `go test -count=1 ./...` (23 packages, `tests/feature` 44.3 s);
  - **frontend job:** `npm ci`, the type check, lint and format, and the build;
  - **image job:** the image builds with the new dependencies; `web migrate` ran 49 migrations on a fresh database; web started read-only and `/ready` answered "Ready."; `pg_dump` is 17.12.
- Cleanup:
  - the CI database, web container, volume and image are removed;
  - the dev web server and workers I started are stopped;
  - the dev database has no jobs and no picture records left from the smoke run;
  - `go clean -cache` ran;
  - `git status` is clean and everything is pushed.

## What the product owner should look at

1. **ADR 0009, "Pictures", and open question 8.** Showing a 480/960 px copy of the publisher's preview picture rests on the BGH's *Vorschaubilder* case law, which concerned search engines. **This needs the lawyer before launch.** Until then, a source's pictures can be turned off per source, or for all of them with `update sources set show_images = false`.
2. **The TDM decision** (decision 2) and the **30-day retention** (decision 3).
3. **Real counts by reason** from the backfill on a normal machine (commands under "Smoke run"). I could not run it here.
4. **The admin page's "Pictures" card** on `/admin/sources/{id}`, and "Failed items" with "Run again".
5. **The Mosaic** screenshots (`before-*` and `after-*`) and `/dev/mosaic`. Are the arrangements for short blocks acceptable, especially 1 story (a full-width feature) and 5 (feature and tall over three small tiles)?
6. **2× sharpness** of the feature tile (decision 5).

## How to test it

1. `make start`, `make migrate` (one new migration), `npm run build`, `make web`, `make worker`.
2. **Run again:** fail an item (e.g. `update items set state='failed', failed_step='enrichment' where id=…`), then:
   - `make score-backfill ITEM=<id>`;
   - or press "Run again" in "Failed items" on its source's admin page.
3. **Pictures:** `make fetch-once`, then `make worker`. New items get pictures on the `images` queue; `make images-backfill SINCE=30d` does older ones. `select status, reason, count(*) from item_images group by 1, 2;` shows the outcome. Open `/stream`; the tiles' pictures come from `/img/…`.
4. **The switch:** "Turn pictures off" on a source's admin page. Its tiles show the generated cover; `go run . privacy:prune` deletes its copies.
5. **Mosaic:** `/dev/mosaic` with `APP_ENV=local`, then `make mosaic-check`.
6. **Tests:** `go test ./tests/feature -run 'Picture|Pictures|Reserved|ServerError|Purge|RunsAgain|RunAgain|Throttled|FailedItem|Retrying|ComponentLibrary'` and `go test ./internal/images`.

## Known limitations and follow-ups

- **No measured backfill counts or t3n result through the pipeline**, because of this sandbox's DNS (above).
- **DNS rebinding through a proxy.** With `INGEST_HTTP_PROXY`, the host is resolved by us and again by the proxy, as for articles (phase 1).
- **Saved stories older than 30 days** lose their picture and show the generated cover.
- **Pictures are fetched for every item**, also for stories nobody scrolls to: one request per item to the publisher's CDN, within the host turns. Fetching only for stories that reach someone's first page would save requests but would make tiles change after first view.
- **The digest, emails and public pages** show no pictures, as before.
- **The Mosaic check runs on a fixture**, not on a person's stream. The fixture covers every block size and layout with long and short content. Real titles longer than the fixture's could make a tile taller, but tiles stretch to their row, so that can't open a hole.
- **AVIF and animated pictures:** AVIF isn't decoded; an animated GIF keeps its first frame; animated WebP isn't supported by the `x/image` decoder, so such a picture fails and the tile keeps the generated cover.

## Review findings and fixes
