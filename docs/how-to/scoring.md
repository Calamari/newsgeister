# Scoring: signals, embeddings, clusters and summaries

Phase 2 enriches every article that passed dedup: language, signals (facts, hype, AI, type, labels) from the active scorer, an embedding, a story cluster across sources and a one-line summary. Architecture: `docs/architecture.md` §5–§7, rubric: ADR 0004, Laya: ADR 0007.

## Run it locally

```shell
make start          # Postgres, MinIO, Mailpit
make laya           # the Laya decision server (the first start builds it, see below)
make migrate
make worker         # ingest jobs (default queue)
make scoring        # two workers: enrich, and summaries + shadow
make score-backfill # queue scoring for items from before phase 2 (SINCE=7d, SCORER=name)
```

`make scoring` needs Laya whenever Laya scores: as the active scorer without an Anthropic key, and as shadow and fallback with one. Without Laya the jobs retry (see below) until it is up.

Set in `.env`:

- `VOYAGE_API_KEY`: embeddings, required. Without it the app logs `AI provider disabled` at start and items wait in `enriched` until a key is set. In the Claude Code cloud environment the network proxy injects the key: use `VOYAGE_API_KEY=proxy-injected`.
- `NEWSGEISTER_ANTHROPIC_API_KEY` or `ANTHROPIC_API_KEY` (the first that is set wins): summaries, the LLM scorers (`llm-sonnet`, `llm-haiku`), the labeller and the agent. It also decides the active scorer (next section). Without it, items become `ready` without a summary. Some environments hide `ANTHROPIC_API_KEY` from the processes they start; `NEWSGEISTER_ANTHROPIC_API_KEY` gets through there. `ANTHROPIC_BASE_URL` is ignored on purpose; the address is `ANTHROPIC_API_BASE`.
- The LLM scorer's answers to the rubric's fifteen labels are also its labels: the labeller asks each story only the other active labels, in its own job on the `labels` queue (`docs/how-to/agent.md`, Labels).
- `LAYA_URL` (default `http://127.0.0.1:8706`): the Laya container.

## Which scorer scores

`SIGNALS_SCORER` and `SIGNALS_SHADOW_SCORER` default to `auto`:

| Anthropic key | Active scorer | Shadow (10 % of items) | Fallback |
| --- | --- | --- | --- |
| set | `llm-sonnet` | `laya-multilingual` | `laya-multilingual` |
| not set | `laya-multilingual` | none | none |

A scorer name instead of `auto` wins (`SIGNALS_SHADOW_SCORER=none` turns the shadow off). An LLM scorer named without a key doesn't stop the app: it logs `The signals scorer is disabled` at start and items wait in `extracted` until the key is set. Nothing is made up in its place.

When the LLM gives no usable answer (it refuses, or its answer is cut off or malformed twice), the item is scored by the fallback (`tasks.signals.fallback` in `internal/ai/defaults.json`). Without a fallback the item becomes `ready` without signals and is routed to `review`. Either way the failure is stored in `item_scores.error` and the call in `ai_calls`.

The same happens when the API doesn't know the scorer's model (HTTP 404 or the error type `not_found_error`, for example a typo in the config or a retired model). That answer is not retried, and the item is scored by the fallback (Laya) instead of failing. The scorer's row in `item_scores` gets route `review`, and its error says "the model is unavailable". `/admin` warns "The configured scoring model is unavailable" while such answers came in the last hour, and `monitor:check` emails the warning (`docs/how-to/admin.md`). Such a stored failure doesn't count as a score, unlike a refusal. After you fix the model, `make score-backfill` scores these items again with the LLM, and a retried job asks the model again.

A summary job whose model the API doesn't know (`SUMMARY_MODEL` or the config) fails once, without retries, and the item stays without a summary. `/admin` warns "The configured summary model is unavailable". After you fix the model, use "Retry all" on the `summaries` queue in `/admin/jobs`.

## What happens to an item

`extracted` (text stored, passed dedup) → `enriched` (signals stored) → `ready` (embedding and cluster stored). The summary and the shadow score are separate jobs; an item doesn't wait for them.

1. Language: detected from title and text with lingua-go (16 European languages); the feed's language stays when detection is unsure.
2. Signals: the active scorer answers the rubric's questions about title + text. The answer goes to `item_scores` (every scorer's results, with the raw answer and whether the scorer read only part of the text) and to `item_enrichments` (the active scorer's values, which the app reads).
3. Embedding: Voyage `voyage-4`, 1024 dimensions, of the first 24,000 characters, stored in `item_enrichments.embedding`.
4. Cluster: the most similar item from another source within `CLUSTER_WINDOW` (48 h) with cosine similarity at least `CLUSTER_THRESHOLD` (0.85); the item joins its cluster. The lookup compares every embedded item of other sources in the window exactly (no approximate index). Copies within a source are the simhash dedup's job.
5. Source averages: `sources.avg_signals` over the source's last 20 items with signals.
6. Follow-up jobs: the summary (`summaries` queue; one short sentence, or two, see Summaries below) and, for `SIGNALS_SHADOW_SHARE` of the items (default 10 %, the same items every time), the shadow score (`shadow` queue, `item_scores` only). A failing shadow never fails the item.

Each step stores its result, so a retried job skips the steps already done and repeats only the cheap writes (making a stored score the item's signals, clustering an item that isn't ready yet). One job works on an item at a time (a cache lock per item); a duplicate job is dropped.

Rate limits and server errors are retried by the gateway first (`internal/ai/defaults.json`: timeout, retries, backoff, concurrency per provider). The job then retries for up to 6 hours (waits of 1, 5, 15 and 30 minutes, then hourly), so items survive a Laya restart. After that the item is `failed` with `failed_step = enrichment` and `error = enrichment: …`.

A disabled provider (no key) doesn't fail items: they wait, and the sweeper (`ITEM_ENRICH_SWEEP_AFTER`, 6 h) or the backfill queues them again once the key is set.

## Summaries

The prompt asks for one short sentence, or two when one can't hold the main fact, at most 200 characters (`ai.SummaryTarget`). It also asks the model not to refer to the article ("Der Artikel …"). The model doesn't always keep to the length, so an answer longer than 280 characters (`ai.SummaryMaxLength`) is cut after its last whole sentence that fits (`ai.CapSummary`). When the first sentence alone is too long, or the only stop is within its first words (an abbreviation such as "Nr. 5"), it is cut at a word and ends with "…". Translations of a summary get the same cap.

## Recovering items

```shell
make score-backfill                       # items without the active scorer's score or an embedding
make score-backfill FAILED=1 SINCE=7d     # items whose enrichment failed after all retries (scoring:backfill --failed --since=7d)
make score-backfill ITEM=1203,1207        # these failed items only (scoring:backfill --item=1203 --item=1207)
make worker                               # the default queue (fetch, extract) and the rest
make scoring
```

`--failed` puts those items back to `extracted` and queues them; they keep what was already stored.

`--item=<id>` (repeatable, or ids separated by commas) runs each named failed item again from the step it failed at, and says per item what it did:

- **Failed enrichment** (`failed_step = enrichment`): back to `extracted`, `items.enrich` on the `enrich` queue. `Item 1203: queued for enrichment again (enrich queue).`
- **Failed before enrichment** (fetch, extract or dedup; `failed_step` is empty): back to `extracted` when its text is stored, `fetched` when its raw HTML is (it is read again, or fetched again once pruned), else `discovered`; `items.process` on the `default` queue. That is one more polite request to the publisher; a 403 or a robots.txt refusal fails it again. `Item 1207: queued to be fetched and extracted again (default queue). It had failed with: HTTP 403 Forbidden`
- `Item 9: not found.`, `Item 12: not failed (it is ready); nothing to run again.`, and for a step it doesn't know `Item 14: failed at "…", which can't be run again here.` The command then exits with an error after trying the others.

`--item` can't be combined with `--failed` or `--scorer`. The admin's **Run again** on `/admin/sources/{id}` uses the same function (`jobs.RunFailedItemAgain`, `docs/how-to/admin.md`), and so does **Retry** of a failed `items.enrich` or `items.process` job in `/admin/jobs`.

## Rubric and mapping

`internal/ai/rubric` holds rubric `v1`: three five-level scores (facts density, facts sourcing, hype), two yes/no questions (AI likelihood, AI disclosed), the type (one of nine) and one yes/no question per label in the `labels` table: 21 questions with the 15 seeded labels. Values are mapped to 1–100 in one place: a level `l` of `k` becomes `1 + round(99·l/(k−1))` (Laya gives the expected level, so values between levels occur), a probability `p` becomes `1 + round(99·p)`; `ai_disclosed` and labels are yes at `p ≥ 0.5`. Changing questions, levels or mapping needs a new rubric version.

The route is `review` when the scorer wasn't sure of a non-label answer (Laya: abstained or below `min_confidence` 0.5; LLM: confidence below 0.5), or gave no usable answer. Those items show up in the eval's low-confidence list.

## Configuration

`internal/ai/defaults.json` holds tasks, scorers, provider limits and prices. To change them, write a JSON file with only the entries to replace and set `AI_CONFIG_FILE` to its path, e.g.

```json
{ "scorers": { "laya-multilingual": { "provider": "laya", "model": "multilingual", "params": { "min_confidence": 0.5, "max_chars": 12000, "max_len": 512 } } } }
```

`max_len` caps the tokens Laya reads per question; every question reads the text again, so time grows with it (benchmarks in the phase 2 result). Environment overrides: `SIGNALS_SCORER`, `SIGNALS_SHADOW_SCORER`, `SIGNALS_SHADOW_SHARE`, `SUMMARY_MODEL`, `EMBEDDING_MODEL`, `CLUSTER_THRESHOLD`, `CLUSTER_WINDOW`. A scorer named `laya-<checkpoint>` works without a config entry (e.g. `laya-english` for another Laya checkpoint, which the container must load: `LAYA_ENGINE`).

The models think before they answer, and thinking counts against `max_tokens`: the summary has 1,500 and the LLM scorer 8,000. An answer cut off at the limit is an error that names it (`raise the task's max_tokens`).

Prices are per million tokens. A model without a price gets cost `null` in `ai_calls`, never a guess; a failed attempt has no tokens and no cost.

## The Laya container

`docker-compose.yml` builds Laya v0.6.0 from the upstream repository at a pinned commit (CPU torch) and loads the checkpoint named by `LAYA_ENGINE` (default `multilingual`) before it reports healthy. It is in the compose profile `laya`, so `make start`, the tests and CI don't build or start it; `make laya` does.

- First start: the image build downloads about 1 GB (Python, CPU torch) and takes a few minutes; the image is about 3.1 GB. The container then downloads the checkpoint (about 680 MB) into the `laya_models` volume. After that, set `LAYA_HF_OFFLINE=1` so restarts don't contact Hugging Face.
- `docker compose logs -f laya` shows its log; `make stop` stops it with the other containers.
- Laya answers one request at a time on CPU: about 20–30 s per article with the 21 questions of rubric v1 on 4 threads (`LAYA_THREADS`), so about 2–3 articles a minute. The gateway sends one Laya request at a time per process; run one `make scoring`.

## Costs

Every model call, including failed attempts, is a row in `ai_calls` (task, provider, model, tokens, cost, latency, item, error). `/admin/costs` shows them per day, task and model. A row says "no price", and the headline "some calls have no price", only when calls used tokens of a model without a price. Failed calls without tokens, such as a 404 for a model the API doesn't know, cost nothing and show $0.
