# Stream: ranking, visits and reading events

The stream ranks the recent stories of a person's subscriptions at read time (`internal/rank`, `stream/`, `internal/store/stream.go`). Architecture: `docs/architecture.md` §7.2 and §9; privacy: ADR 0006 (friends never influence ranking, reading is private).

## See it locally

Sign up and verify (`docs/how-to/accounts.md`), subscribe to sources on http://127.0.0.1:8000/sources, then open http://127.0.0.1:8000/stream. Stories need to be `ready` (`make worker`, `make fetcher`, `make scoring`; see `docs/how-to/scoring.md`).

## Ranking v0

1. **Candidates**: `ready` items of the person's active (not paused) subscriptions published in the last `STREAM_WINDOW_DAYS` (default 3; items without a date count from when we found them), up to the start of the visit.
2. **Rules** the person made with the Agent run first (`docs/how-to/agent.md`): a rule that always shows a story beats every filter below and "only strong matches"; a hiding rule drops the story; turning down and up multiply its weight (the score gets `ln(factor)`; all factors together stay within 0.05–3).
3. **Hard filters** from Settings: facts below "Hide stories with facts below" (default 30) and AI above "Hide stories with AI above" (default 85) are hidden. Only an AI value from an LLM scorer (a scorer named `llm-*`) with a confidence of at least 0.5 can hide a story. Every other AI value shows as "AI ?" and hides nothing: Laya's, and an LLM's given with less confidence. A missing signal hides nothing either, so unscored stories stay in the stream. Settings says the same under the sliders.
4. **"Only strong matches"** subscriptions keep only stories that match one of the subscription's topics or are close to the person's taste. Without topics and before the first like, such a subscription shows nothing.
5. **Score** (weights in `rank.DefaultWeights`):

   | Feature | Value | Weight |
   | --- | --- | --- |
   | Taste | cosine similarity to the taste vector (0 without one) | 1.0 |
   | Topics | subscription topics found in the labels of the language model labeller, the title or the summary (case and accents ignored) | 0.6, +25 % per extra topic up to three |
   | Source affinity | `tanh(0.4·votes + 0.1·opens)` over the source's last 90 days | 0.4 |
   | Freshness | 1 for a new story, halving every 18 h | 1.0 |
   | High hype | hype above "Turn down stories with hype above" (default 70) | −0.8 |

6. **One story per cluster**: of a story's versions across sources, the best-scored one stays.
7. **Order**: unread stories first, then the ones already read or shown, each by score (ties: newer first). At most 350 stories (50 blocks).
8. **Source mix**: a block of seven holds at most two stories of one source. When a source has its two, the next best story of another source takes the place; the passed-over stories come back as soon as their source has room again. Only when nothing else is left do more stories of one source follow each other (`rank.Mix`).

Blocks hold seven stories; the first in a block gets the largest tile of the `Mosaic` layout, so tile size follows score rank inside the block. "Shuffle layout" only cycles the three layouts (kept in the browser), it doesn't reorder.

### "Why?"

Templated from the top features (`internal/rank/why.go`), never mentioning other people:

- the strongest reason: `Your topic "x".`, "Close to stories you liked.", "You often read {source}." (only after opening at least three of its stories in 90 days; a like alone doesn't count as reading), else "New from {source}." or "From your source {source}.";
- then at most one honest low rank: "High hype, so ranked low." (only when hype actually cost the story a place: without the penalty it would rank above the story before it), "Unlike stories you liked, so ranked low.", "You disliked stories from this source, so ranked low."

The line shows on every tile with "Show Why? on every tile" in Settings, otherwise only on the large tiles.

### Taste vector

Likes add and dislikes subtract an item's embedding, each weighted by `2^(−age/30 days)`; the sum is normalised (`internal/rank/taste.go`). The `UpdateTaste` job recomputes it from the latest 500 votes after every vote and stores it in `user_tastes`.

Similarity uses the first 256 of the 1024 embedding dimensions, normalised and stored as `halfvec(256)` in the generated column `item_enrichments.taste_embedding`. Reading the full 4 KB vectors of 50,000 items cost 600 ms on its own. No vector index: similarity is exact over the candidates.

This only works for embedding models trained so that their leading dimensions are an embedding on their own ("Matryoshka"). The embedding task in `internal/ai/defaults.json` lists them in `params.nested_256_models`. The stream compares only embeddings whose `embedding_model` is the configured embedding model, and the taste is built only from those:

- a configured model that is not in the list switches taste similarity off (the app logs "Taste similarity is off" at start); the stream then ranks by topics, affinity and freshness;
- after switching to another listed model, stories embedded by the old model get no similarity until they are embedded again, and the taste is rebuilt from votes on stories of the new model.

## Visits, unread and Show more

- A **visit** starts when the stream's first page is opened after 30 minutes without stream activity (page loads, Show more, impressions). Its start and the clusters shown in it are kept in the session, so each browser or device has its own visit.
- The ranking is computed once per visit and cached for an hour under the person, the visit and a generation. It only takes stories published before the visit started, so new stories wait for the next visit.
- **Unread** = no story of the cluster was ever opened, and none was shown (an impression) before the current visit started. Opening any copy of a story in another source marks the story read. Stories shown during this visit stay unread until the next visit. The header shows "N of M unread".
- **Show more** loads the next block of seven into the page (the URL stays `/stream`).
- **Changes within a visit.** Changing subscriptions or Settings raises the person's generation, which drops the cached rankings of all their devices. Show more then ranks the rest anew, with the change applied and without the clusters already shown in the visit, so nothing repeats; the same happens when the cached ranking expired during a long visit. Opening the first page always starts from a full ranking. Blocks already on the page stay as they are.

## Events

`events` is partitioned by month (`CreateEventPartitions` runs daily and keeps three months ahead; concurrent runs wait on an advisory lock instead of failing on a duplicate table). Kinds:

- `impression`: a tile was at least half visible for 1 s; the browser sends them in batches (`POST /events`, at most 100 ids, every 5 s and when the page is hidden).
- `open`: `GET /items/{id}/open` records it and redirects to the article (http and https only). A link on another site (`Sec-Fetch-Site: cross-site`) still leads to the article but records nothing, so it can't mark stories read or lift a source's affinity. Browsers that don't send the header are counted.
- `vote` (`meta.value` 1 or −1; 0 takes the vote back) and `save` / `unsave` (only when something changed).

Events are private: they rank the person's own stream and later feed their own Stats. Opens, votes, saves and impressions are only accepted for stories the person can see: from their subscriptions (paused ones too), their saves, the preview of their own "Add a source" discovery, or a recommendation they may see (`policy.CanOpenRecommendedItem`); anything else is a 404.

The taste update after a vote runs on the `reading` queue, ahead of ingest and scoring.

## Tiles

- Type and label chips show only when an LLM scorer gave them, or the scorer was at least 0.8 sure of that label (`domain.LabelConfidenceMin`). Laya's labels are usually that sure, so this mostly hides its rare unsure ones.
- **Mosaic blocks.** One block per page of seven, cycling the design system's three layouts. A block of fewer stories (the last page, Saved) gets an arrangement of its own that fills whole rows, one row at a time (`mosaicSlots` in `StreamTile.tsx`; why: `docs/planning/design-changes.md`), so no block leaves a hole. Layout 2 has its feature on the right in its first row only. In the grid a tile's cover grows to its row's height and a coverless tile centres its text, so tiles have no large blank inside. Tiles are in rank order in the DOM, best story first and biggest. `/dev/mosaic` (local only) shows every block size in each layout; `make mosaic-check` (app running, `npm run build` first) measures them at 390, 768, 1280, 1440 and 1920 px. It fails on an empty area over 24 × 24 px, on tiles out of rank order, on a block whose reading order (top to bottom, then left to right) isn't the one expected for its layout and size, and on more than 120 px of blank height inside a tile (about four lines of text; the cover counts as filled).
- On phones (below 720 px, the design system's own breakpoint) the Mosaic is one column; a side tile then puts its picture on top. That is CSS (`app-tile--side` in `resources/css/components.css`), so the first render is already right. At the same width the side nav moves into a drawer that a burger button in the header opens (`PhoneNav`); the handle in the header is the user menu (`UserMenu`: My recommendations, Log out).
- **Card stack (phones).** Below 720 px the stream offers a Scroll / Cards switch (remembered in `localStorage` as `stream.phoneView`, per device). Cards shows one story at a time in a tall tile, with the next two peeking out below (`StreamStack.tsx`, CSS `.app-cardstack` in `components.css`). Swiping the top card away, either way, shows the next story; it is not a vote (Like and Dislike are). Previous / Next and the arrow keys do the same without swiping. Only the top card counts for impressions, and the next page loads while four cards are left. With reduced motion the cards switch without animation.

## Summaries

The tile shows the "what" summary in the article's language, whoever reads it: an English article gets an English line, a German one a German line (`SummarizeItem` on the `summaries` queue writes it once per item). Nothing is translated, and topics and rules match the title and this one summary. An article whose language is unknown gets an English summary. The title and summary carry the article's `lang`. Without `ANTHROPIC_API_KEY` there are no summaries; the tile shows a trimmed excerpt of the feed description or the article instead.

Images: our copy of the article's picture (`/img/…`, 480 and 960 px in `srcset`, `StoryCover`), when there is one and the source's pictures are on; otherwise, or when it doesn't load, the generated cover with a palette from the item's id. The picture is decorative (empty `alt`, hidden from screen readers): the title next to it names the story. Pipeline: `docs/how-to/ingest.md`, "Pictures".

## Performance

- The candidates query is planned with its arguments every time (pgx `QueryExecModeDescribeExec`, which also brings binary results). As a prepared statement, its generic plan could not use the statistics of the window, guessed a few hundred rows and used nested loops over tens of thousands.
- What rules and topics read is worked out when it is written, not per request: `items.match_words` holds the title and the summaries in every language, normalized (lower case, no accents, single spaces), and is refreshed when an item gets ready or a summary is saved. Trusted labels, type and language are plain columns; the query brings them only for the sources whose subscription has topics or that a rule reads, and the words only where a topic is matched.
- `item_enrichments` carries `source_id` and `window_at` (the item's publication time, or its creation time), kept in step with `items` by triggers, and the index `item_enrichments_window_index (source_id, window_at)`. The query reads the enrichments of the window through it instead of joining all of them; with rules it is forced (`enable_seqscan` off inside its transaction), as the planner otherwise misjudges the window. The enrichment columns are worked out in a subquery, so the taste embeddings don't travel through the join.
- Rows are scanned without copying (zero-copy text, labels and types made strings once, words of many rows in one shared string, candidates gathered in chunks), since every allocation per row shows with a hundred thousand rows.
- Control characters (C0, DEL) are taken out of titles, authors, feed text, article text and summaries when they are stored (`domain.CleanLine`, `domain.CleanText`): the match words are separated by them nowhere, and the model never sees them.
- Outside a transaction it runs on a pgx connection of its own (`store.Raw`, set up in `services`), which scans rows several times faster than `database/sql`. It runs in a read-only transaction that lowers PostgreSQL's parallel costs, so a large `item_enrichments` is read by parallel workers. Tests run inside a transaction and use the ordinary connection.
- Affinities and read stories are read while the candidates query runs.

## Benchmark

Ranking 50,000 items in the window from 30 subscriptions, p95 target below 150 ms. It needs an empty database of its own:

```shell
docker compose exec postgres createdb -U postgres newsgeister_bench
STREAM_BENCH_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:5436/newsgeister_bench \
  go test ./tests/feature -run StreamBenchmark -v -timeout 30m
docker compose exec postgres dropdb -U postgres newsgeister_bench
```

`go test ./internal/rank -bench Rank` measures the scoring alone.

The seed is realistic for a week: 50,000 ready items in the 3-day window and 67,000 older ones published 73 to 167 hours ago (about 117,000 in the last 7 days, which the agent's simulations read), scored, with summaries, labels and languages, then `VACUUM FULL` and `ANALYZE`. `TestStreamBenchmark` measures the ranking in the test process; `TestStreamHTTPBenchmark` (run it after, on the same database) measures `GET /stream` through HTTP, signed in, with the cached ranking forgotten before every request, with 0, 5 and 20 rules; `GET /rules` with its counts not cached; a cold simulation; and a quick answer a second after the agent page opened. `TestRulesBenchmark` splits the ranking with 20 rules into the query and the scoring. The latest numbers are in `docs/planning/results/phase-04-agent.md`.

The development Postgres in Docker has `shared_buffers` at its default of 128 MB, smaller than the week of items and enrichments, so reads go through the operating system's cache; a production database with more shared buffers reads less.
