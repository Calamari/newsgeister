# Phase 2 – Scoring and eval: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-02-scoring.md`.

## What was built

- **Model gateway** (`internal/ai`, no Laravel Go imports): tasks `signals`, `signals_shadow`, `summary`, `embedding` from `internal/ai/defaults.json` (overridable by a JSON file in `AI_CONFIG_FILE` and a few env variables). Every attempt is logged to `ai_calls` (task, provider, model, tokens, cost, latency, item, error); cost comes from the price table and is `null` for a model without a price. Per-provider timeout, concurrency limit and retries with exponential backoff and jitter on 429/408/5xx and network errors, honouring `Retry-After`. A provider without a key is disabled with one log line at start (`AI provider disabled: its tasks are skipped.`) and on `/admin/costs`.
- **Providers**: Anthropic through the official Go SDK (v2.20), built with `option.WithoutEnvironmentDefaults()` so `ANTHROPIC_BASE_URL` and the other `ANTHROPIC_*` variables of the host are never read; the address is our `ANTHROPIC_API_BASE`. Voyage embeddings (`voyage-4`, 1024 dimensions). Laya over HTTP. Fakes for tests only (`AI_FAKE`, honoured only with `APP_ENV=testing`).
- **Laya** (`docker-compose.yml`): Laya v0.6.0 built from the upstream repository at commit `a3f64e75` with CPU torch, the `multilingual` checkpoint (`LAYA_ENGINE`) loaded before the healthcheck passes, weights in the `laya_models` volume, host port 8706. `make laya`; `make start` includes it.
- **Deciders** (`internal/ai/decide`): `Laya` (one `POST /v1/systemone` with all questions; keeps per-level probabilities, `answer_confidence`, `prediction_set`, abstention and the raw answer) and `LLM` (one Messages call with structured output: a JSON schema built from the questions). Both return an answer per question with value, confidence and route.
- **Rubric v1** (`internal/ai/rubric`): facts density, facts sourcing, hype (five levels each), AI likelihood and AI disclosed (yes/no), type (nine options), one yes/no question per label from the new `labels` table (seeded with the 15 labels). All mapping to 1–100 happens in `rubric.Map`.
- **Pipeline** (`internal/ai/enrich`, job `items.enrich` on the `enrich` queue): after dedup an item stays `extracted` (with its `cluster_id`) and is queued for enrichment: language (lingua-go) → signals (active scorer) → shadow scorer for a stable 10 % share → embedding → cross-source cluster (cosine ≥ 0.92 within 48 h, pgvector HNSW) → `ready` → source averages (last 20). The summary (`items.summarize`, `summaries` queue) follows and is skipped without an Anthropic key; `Summarize(ctx, id, language)` also serves other languages later. Every step is stored before the next, so retries redo only what is missing. `items.rescore` scores items with another scorer.
- **Schema**: `items.feed_content`, `items.content_origin`, state `skipped`; `ai_calls.provider`, `error`, nullable tokens and cost; `item_enrichments.scorer`, `embedding_model`, `updated_at` and `embedding vector(1024)` with an HNSW cosine index; new `labels`, `item_scores`, `eval_entries`, `eval_runs`, `eval_results`, `eval_samples`. Architecture §5, §7 and §9 updated.
- **Backfill**: `scoring:backfill --since=7d --scorer=… --limit=10000` (`make score-backfill`) queues items without scores, round-robin across sources so one big source doesn't go first.
- **Eval set**: `/admin/eval` with four candidate lists (daily sample picked by the scheduled `eval.sample` job at 05:41, low confidence, shadow disagreement, search), the article page with blind mode and the entry form, `/admin/eval/entries` (filters, edit, delete), the runner `eval:run --task signals --scorer … --split dev|test|all` (`cmd/eval`, `make eval`) with MAE, share within ±10, type and `ai_disclosed` accuracy, label precision/recall/F1, cost and p50/p95 latency, and `/admin/eval/runs` to compare two runs side by side. `/admin/costs` shows `ai_calls` per day, task and model.
- **Phase 1 follow-ups**: feed content fallback (`content:encoded`, else the description; at least 15 words) for pages that can't be fetched for good or have no article text, `content_origin = page | feed`; state `skipped` for items without text and without usable feed content, shown as "No text" on the admin pages instead of as failures; hnrss.org front page in the seeds as a suggested source.
- **Make**: `make laya`, `make scoring` (worker for `enrich,summaries`), `make score-backfill`, `make eval SCORER=… SPLIT=…`; `make start` includes Laya.
- **Docs**: `docs/how-to/scoring.md`, `docs/how-to/eval.md`, troubleshooting (keys, Voyage limits, `ANTHROPIC_BASE_URL`, Laya build behind a TLS proxy, Laya `model`, slow Laya, items staying `enriched`), local setup (Laya first start), ingest how-to (states, fallback).
- **Tests**: unit tests for the gateway (retry with `Retry-After`, every attempt logged with its cost, no retry of a 400, giving up after the retries, disabled provider, meter, config override), the Anthropic client against a local server with `ANTHROPIC_BASE_URL` pointing elsewhere (request shape, structured output, 429 with `Retry-After`, refusal), Voyage (order, request, 429), rubric mapping, the Laya client against a fixture server with an answer recorded from the real container, the LLM decider through the SDK against a fixture server, `ParseLLM` (clamping, missing answers, unknown options, prose), clustering, cosine, language detection, the shadow share, eval metrics, feed content extraction. Feature tests: enrichment end to end with fake providers (scores, enrichment, embedding, summary, `ai_calls`, source averages), the shadow scorer and the disagreement list, feed fallback / skipped / failed on a fixture site, backfill, curation (daily sample, search, blind mode, save with Inertia's text values, saved values shown, validation and unknown labels, edit, delete), the runner on a fixture set with the runs and costs pages, admin auth on every new page. Existing tests follow the new states.

### Components

From the design system: PageHeader, Card, DataTable, StatTile, StatusBadge, Chip, Button, TextField, SelectField, Checkbox, SegmentedControl, SignalBars, DailyBars (plus the phase 1 ones). The Slider is not used for the entry form: the design system keeps it for ranking thresholds, so the scores are number fields with the level descriptions as hints.

Our own, new in `resources/js/components/` (CSS in `resources/css/components.css`, tokens only), all on `/dev/components`:

| Component | Why |
| --- | --- |
| `ArticleText` | The extracted article text as readable paragraphs (split on blank lines). No design system component shows long body text. |
| `SignalsTable` | The rubric values side by side, a column per scorer, the saved entry or an eval run, with "% sure" under each value and labels as `Chip`s. Composed from `DataTable` and `Chip`; used on the article page and the runs comparison. |
| `RubricFields` | The entry form's fields (four 1–100 number fields with level hints, type select, AI-disclosed checkbox, label checkboxes with their descriptions, note), shared by the article page and the edit page. Composed from `TextField`, `SelectField`, `Checkbox`. |

Changed: `AdminShell` got the admin navigation (Sources, Eval, Runs, Costs); `ItemStatus` knows `skipped` ("No text").

## Decisions taken without the product owner

- **`item_enrichments` stays a table** holding the active scorer's values plus the embedding; `item_scores` holds every scorer's results with the raw answer. A view would have had to pick the active scorer per row and carry the embedding elsewhere.
- **No-text items get the state `skipped`** (reason in `error`), counted as "No text" in the admin, not as failures. A page that couldn't be fetched (403, robots.txt, 404) and has no usable feed content stays `failed`: that's a fetch problem worth seeing.
- **Feed content needs at least 15 words** (`INGEST_MIN_FEED_WORDS`) to stand in for the article. I started with 60, but the smoke run showed the New York Times feed carries 17–50 words per article, so 60 would have kept the owner's NYT feed unusable, against the phase 1 decision ("headline + feed summary"). 15 keeps one-sentence teasers and drops link-only entries (hnrss.org: "Article URL … Points … Comments", 11 words). Signals on a teaser are weak; see below.
- **Dedup compares with items that passed dedup** (`extracted` with a cluster, `enriched`, `ready`), because items are no longer `ready` right after dedup.
- **Pipeline package `internal/ai/enrich`**, framework-free like the rest of `internal/ai`; jobs in `jobs/enrich.go` adapt it.
- **Separate queues**: `default` for ingest, `enrich` and `summaries` for scoring, so a slow Laya doesn't hold up fetching. `make worker` runs `default`, `make scoring` the other two.
- **Shadow scorer `llm-sonnet` on a stable 10 %** (an fnv hash of the item id), so the same items are always in the share. Without an Anthropic key the shadow is off. A shadow failure is logged, not fatal.
- **Laya's route**: `review` when Laya abstains or answers below `min_confidence` 0.5 (Laya's own gate on `answer_confidence`); labels don't count for the route or the item's minimum confidence, since 15 yes/no labels would send almost every item to review.
- **Laya requests always name the checkpoint** (`model`): without it Laya routes by language and tried to download a checkpoint we don't load, which fails offline.
- **Laya reads the checkpoint's full window** (no `max_len`): faster settings read only the start of each article. See Benchmarks; a product owner decision below.
- **Own HTTP clients for Voyage and Laya**: Voyage publishes no Go SDK and the endpoint is one JSON POST; Laya publishes a Python server, an in-process ONNX port for Go and no HTTP client. Anthropic uses the official SDK.
- **`voyage-4` with 1024 dimensions** as Voyage's current general multilingual model (same price as `voyage-3.5`, $0.06 per million tokens); the dimension is fixed in the migration with an HNSW cosine index.
- **Voyage provider limits**: concurrency 2, backoff 5 s, 3 retries; the account here is rate limited (see Smoke run).
- **Laya's price is 0** (self-hosted): its calls get cost 0, not `null`; `null` stays reserved for models without a known price.
- **lingua-go with 16 European languages** in low-accuracy mode (fast, small); the feed's language stays when lingua is unsure.
- **No refusal fallback for the LLM scorer yet**: a refusal is an error for that item (the shadow logs it; as active scorer the job retries and then fails). Server-side fallbacks need the beta Messages endpoint; left as a follow-up.
- **Without a Voyage key, enrichment fails items** (`enrichment: embedding: … provider disabled`) rather than leaving them half done forever; the key is required, and the start log says so.
- **Eval calls are logged under the task `eval_signals`**, so eval costs stay apart from production on `/admin/costs`.
- **Eval entries also snapshot title, source, URL and language**, so an entry stays readable when its item is deleted (`item_id` becomes null).
- **The daily sample** picks `EVAL_DAILY_SAMPLE` (10) random scored items of the last day at 05:41, once per day.
- **The saved entry's values are shown next to the scorers'** after saving (blind mode ends there), so the comparison the spec asks for is on one table.
- **Tests turn the shadow off** (`SIGNALS_SHADOW_SHARE=0` in the test env) and one test turns it on for every item, so results don't depend on item ids.
- **`make start` includes Laya** as the spec asks; the tests don't need it.
- **One Laya request at a time per process** (`concurrency` 1): Laya serves requests one after another, so parallel requests only queue up there and run into the 60 s timeout (two did with 2).
- **Items waiting for enrichment are swept only after 6 hours** (`ITEM_ENRICH_SWEEP_AFTER`), not after the 5 minutes used for ingest: with Laya at ~2 articles a minute a backlog is normal, and an earlier sweep only queued duplicate jobs.
- **`eval:run` on an empty eval set is a warning, not a failure**, so CI's eval step passes on a fresh database.

## Smoke run results

Run on 10 December in this sandbox with the real providers that were available: Laya (`laya-multilingual`) as the active scorer and Voyage for embeddings. **No Anthropic key**, so no summaries, no LLM scorer and no shadow scores: those parts ran only against fixture servers in the tests, and the numbers below contain no LLM output.

Setup: the phase 1 database (about 900 `ready` items), `make start`, `make migrate`, `scoring:backfill --since=7d`, the worker binary on `enrich,summaries` with one Laya request at a time, then a fresh `fetch-once` of all sources (plus hnrss.org) while the backfill was still running. At 205 scored backfill items I deleted the remaining 102 backfill jobs so the run reached the fresh items; those 36 items are still `extracted` and the sweeper queues them again after `ITEM_ENRICH_SWEEP_AFTER`.

| What | Result |
| --- | --- |
| Items scored by Laya | 293 (206 from the backfill, 87 fresh) |
| Items with an embedding, `ready` | 291 |
| Laya latency per article (280 calls, one at a time) | p50 19.4 s, p95 30.4 s, ~15,200 input tokens per call; 2 timeouts (both while two requests ran at once, before concurrency was set to 1) |
| Laya cut the article | 46 of 103 checked (state tokens p50 765, max 2,879) |
| Voyage | 291 calls ok, 182 answered 429 (account without payment method: 3 requests, 10,000 tokens a minute), all retried; p50 486 ms, p95 1.7 s, ~1,100 tokens per article, $0.019 in total |
| Failed jobs | 1 enrich job (item 822) after its retries all hit Voyage's 429; 8 ingest jobs for NPR (`robots.txt` HTTP/2 stream errors through the proxy, as in phase 1) |
| `eval:run` on the 5 builder entries (`--split all`) | MAE facts density 20.6, sourcing 16.2, hype 31.0, AI likelihood 31.2; type accuracy 40 %; p50 15.9 s per entry; cost $0. Five entries say nothing about quality, they show that the runner works end to end. |

Fresh ingest (107 new items): 86 `ready` (71 from the page, 15 from the feed: New York Times 7, Al Jazeera 5, ZDF 2, hnrss.org 1 Ask HN text post), 1 still waiting on a Voyage retry, 6 `skipped` (tagesschau video and live pages), 11 `failed` (9 × 403, 2 × robots.txt; Product Hunt's 8–16-word feed entries and hnrss.org link-only entries are below the 15-word minimum), 3 NPR items stuck on the robots.txt errors.

What Laya's scores look like (293 items, rubric v1):

| Score | p25 | p50 | p75 | min–max |
| --- | --- | --- | --- | --- |
| facts density | 43 | 46 | 50 | 27–58 |
| facts sourcing | 49 | 54 | 58 | 24–70 |
| hype | 45 | 51 | 57 | 19–85 |
| AI likelihood | 1 | 3 | 71 | 1–100 |

- The three five-level scores sit close to the middle: Laya spreads probability over the levels and the mapping averages them, so almost nothing is far from 50.
- AI likelihood is bimodal and not plausible: Golem averages 73, heise's class-action article gets 92, a taz climate article 97.
- 289 of 293 items have a minimum confidence below 0.5, so 289 go to `review` (p50 0.34).
- Type: `other` 84, `listicle` 78, `opinion` 34, `announcement` 28, `sponsored` 20, `press_release` 15, `report` 15, `review` 10, `interview` 9. Straight news is mostly called `listicle` or `other`; a SPIEGEL politics article came out `sponsored`.
- Labels: 8.4 of 15 per item on average; `technology` 231, `local` 226, `economy` 225, `press_release` 214, `science` 213 … `sports` 19. Laya says "yes" to most label questions.
- By language: 157 German, 136 English items; no visible difference.

Ten random scored items:

| Item | Source | Lang | Title | Density | Sourcing | Hype | AI | Type | Labels | Min. conf. |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 27 | heise online | de | Geld zurück für 1&1-Internetkunden? Sammelklage startet | 58 | 59 | 76 | 92 | listicle | 12 | 0.33 |
| 180 | taz | de | GTA V in der Klimaforschung: Los Santos säuft ab | 41 | 48 | 47 | 97 | other | 10 | 0.45 |
| 339 | FAZ aktuell | de | Freie Wähler: Was will Aiwangers Lebensgefährtin? | 47 | 55 | 51 | 57 | opinion | 13 | 0.37 |
| 461 | SPIEGEL | de | Dario Amodei: »Time«-Magazin kürt Anthropic-Chef … | 46 | 57 | 62 | 48 | other | 7 | 0.34 |
| 550 | ZDFheute | de | AfD-Fraktion beantragt Kündigung von Rundfunkverträgen | 46 | 56 | 54 | 1 | opinion | 11 | 0.31 |
| 890 | BBC News | en | Why Met Office scientists are 'truly shocked' by record … | 47 | 54 | 48 | 1 | announcement | 9 | 0.27 |
| 1089 | SPIEGEL | de | AfD-Regierung in Sachsen-Anhalt: Felix und Laurens Noth… | 42 | 49 | 53 | 6 | sponsored | 1 | 0.37 |
| 1329 | FAZ aktuell | de | Rhein-Main-Liveblog: IHK Frankfurt benennt amtierende H… | 47 | 57 | 53 | 1 | listicle | 5 | 0.34 |
| 1792 | New York Times | en | I Wrapped My Mom in a Real-Life Hallmark Christmas (feed teaser) | 31 | 31 | 43 | 1 | other | 0 | 0.42 |
| 1799 | New York Times | en | Houston Schools Consider Resignation of Superintendent (feed teaser) | 35 | 49 | 28 | 1 | opinion | 0 | 0.47 |

Clusters at 0.92: five cross-source clusters, all correct (Wirecard trial twice: SPIEGEL/heise and tagesschau/Deutschlandfunk; leaked passport data TechCrunch/WIRED; Eritreans barred from the UK Guardian/BBC; Apple's managed financing hnrss.org/The Verge). Several real pairs were missed: for each of 277 embedded items I took the most similar item of another source within 48 hours. Same-story pairs sit between 0.80 and 0.92 (Wirecard 0.84–0.88, Fritzbox 0.90, 1&1 class action 0.89, Sachsen-Anhalt budget 0.89, AlphaFold 0.905, the Amodei Time story English/German 0.835), and pairs about the same topic but not the same story start around 0.80. Items with a cross-source neighbour: 10 at ≥ 0.92, 18 at ≥ 0.88, 23 at ≥ 0.85, 45 at ≥ 0.80 (median of all 0.52).

While running I found and fixed three problems (separate commits): the sweeper queued items that waited for enrichment again every 5 minutes, so the enrich queue filled with duplicate (harmless, no-op) jobs (`ITEM_ENRICH_SWEEP_AFTER`); the feed fallback's 60-word minimum never applied to the NYT teasers and words inside URLs let link-only entries through (15 words, URLs not counted); `eval:run` failed on an empty eval set, which CI hits (now a warning).

## Benchmarks

All on this sandbox: 4 CPU cores, Laya with 4 threads (`LAYA_THREADS`), Postgres in Docker.

| What | Result |
| --- | --- |
| Laya image build (upstream Dockerfile, CPU torch, weights baked in the sandbox build) | 2 min; image 3.09 GB (986 MB compressed); checkpoint `multilingual` 678 MB in the volume; preloading it took 13 s |
| Laya, one 662-word article (988 state tokens), the 22 questions of rubric v1, full window | 30.7 s, 22,518 input tokens (every question re-reads the text) |
| Same with `max_len` 512 | 15.7 s |
| Same with `max_len` 256 | 6.2 s |
| 4 requests at once | finished after 30, 55, 81, 106 s: Laya serves them one after another, no gain |
| Laya in the smoke run (280 real articles, one at a time) | p50 19.4 s, p95 30.4 s per article |
| Voyage `voyage-4`, one article (~1,100 tokens) | p50 ~0.5 s; $0.00007 per article |
| Feature and unit tests (`go test -count=1 ./...`) | 17 s with a warm build cache (feature tests 2.3 s) |

## What the product owner should look at

1. **Laya's quality on rubric v1** (Smoke run): the scores are compressed around 50, AI likelihood is implausible, most labels are "yes" and nearly everything is routed to review. As it stands, Laya's signals should not drive ranking. Decide whether to (a) build a real eval set (50–100 entries in `/admin/eval`) and compare Laya with the LLM scorer once there is an Anthropic key, (b) reword the rubric for Laya (labels as one choice question, shorter instructions), or both. The scorer is a config value, so switching costs nothing.
2. **An Anthropic key** is needed to try summaries, the LLM scorer and the shadow scorer at all; none of them has made a real call yet.
3. **Cluster threshold**: 0.92 found 5 correct clusters and missed many same-story pairs at 0.84–0.91. I suggest about 0.85 (`CLUSTER_THRESHOLD`); below 0.82 topics start to merge. Your call, since a wrong merge hides an article.
4. **Laya speed against what it reads**: ~2 articles a minute reading the first ~870 tokens. `max_len` 256 is 5× faster but reads a third as much. With 1,000 items a day Laya needs about 8 hours of CPU. Options: accept it, use a shorter window, ask fewer questions per call, more cores, or the LLM for some sources.
5. **Feed teasers** count as content from 15 words up (NYT, Al Jazeera, ZDF). Their signals are weak (both NYT examples above). Keep them, mark them in the UI later, or raise the minimum?
6. **Voyage**: add a payment method; the free tier (3 requests a minute) made 182 of 473 embedding calls wait and failed one item.
7. **`make start` builds Laya** (about 3 GB image and 680 MB of weights on the first start). If that is too heavy for everyday development, Laya could move to its own profile (`make laya` only).
8. **No refusal fallback** for the LLM paths yet; worth adding before the LLM becomes the active scorer.

## How to test it

Automated (no keys, no Laya, no internet; Postgres from `make start`):

```shell
make lint
make test                      # go test ./... and the frontend type check
npm run build
go test ./internal/ai/... ./internal/evals ./tests/feature -run 'Scor|Eval|Entry|Feed|Backfill|Shadow|Laya|LLM|Gateway'
```

By hand, with real providers:

```shell
make start                     # includes Laya; the first start builds it (minutes) and downloads ~680 MB of weights
make migrate && make seed
# .env: VOYAGE_API_KEY (proxy-injected in the Claude Code cloud environment), ANTHROPIC_API_KEY if you have one,
#       ADMIN_USER / ADMIN_PASSWORD, INGEST_HTTP_PROXY=$HTTPS_PROXY behind a proxy
make fetch-once
make worker                    # ingest (Ctrl+C when the default queue is empty)
make scoring                   # signals, embeddings, clusters, summaries; about 2–3 articles a minute
make score-backfill SINCE=7d   # items from before phase 2
make web                       # or make dev
```

- http://127.0.0.1:8000/admin/sources: the "No text" column; items with text from the feed.
- http://127.0.0.1:8000/admin/eval: candidate lists; open an article, score it blind, save; the scorers' values appear next to yours.
- http://127.0.0.1:8000/admin/eval/entries: filter, edit, delete.
- `make eval SCORER=laya-multilingual SPLIT=all`, then http://127.0.0.1:8000/admin/eval/runs (pick two runs to compare).
- http://127.0.0.1:8000/admin/costs: calls, errors, tokens, cost and p95 latency per day, task and model.
- `curl -s localhost:8706/health` answers when Laya is up.
- `/dev/components` (with `APP_ENV=local`): ArticleText, SignalsTable, RubricFields.

## Known limitations and follow-ups

- **No Anthropic key in this environment**: summaries, the LLM scorers and the shadow scorer were built and tested only against fixture servers through the real SDK; no real call was made. Before relying on them: set the key, run `make scoring` on a few items and `make eval SCORER=llm-sonnet SPLIT=all`, and check `/admin/costs`.
- **Laya's quality looks weak on rubric v1** (see Smoke run): most labels come out "yes", `listicle` is the most common type. The eval set holds only the 5 builder test entries. Building a real set (50–100 entries) and comparing Laya with the LLM scorer is the next step; the rubric questions may need rewording for Laya (yes/no labels as one choice question, shorter instructions).
- **Laya reads only the first ~870 tokens** of an article (its checkpoint window minus the question); about 45 % of articles were cut. Facts and sourcing late in an article are not seen.
- **Laya throughput is ~2 articles a minute** on 4 CPU threads, one request at a time. 1,000 new items a day need about 8 hours of Laya time. Options: `max_len` (5× faster at 256 tokens, reads less), fewer label questions per call, more cores, or the LLM scorer for some sources.
- **No refusal fallback** for the LLM scorer and summaries (server-side `fallbacks` need the beta Messages endpoint).
- **Voyage's free-tier limits** (3 requests, 10,000 tokens a minute) throttle embedding until a payment method is added; the gateway and job retries carry it through, slowly.
- **Feed fallback items are mostly teasers** (NYT, Al Jazeera, ZDF: 15–50 words); their signals say little. Product Hunt's feed entries (8–16 words) and hnrss.org's link-only entries still fail when the page is blocked.
- **Items ingested before phase 2 that failed** (403, no text) are not re-run through the feed fallback; their feed content wasn't stored in phase 1.
- **Clusters**: the threshold 0.92 is a guess; tune it with real pairs (see Smoke run).
- **Re-scoring on a rubric change** works per scorer (`scoring:backfill --scorer`), but nothing flags eval entries of an older rubric for review yet beyond the filter on `/admin/eval/entries`.
- **Design system nit**: `DailyBars` writes "in 1 days" for a single day (design system text, not changed here).
