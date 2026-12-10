# Stream: ranking, visits and reading events

The stream ranks the recent stories of a person's subscriptions at read time (`internal/rank`, `stream/`, `internal/store/stream.go`). Architecture: `docs/architecture.md` §7.2 and §9; privacy: ADR 0006 (friends never influence ranking, reading is private).

## See it locally

Sign up and verify (`docs/how-to/accounts.md`), subscribe to sources on http://127.0.0.1:8000/sources, then open http://127.0.0.1:8000/stream. Stories need to be `ready` (`make worker`, `make fetcher`, `make scoring`; see `docs/how-to/scoring.md`).

## Ranking v0

1. **Candidates**: `ready` items of the person's active (not paused) subscriptions published in the last `STREAM_WINDOW_DAYS` (default 3; items without a date count from when we found them).
2. **Hard filters** from Settings: facts below "Hide stories with facts below" (default 30) and AI above "Hide stories with AI above" (default 85) are hidden. An AI value whose confidence is below the threshold (shown as "AI ?") hides nothing; nor does a missing signal, so unscored stories stay in the stream.
3. **"Only strong matches"** subscriptions keep only stories that match one of the subscription's topics or are close to the person's taste. Without topics and before the first like, such a subscription shows nothing.
4. **Score** (weights in `rank.DefaultWeights`):

   | Feature | Value | Weight |
   | --- | --- | --- |
   | Taste | cosine similarity to the taste vector (0 without one) | 1.0 |
   | Topics | subscription topics found in the labels, title or summary (case and accents ignored) | 0.6, +25 % per extra topic up to three |
   | Source affinity | `tanh(0.4·votes + 0.1·opens)` over the source's last 90 days | 0.4 |
   | Freshness | 1 for a new story, halving every 18 h | 1.0 |
   | High hype | hype above "Turn down stories with hype above" (default 70) | −0.8 |

5. **One story per cluster**: of a story's versions across sources, the best-scored one stays.
6. **Order**: unread stories first, then the ones already read or shown, each by score (ties: newer first). At most 350 stories (50 blocks).

Blocks hold seven stories; the first in a block gets the largest tile of the `Mosaic` layout, so tile size follows score rank inside the block. "Shuffle layout" only cycles the three layouts (kept in the browser), it doesn't reorder.

### "Why?"

Templated from the top features (`internal/rank/why.go`), never mentioning other people:

- the strongest reason: `Your topic "x".`, "Close to stories you liked.", "You often read {source}.", else "New from {source}." or "From your source {source}.";
- then at most one honest low rank: "High hype, so ranked low.", "Unlike stories you liked, so ranked low.", "You disliked stories from this source, so ranked low."

The line shows on every tile with "Show Why? on every tile" in Settings, otherwise only on the large tiles.

### Taste vector

Likes add and dislikes subtract an item's embedding, each weighted by `2^(−age/30 days)`; the sum is normalised (`internal/rank/taste.go`). The `UpdateTaste` job recomputes it from the latest 500 votes after every vote and stores it in `user_tastes`.

Similarity uses the first 256 of the 1024 embedding dimensions, normalised and stored as `halfvec(256)` in the generated column `item_enrichments.taste_embedding`. The embeddings are trained so their leading dimensions work on their own; reading the full 4 KB vectors of 50,000 items cost 600 ms on its own. No vector index: similarity is exact over the candidates.

## Visits, unread and Show more

- A **visit** starts when the stream's first page is opened after 30 minutes without stream activity (page loads, Show more, impressions). The ranking is computed once per visit and cached for an hour, so Show more continues the same order while new stories wait for the next visit. Changing subscriptions or Settings drops the cached ranking, so the change shows on the next look at the stream.
- **Unread** = never opened and not shown (an impression) before the current visit started. Stories shown during this visit stay unread until the next visit. The header shows "N of M unread".
- **Show more** loads the next block of seven into the page (the URL stays `/stream`).

## Events

`events` is partitioned by month (`CreateEventPartitions` runs daily and keeps three months ahead). Kinds:

- `impression`: a tile was at least half visible for 1 s; the browser sends them in batches (`POST /events`, at most 100 ids, every 5 s and when the page is hidden).
- `open`: `GET /items/{id}/open` records it and redirects to the article (http and https only).
- `vote` (`meta.value` 1 or −1; 0 takes the vote back) and `save` / `unsave` (only when something changed).

Events are private: they rank the person's own stream and later feed their own Stats.

## Summaries and translations

The tile shows the "what" summary in the person's summary language. If it exists only in another language, that one shows (marked with its language) and a `TranslateSummary` job is queued on the `summaries` queue. Without `ANTHROPIC_API_KEY` there are no summaries and no translations; the tile shows a trimmed excerpt of the feed description or the article instead.

Images: the feed's or article's image when it is https; otherwise `CoverArt` with a palette from the item's id.

## Benchmark

Ranking 50,000 items in the window from 30 subscriptions, p95 target below 150 ms. It needs an empty database of its own:

```shell
docker compose exec postgres createdb -U postgres newsgeister_bench
STREAM_BENCH_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:5436/newsgeister_bench \
  go test ./tests/feature -run StreamBenchmark -v -timeout 30m
docker compose exec postgres dropdb -U postgres newsgeister_bench
```

`go test ./internal/rank -bench Rank` measures the scoring alone.
