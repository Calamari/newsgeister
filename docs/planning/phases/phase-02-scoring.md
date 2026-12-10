# Phase 2 – Scoring and eval (spec)

Goal: every article gets signals (facts, hype, AI), a type, labels, a "what" summary and an embedding. The admin can build the eval set from production articles and compare scorers on it.

Read first: `AGENTS.md`, `docs/architecture.md` §3, §5, §6, §7 (incl. §7.1 eval set), §9, ADR 0003, 0004, 0007, the phase 1 result `docs/planning/results/phase-01-ingest.md`, and the design system README for all UI. Use the Laravel Go skills and installed framework docs; for the Anthropic API use the `claude-api` skill (don't answer from memory).

## Scope

### 1. Model gateway `internal/ai` (framework-free)
- Task registry from config (env + a small config file): task → provider + model + params. Tasks: `signals`, `summary`, `embedding`, plus `signals_shadow`.
- Every call logs to `ai_calls` (task, provider, model, input/output tokens, cost, latency, item_id, error). Cost per model from a price table in config; unknown price → cost null, never guessed.
- Timeouts, retries with backoff on 429/5xx, a per-provider concurrency limit.
- Providers:
  - **Anthropic** (official Go SDK). Key from `ANTHROPIC_API_KEY`. The base URL comes from our own setting `ANTHROPIC_API_BASE` (default `https://api.anthropic.com`); do **not** let the SDK pick up `ANTHROPIC_BASE_URL`, which the sandbox sets for its own use. Defaults: `claude-haiku-5-5` for summaries, `claude-sonnet-5-5` for the LLM decider. If no key is set, Anthropic tasks are disabled with a clear log line and items continue without summary; never substitute fake output outside tests.
  - **Voyage AI** embeddings. In this cloud environment the key is injected by the network proxy, so code reads `VOYAGE_API_KEY` and dev uses the placeholder `proxy-injected` (document this in troubleshooting). Pick the current general multilingual model from Voyage's docs (`voyage-3.5` is accepted by the API); fix the vector dimension in a migration and add an HNSW index (cosine).
  - **Laya** (ADR 0007): see 2.
  - **Fake** providers for tests only.

### 2. Laya decision model
- Docker Compose service `laya`, built from the upstream repository (github.com/NandhaKishorM/laya) at a pinned tag/commit (v0.6.0), CPU torch, `laya[serve]`, weights for the chosen engine cached in a named volume (or baked in), healthcheck on `GET /health`, host port configurable (default 8706). Read the upstream README and `docs/docker.md` for the exact server API before writing the client; don't guess request/response shapes.
- `internal/ai/decide`: `Decider` interface (architecture §7) with implementations `laya` (HTTP client to the container) and `llm` (Anthropic with structured output / tool use). Answers carry value + confidence; Laya's `route`, `prediction_set` and `abstain` are kept.
- Start with the classic **multilingual** checkpoint (German + English). Make the engine/checkpoint configurable so the eval can compare it with the LLM-reader engine later.
- `make laya` builds/starts it; `make start` includes it (document first-start download size and time).
  - *Changed after the phase 2 review (coordinator): Laya is in a compose profile; `make start` no longer builds or starts it, `make laya` does, and `make scoring` needs it. Tests and CI don't.*

### 3. Rubric v1 (ADR 0004)
- Questions per article, versioned as `rubric_version = "v1"` in code (`internal/ai/rubric`):
  - `facts_density` (score), `facts_sourcing` (score), `hype` (score, the article's own voice; critical reporting about hype is low), `ai_likelihood` (yes/no probability), `ai_disclosed` (yes/no), `type` (choice: report, opinion, announcement, press_release, listicle, sponsored, review, interview, other), `labels` (yes/no per label from the `labels` table; seed with: funding_announcement, product_announcement, listicle, opinion, press_release, sponsored, politics, local, technology, science, economy, culture, sports, health, climate).
- Map ordinal scores and probabilities to 1–100 consistently in one place. Store the raw answer (probabilities, sets, route) as JSON next to the mapped numbers.
- Input: title + extracted text, trimmed to the model's limit (log when trimmed).

### 4. Pipeline
- New states: `extracted → enriched → ready`. Enrichment job after extraction: language detection (use a maintained package, e.g. lingua-go), signals (active decider), embedding, story clustering (cosine similarity ≥ configurable threshold, default 0.92, within 48 h, across sources → `cluster_id`). Summary is a separate job: an item is `ready` once signals + embedding exist; the summary fills in when available.
- Summary ("what", one or two sentences, plain, in the article's language, per the design system's voice rules) stored in `item_summaries` per language. Other languages are generated on request later (phase 3); provide the function now.
- Scores table: `item_scores(item_id, scorer, rubric_version, …mapped values…, raw jsonb, created_at)` holds every scorer's result; `item_enrichments` keeps the active scorer's values (or becomes a view over it — your choice, documented).
- **Shadow scorer**: a configurable share of items (default 10 %) is also scored by the second decider into `item_scores`.
- Backfill command `scoring:backfill [--since=7d] [--scorer=…]` for items ingested before this phase. `make scoring` runs the worker with the enrichment queues; `make score-backfill` runs the backfill.
- Source averages (`sources.avg_signals`) over the last 20 enriched items, updated after enrichment.

### 5. Eval set (architecture §7.1)
- Tables `eval_entries`, `eval_runs`, `eval_results` per architecture §9 (adjust as needed; keep the doc in sync).
- **Admin curation UI** (design system, under `/admin/eval`), Basic auth as in phase 1:
  - candidate lists: random daily sample (scheduled job picks N per day, default 10), low confidence / Laya `route = review`, shadow disagreement (largest differences), manual search by title/source.
  - article view: title, source, link, extracted text, the active scorer's values and the shadow's (hidden in **blind mode**, on by default, revealed after saving).
  - edit form for all rubric fields + note; saving creates an eval entry with content snapshot, rubric version, origin, random dev/test split (70/30).
  - list of eval entries with filters (split, origin, rubric version), edit and delete.
- **Runner** `cmd/eval` / `eval:run --task signals --scorer <name> --split dev|test`: scores all entries with that scorer, stores run + per-entry results; metrics: MAE and share within ±10 per score, accuracy for type, precision/recall/F1 per label, total cost, p50/p95 latency. Admin page `/admin/eval/runs` lists runs and compares two side by side.
- **Cost page** `/admin/costs`: ai_calls per day, task and model (tokens, cost, calls, errors, p95 latency).

### 6. Phase 1 follow-ups to include
- **Feed content fallback**: when the article page can't be fetched (403, robots disallow) or extraction finds no article text, use the feed entry's own content (`content:encoded` / description) if it has enough words; record `content_origin = page | feed`. This keeps sources like the owner's NYT feed and short blog posts usable.
- **Seeds**: add hnrss.org's front-page feed (`https://hnrss.org/frontpage`) as a suggested source next to the owner's Hacker News digest feed (decision in the phase 1 result).
- **No-text items**: items without article text and without usable feed content should not count as ingest failures in the admin view (state `skipped` with the reason, or a distinct failure kind) — your choice, documented.
- Anything the phase 1 review left open that the coordinator lists in the phase 1 result file under "Carried into phase 2".

## Tests
- Unit tests for the gateway (retries, cost logging, disabled provider), rubric mapping, Laya client against a recorded fixture server, LLM decider with a fake transport, clustering, eval metrics.
- Feature tests: enrichment pipeline with fake providers end to end; curation flow (save entry, blind mode); runner on a small fixture set; admin pages behind auth.
- No test calls real providers. A manual smoke run does.

## Done when
- `make lint`, `make test`, frontend build pass; CI green.
- Smoke run on real data: Laya container up; at least 200 real items enriched (signals + embedding + clusters; summaries only if `ANTHROPIC_API_KEY` is set). Report: Laya latency per item on CPU (p50/p95), throughput, Voyage latency and cost, distribution of the signals, a sample of 10 items with their scores for a sanity check, clusters found.
- The eval tooling works end to end with at least 5 entries the builder creates as a test (marked `origin = manual`, note "builder test entry", deletable), and one runner run per available scorer on them.
- `docs/how-to/scoring.md` and `docs/how-to/eval.md` written; troubleshooting updated.
