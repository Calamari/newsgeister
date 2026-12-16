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
  - The type comes from the bytes, not the header: JPEG, PNG, GIF (first frame), WebP. Refused: under 200×100 px; over 32 megapixels or 32,768 px a side, checked from the header before decoding; decoding over 15 s. One decode at a time per process. (Tightened after the review: 16 MP, scans, mode and memory checks; see "Review findings and fixes".)
  - EXIF orientation is applied. Shapes wider than 3:1 or taller than 1:2 are cut to the middle. The picture is then scaled to 480 and 960 px (never up; a picture between them also keeps its own width, e.g. 480 + 900) and re-encoded as WebP at quality 75 with no metadata.
  - Files go to `images/<aa>/<key>-<w>.webp` on `IMAGES_DISK` (default: the raw-HTML disk). The key is 128 bits of SHA-256 of the largest variant, so items sharing a picture share files.
  - `item_images` records `ready` / `failed` / `skipped` with a reason, the size and the processing time (new migration `2026_12_30_000000_add_item_images`).
- **Errors are silent for readers.** 4xx, robots.txt, type and size fail at once. Server and network errors are tried again after 2 and 15 minutes, 3 tries in all. A busy host releases the job like article jobs do. The item never fails over its picture; its tile shows the generated cover.
- **Serving.** `GET /img/<key>-<width>.webp` is a bare route (no session, no cookie), limited to 1,200 a minute per address (after the review: named by slot, 480 or 960, and limited in memory, 50 a second with bursts of 500). Only names of that exact shape are served, always as `image/webp`, with `Cache-Control: public, max-age=31536000, immutable`, `nosniff`, the sandboxed CSP of stored files and `Cross-Origin-Resource-Policy: same-origin`. The CSP stays `img-src 'self' data: blob:`.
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
    - *Update 2026-12-16:* gen2brain/webp was archived on 2026-11-26. Replaced by the author's successor `github.com/gen2brain/vpx` v0.4.1 (BSD-3, a native Go port of libwebp, no dependencies, SIMD on amd64/arm64), with the same quality and method. On two test pictures its files were 5–8% smaller at the same PSNR and encoding about 3× faster; it never loads a system libwebp.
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
- **Fix.** `mosaicSlots(n, layout)` in `StreamTile.tsx` keeps the design system's layouts for 7 and uses its own arrangements for 1–6 stories (table below). They fill whole rows of the 6-column grid with the same tile sizes, best story first and in the biggest tile. Layouts are numbered 1–3 as on the stream's Shuffle button: layout 2 mirrors the arrangements, as its block of seven mirrors layout 1, and layout 3 keeps its half-width feature for 3 and 6. DOM order is rank order, so the one-column phone layout and screen readers read best first. (The arrangements and the mirroring changed after the review: see m1 and m2 below.)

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
- **Memory.** Corrected after the review, which measured far more (up to 879 MiB for a 32 MP progressive CMYK JPEG): the figures here were a calculation for baseline JPEGs only. Measured now, with the 16 MP, scan, mode and 192 MiB memory checks: 35 MiB of peak heap for a typical 1200 px picture, 74 MiB for a 10 MP camera photo, and at most 171 MiB for the largest picture of any kind that is still accepted (table in "Review findings and fixes", B1 and M1). With one decode per process, `worker-images` stays under its 384 MiB limit.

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
6. **Tests:** `go test ./tests/feature -run 'Picture|Pictures|Reserved|ServerError|Purge|RunsAgain|RunAgain|Throttled|FailedItem|Retrying|ComponentLibrary|Preview|Patch'` and `go test ./internal/images ./handlers/images`.

## Known limitations and follow-ups

- **No measured backfill counts or t3n result through the pipeline**, because of this sandbox's DNS (above).
- **DNS rebinding through a proxy.** With `INGEST_HTTP_PROXY`, the host is resolved by us and again by the proxy, as for articles (phase 1).
- **Saved stories older than 30 days** lose their picture and show the generated cover.
- **Pictures are fetched for every item**, also for stories nobody scrolls to: one request per item to the publisher's CDN, within the host turns. Fetching only for stories that reach someone's first page would save requests but would make tiles change after first view.
- **The digest, emails and public pages** show no pictures, as before.
- **The Mosaic check runs on a fixture**, not on a person's stream. The fixture covers every block size and layout with long and short content. Real titles longer than the fixture's could make a tile taller, but tiles stretch to their row, so that can't open a hole.
- **AVIF and animated pictures:** AVIF isn't decoded; an animated GIF keeps its first frame; animated WebP isn't supported by the `x/image` decoder, so such a picture fails and the tile keeps the generated cover.

## Review findings and fixes

The independent review found one Blocker, one Major, six Minors and five nits. Each is fixed with a regression test. The reviewer's materials (hostile inputs, bench, load tool, Mosaic scripts) were used to prove the fixes. They are not in the repository; the tests are our own.

### B1 (Blocker): a hostile JPEG kept decoding after the 15 s timeout

- **Cause.** `Process` ran the decode in a goroutine and returned at the timeout, but nothing stopped the decode. Its slot was given back at once, so a second decode could start beside it. Progressive JPEGs can repeat scans without limit (one pass over every coefficient each).
- **Fix** (`internal/images/inspect.go`, `process.go`):
  - **Headers first.** Before anything is decoded, the JPEG's markers are walked (entropy-coded data skipped, not decoded). Refused:
    - more than **64 scans** (`scans`); real progressive JPEGs have about 10;
    - **progressive or 4-component (CMYK/YCCK) JPEGs over 10 MP** (`pixels`). Why 10 MP: Go's progressive decoder keeps 64 `int32` coefficients per block, 4 bytes a sample (12 a pixel at 4:4:4), beside the planes, and a 4-component JPEG is converted into a CMYK image of 4 bytes a pixel besides. At 10 MP a progressive 4:2:0 JPEG peaks at 100 MiB, near a baseline one at 16 MP (105 MiB). News pictures (`og:image`, feed enclosures) are 1–6 MP, so 10 MP still lets camera originals through.
  - **A memory estimate per format and mode**, refused over **192 MiB** (`memory`). It counts what the decoder keeps (progressive coefficients, 16-bit PNG at 8 bytes a pixel, interlaced PNG twice, CMYK, lossless WebP at about 6 bytes a pixel), ×1.5 for its garbage, plus 3 bytes a pixel for scaling, the file and 32 MiB. It is fitted to the peak heap of every kind of input at and over the limits and is above each (table below). 192 MiB is one decoder's share of `worker-images` (M1).
  - **The slot belongs to the decode.** `Processor` (one per process, `IMAGES_DECODERS`, default 1) gives the slot back inside the decode goroutine, when the work has really ended. A timed-out decode keeps it, so decodes in flight never outnumber the slots. A picture waits up to 10 s for a slot, then its job is released (`ErrBusy`, not counted as an error). The decoder reads through a reader that fails once the time is up, so it stops at its next read; the work between steps checks too.
  - **Failures are remembered by URL for 7 days** (`type`, `size`, `small`, `pixels`, `scans`, `memory`, `decode`, `timeout`, `picture_tdm`). Another item with the same picture URL takes the record over without a fetch, keeping the first `checked_at` (new column; migration `2026_12_30_000001_add_item_images_review_fixes`, with a hash index on `source_url`). Network and server errors aren't remembered.
- **Tests** (`internal/images/hostile_test.go`, `tests/feature/images_review_test.go`):
  - `TestHostilePicturesAreRefusedBeforeTheyAreDecoded`: each class, built from headers alone, is refused with no decoder call (counted), and its ordinary kin is let through:
    - over 16 MP;
    - 65 scans;
    - progressive and CMYK over 10 MP;
    - progressive 4:4:4, progressive CMYK, 16-bit PNG, interlaced PNG, lossless WebP over the memory budget;
    - a GIF over the limit.
  - `TestTheEstimateGrowsWithWhatTheDecoderKeeps`.
  - `TestATimedOutDecodeHoldsItsSlotUntilItEnds`: two decodes that can't be cut short time out and keep both slots. A third picture gets `busy` without starting a decode. Once they end, the slots and goroutines are back to where they were.
  - `TestDecodesNeverOutnumberTheSlots`: 16 at once on 2 slots with 5 ms timeouts, never more than 2 running.
  - `TestATimedOutDecodeStopsReading`.
  - `TestAPictureThatFailedIsNotFetchedAgainForAWeek`: three items, one picture URL, one request; after 8 days a second.
  - The race detector passes on `internal/images` and `tests/feature`.
- **The reviewer's bench**, rebuilt against the new code (`go test -c -overlay`, bench and rusage files only). Default limits, one run each:

  | Input | Before (review) | After |
  | --- | --- | --- |
  | big32-baseline | 100 MiB, 0.8 s | refused: pixels (8000×4000), 0.07 ms, no heap |
  | big32-prog444 | 594 MiB, 1.7 s | refused: pixels, 0.06 ms |
  | big32-prog-cmyk | 879 MiB, 3.0 s | refused: pixels, 0.06 ms |
  | bomb32-prog444-flat / -rescan | 587 / 596 MiB, 1.4 / 10.0 s | refused: pixels |
  | bomb32-prog-cmyk-flat / -rescan | 862 / 871 MiB, 2.0 / 13.5 s | refused: pixels |
  | bomb-acscan-200 / -2000 / -10mb | ran to the timeout and on | refused: pixels |
  | bomb32-rgba16 / -interlaced.png | 215 / 312 MiB | refused: pixels |
  | bomb32-lossless.webp | 196 MiB | refused: pixels (16383×1953) |
  | bomb32.gif | 115 MiB | refused: pixels |
  | camera-4000 | 82 MiB, 0.36 s | 74 MiB, 0.36 s (estimate 83) |
  | typical-1200 | 35 MiB, 0.14 s | 35 MiB, 0.14 s (estimate 36) |

  All 32 MP inputs now stop at the pixel limit. So that the other checks are proved on real files too, the same bombs were cut to under 16 MP (only the frame header's size changed) and new files were made at the limits:

  | Input (≤ 16 MP) | After |
  | --- | --- |
  | acscan-200 / -2000 / -10mb, prog444-rescan, prog-cmyk-rescan at 4000×2500 | refused: scans (more than 64), 0.24–1.7 ms |
  | prog444-flat at 4000×3000 | refused: pixels (progressive or CMYK over 10 MP) |
  | prog-cmyk-flat, big32-prog-cmyk at 3000×2000 | refused: memory (about 255 / 272 MiB) |
  | lossless WebP 16 MP | refused: memory (about 215 MiB) |
  | 16-bit RGBA PNG 14 MP, interlaced 14 MP | refused: memory (about 238 / 402 MiB) |
  | progressive 4:4:4 7.6 MP, progressive CMYK 4.8 MP | refused: memory (about 220 / 212 MiB) |

- **After a timeout** (bench with `TIMEOUT=100ms WAIT=1`, 3 runs on accepted 6–16 MP pictures):
  - each run returns at 100 ms;
  - one goroutine is left after the three runs (the last decode ending), not three;
  - the CPU used in the following 10 s is 89–130 ms: the cut-short decodes' last step, then nothing.

  Before, the decode went on to its end in the background (10–13.5 s on the rescan bombs) while a new one could start beside it.

### M1 (Major): memory per picture was far above the documented figures

- **Fix.** The pixel limit is now **16 MP**, plus the B1 checks and budget. Every input class was re-measured at its largest accepted size: peak heap in use, resident high-water mark of the bench process, and time.

  | Largest accepted, by kind | Estimate | Peak heap | Resident | Time |
  | --- | --- | --- | --- | --- |
  | baseline JPEG 4:2:0, 16 MP | 114 MiB | 105 MiB | 134 MiB | 0.54 s |
  | baseline JPEG 4:4:4, 16 MP | 151 MiB | 130 MiB | 165 MiB | 0.65 s |
  | progressive JPEG 4:2:0, 10 MP | 169 MiB | 100 MiB | 125 MiB | 0.45 s |
  | progressive JPEG 4:4:4, 5.9 MP | 176 MiB | 114 MiB | 191 MiB | 0.54 s |
  | CMYK JPEG, 9.7 MP | 175 MiB | 119 MiB | 172 MiB | 0.58 s |
  | progressive CMYK JPEG, 4 MP | 183 MiB | 120 MiB | 184 MiB | 0.55 s |
  | RGBA PNG 8-bit, 16 MP | 190 MiB | 161 MiB | 199 MiB | 0.81 s |
  | RGBA PNG 16-bit, 10 MP | 178 MiB | **171 MiB** | 183 MiB | 0.59 s |
  | interlaced RGBA PNG, 9.7 MP | 182 MiB | 128 MiB | 150 MiB | 0.55 s |
  | lossless WebP, 11 MP | 169 MiB | 120 MiB | 153 MiB | 0.71 s |
  | GIF, 16 MP | 109 MiB | 104 MiB | 144 MiB | 0.55 s |

- **Fits the worker.** The worst accepted picture, at the one decode per process, needs 171 MiB of heap, against `worker-images`' `GOMEMLIMIT` of 384 MiB. Its concurrency stays 2: the second job downloads (10 MiB at most) or waits for the slot. The process itself is about 70 MiB resident, so compose is unchanged.
- **Docs corrected to these numbers:**
  - `ingest.md`, Pictures: "One picture is decoded at a time per process" is now true, also after a timeout;
  - `deploy.md`, worker-images;
  - `.env.example` (`IMAGES_DECODERS`);
  - the Memory bullet above.

  `fetch.go`'s old comment ("about 128 MB") is gone with the slot it described.

### m1: layout 2 reversed the lower rows

- **Fix.** `mosaicSlots` mirrors only the first row (the feature's) in layout 2, so its lower rows read left to right. Short blocks now read 2,1,3,4,… like the design system's layout 2 of 7.
- **Test.** `make mosaic-check` checks each block's visual order (top to bottom, then left to right) against the expected order for every layout and size:
  - the sevens: 1,4,5,3,2,6,7 / 2,1,3,4,5,6,7 / 1–7;
  - shorter blocks: rank order, but 2,1,… in layout 2;
  - rank order in one column.

  Run on the reviewed frontend, it fails layout 2 with 4, 5 and 6 stories ("reads 2,1,3,6,5,4, want 2,1,3,4,5,6"). Now: all 105 blocks (21 × 5 widths) pass.

### m2: large blank space inside tiles

- **Fix.**
  - **No feature spans two rows beside stacked tiles in a short block.** The arrangements fill one row at a time (table below), and every tile in a row below the first has a cover. Layout 3's half-width two-row feature for 3 and 6 stories is gone; its short blocks use layout 1's.

    | Stories | Rows |
    | --- | --- |
    | 1 | feature, full width |
    | 2 | feature (4) + tall (2) |
    | 3 | feature + tall; side (6) |
    | 4 | feature + tall; side (4) + small (2) |
    | 5 | feature + tall; small, small, small |
    | 6 | feature + tall; side + small; small + side |

  - **In the grid, a tile's cover grows** to the height its text doesn't take (`components.css`), and a tile without a cover centres its text. This also fixes the design system's blocks of seven, whose two-row features had the same blank.
- **Test.** `make mosaic-check` measures the highest blank stretch inside each tile (the cover counts as filled). It fails over **120 px**, about four lines of body text. Run on the reviewed frontend, it reproduces the review's numbers at 1440: 430 (layout 2, 6 stories), 361 (1, 3), 234 (2, 3), 136 (rank 3 of 2, 5), 122 / 155 / 215 (the sevens). Now the most at any width is 84 px (tablet) and 65 px from 1280 up. The reviewer's own metric, which counts the generated cover's sky as blank, gives at most 115 px.
- **Screenshots** (deviceScaleFactor 2, retaken):
  - `after-*.png`: the four earlier cases, plus layout 2 with 6, layout 1 with 3 and layout 1 with 7;
  - `review-before-1440-*.png`: the last three as reviewed.

  `pictures-stream-*.png` are not retaken: they show the stream with real pictures, which needs the picture smoke setup described above. Its blocks of seven now have taller covers instead of blank space, as in `after-1440-layout-1-7-stories.png`.

### m3: files orphaned by the purge

- **Fix.** The purge deletes, per expired record, the picture's files first, then the record, under the picture's lock, and only when no other record names the picture. A failure leaves the record, to try again next night. A new step in the same "pictures" prune sweeps `images/` for files no record names, older than an hour (a fetch writes the files seconds before the record), checking again under the lock.
- **Test.** `TestThePurgeSweepsPictureFilesWithoutARecord`:
  - a fresh orphan survives the nightly prune;
  - two hours later its two files are swept;
  - a named picture and a file that isn't ours stay.

  `TestThePurgeDeletesOldAndOrphanedPictures` and the admin-switch test still pass.

### m4: race between prune and fetch

- **Fix.** A per-picture advisory lock (`pg_advisory_xact_lock` on the key, `Store.LockImage`). The fetch holds it while it writes the files and saves the record; the purge and the sweep take it before they check whether a record names the picture.
- **Test.** `TestThePurgeWaitsForAFetchStoringTheSamePicture` (committing database):
  - a fetch holds the lock while it stores a picture whose other record has expired;
  - the purge is seen waiting (`pg_locks`);
  - after the fetch commits, the expired record is gone and the files the new record names are still there.

### m5: the `/img` throttle wrote the cache on every request

- **Fix.** `handlers/images.Limiter`: a token bucket per address in the web process's memory (`golang.org/x/time/rate`, already in the build; IPv6 counted per /64, at most 100,000 addresses kept). Limit: **50 a second, bursts of 500**, instead of 1,200 a minute in the database cache.
- **Tests.** `handlers/images/limit_test.go` (bucket, refill, idle clients forgotten, IPv6 prefix) and `TestPictureRequestsAreLimitedPerClient` (at least 500 served, then 429 with `Retry-After: 1`).
- **Measured** with the reviewer's load tool on the dev server, 8 connections, one 960 px picture on MinIO:

  | Requests | p50 | p95 | p99 | max |
  | --- | --- | --- | --- | --- |
  | before (review) | | | 114 ms | 430 ms |
  | 500, within the burst, all 200 | 2.3 ms | 4.3 ms | 5.3 ms | 9.5 ms |
  | 3,000 (521 served, then 429s) | 0.6 ms | 3.1 ms | 4.9 ms | 8.8 ms |

  Throughput was about 3,200 a second. No cache row was written.

### m6: TDM on the picture itself

- **Fix.** Before the request, the picture host's `/.well-known/tdmrep.json` is checked with the existing TDM code (`Client.TDMFile`, cached per origin). A redirect to another origin checks that origin's file too. Then the response's `tdm-reservation` header overrides it (`TDM.Override`, now exported). A reserved picture gets no copy: `skipped`, reason `picture_tdm`. Its URL is remembered like a failure (B1).
- **Test.** `TestReservedPicturesGetNoCopy`:
  - a picture its site's tdmrep.json reserves is never requested;
  - one reserved by its header is requested once, for two items, and not stored;
  - a free picture of the same site is stored.

### Nits

- **Names.** Variants are stored by slot: `-480.webp` and `-960.webp` (a 900 px picture's larger variant is named 960; its real width is in `item_images.widths` for `srcset`). `/img` accepts exactly those two; `-0960`, `-481`, `-600` and `-96` are refused (`TestNamesAndPaths`).
- **PATCH without `show_images`** keeps the current value (pointer field). A missing source is still a 404 (`TestAPatchWithoutTheSwitchKeepsIt`).
- **"Run again" removes the item's failed job.** In the same transaction, failed `items.enrich` and `items.process` jobs whose payload names the item are deleted. The payload is parsed exactly; a near match such as another item 251 for item 25 stays (`TestAnAdminRunsAFailedItemAgain`). Retry in `/admin/jobs` already moved its own row.
- **"Failed items"** shows when the item failed (`updatedAt`, column "Failed") and sorts by it, most recent first.
- **Preview items** ("Add a source") queue their enrichment but no picture (`TestPreviewItemsQueueNoPicture`).

### Checks after the fixes

- `make lint` passes.
- `make test` passes (24 packages, `tests/feature` 36.8 s).
- `go test -race -count=1 ./internal/images ./tests/feature` passes (43.2 s, 71.1 s).
- `make browser-check` passes (guest pages): no request to another host, no CSP violation.
- `make mosaic-check` passes: no hole, every block in order, at most 84 px blank inside a tile.
- **Clean-up:**
  - the dev web server I restarted is stopped;
  - the load test's picture was deleted from MinIO;
  - no test rows are left in the dev database (`item_images` is empty);
  - no dev user's password was changed in this round.

## Accepted by the coordinator after the fix round

The independent review found one Blocker, B1: a hostile JPEG could keep a decoder running after its timeout. It also found one Major (M1, memory per picture), six Minors and five nits. All are fixed, each with a regression test.

I verified the fixes myself:

- `make lint` and `make test` pass (24 packages).
- `make mosaic-check` passes at phone, tablet, 1280, 1440 and 1920 px:
  - there are no holes;
  - every block reads in rank order;
  - at most 84 px of a tile is left blank.
- I rebuilt the reviewer's hostile-input benchmark against the fixed code:
  - every 32 MP bomb is refused in under 0.25 ms, using no heap;
  - a typical 1200 px picture still takes about 130 ms and 35 MB.
- I looked at the screenshots: layout 2 now reads left to right in its lower rows.

Still open, for a machine with normal DNS: run the picture backfill there to get the counts per failure reason and the t3n result. This sandbox resolves every outside host to a private address, which the SSRF guard correctly refuses.
