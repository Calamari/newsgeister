# Scoring: signals, embeddings, clusters and summaries

Phase 2 enriches every article that passed dedup: language, signals (facts, hype, AI, type, labels) from the active decider, an embedding, a story cluster across sources and a one-line summary. Architecture: `docs/architecture.md` §5–§7, rubric: ADR 0004, Laya: ADR 0007.

## Run it locally

```shell
make start          # Postgres, MinIO, Mailpit and Laya (the first start builds Laya, see below)
make migrate
make worker         # ingest jobs (default queue)
make scoring        # enrichment and summary jobs (queues enrich, summaries)
make score-backfill # queue scoring for items from before phase 2 (SINCE=7d, SCORER=name)
```

Set in `.env`:

- `VOYAGE_API_KEY`: embeddings, required. Without it the app logs `AI provider disabled` at start and enrichment fails items with `enrichment: embedding: … provider disabled`. In the Claude Code cloud environment the network proxy injects the key: use `VOYAGE_API_KEY=proxy-injected`.
- `ANTHROPIC_API_KEY`: summaries and the LLM scorers (`llm-sonnet`, `llm-haiku`). Without it they are disabled with a log line at start; items become `ready` without a summary. `ANTHROPIC_BASE_URL` is ignored on purpose; the address is `ANTHROPIC_API_BASE`.
- `LAYA_URL` (default `http://127.0.0.1:8706`): the Laya container.

## What happens to an item

`extracted` (text stored, passed dedup) → `enriched` (signals stored) → `ready` (embedding and cluster stored). The summary is a separate job on the `summaries` queue; an item doesn't wait for it.

1. Language: detected from title and text with lingua-go (16 European languages); the feed's language stays when detection is unsure.
2. Signals: the active scorer (`SIGNALS_SCORER`, default `laya-multilingual`) answers the rubric's questions about title + text. The answer goes to `item_scores` (every scorer's results, with the raw answer) and to `item_enrichments` (the active scorer's values, which the app reads).
3. Shadow: `SIGNALS_SHADOW_SHARE` of the items (default 10 %, the same items every time) are also scored by `SIGNALS_SHADOW_SCORER` (default `llm-sonnet`) into `item_scores` only. A shadow failure doesn't stop the item. Without an Anthropic key the shadow is off.
4. Embedding: Voyage `voyage-4`, 1024 dimensions, stored in `item_enrichments.embedding`.
5. Cluster: the most similar item from another source within `CLUSTER_WINDOW` (48 h) with cosine similarity at least `CLUSTER_THRESHOLD` (0.92); the item joins its cluster. Copies within a source are the simhash dedup's job.
6. Source averages: `sources.avg_signals` over the source's last 20 scored items.

Each step stores its result, so a retried job skips the steps already done. The job retries for 6 hours (30 s, 2 min, 10 min, 30 min backoff); after that the item is `failed` with `enrichment: …`. Rate limits and server errors of a provider are retried by the gateway before that (`internal/ai/defaults.json`: timeout, retries, backoff, concurrency per provider).

## Rubric and mapping

`internal/ai/rubric` holds rubric `v1`: three five-level scores (facts density, facts sourcing, hype), two yes/no questions (AI likelihood, AI disclosed), the type (one of nine) and one yes/no question per label in the `labels` table. Values are mapped to 1–100 in one place: a level `l` of `k` becomes `1 + round(99·l/(k−1))` (Laya gives the expected level, so values between levels occur), a probability `p` becomes `1 + round(99·p)`; `ai_disclosed` and labels are yes at `p ≥ 0.5`. Changing questions, levels or mapping needs a new rubric version.

The route is `review` when the scorer wasn't sure of a non-label answer (Laya: abstained or below `min_confidence` 0.5; LLM: confidence below 0.5). Those items show up in the eval's low-confidence list.

## Configuration

`internal/ai/defaults.json` holds tasks, scorers, provider limits and prices. To change them, write a JSON file with only the entries to replace and set `AI_CONFIG_FILE` to its path, e.g.

```json
{ "scorers": { "laya-multilingual": { "provider": "laya", "model": "multilingual", "params": { "min_confidence": 0.5, "max_chars": 12000, "max_len": 512 } } } }
```

`max_len` caps the tokens Laya reads per question; every question reads the text again, so time grows with it (benchmarks in the phase 2 result). Environment overrides: `SIGNALS_SCORER`, `SIGNALS_SHADOW_SCORER`, `SIGNALS_SHADOW_SHARE`, `SUMMARY_MODEL`, `EMBEDDING_MODEL`. A scorer named `laya-<checkpoint>` works without a config entry (e.g. `laya-english` for another Laya checkpoint, which the container must load: `LAYA_ENGINE`).

Prices are per million tokens. A model without a price gets cost `null` in `ai_calls`, never a guess.

## The Laya container

`docker-compose.yml` builds Laya v0.6.0 from the upstream repository at a pinned commit (CPU torch) and loads the checkpoint named by `LAYA_ENGINE` (default `multilingual`) before it reports healthy.

- First start: the image build downloads about 1 GB (Python, CPU torch) and takes a few minutes; the image is about 3.1 GB. The container then downloads the checkpoint (about 680 MB) into the `laya_models` volume. After that, set `LAYA_HF_OFFLINE=1` so restarts don't contact Hugging Face.
- `make laya` builds (if needed) and starts only Laya; `docker compose logs -f laya` shows its log.
- Laya answers one request at a time on CPU: about 20–30 s per article with the 22 questions of rubric v1 on 4 threads (`LAYA_THREADS`), so about 2–3 articles a minute. The gateway sends one Laya request at a time per process; run one `make scoring`.

## Costs

Every model call, including failed attempts, is a row in `ai_calls` (task, provider, model, tokens, cost, latency, item, error). `/admin/costs` shows them per day, task and model.
