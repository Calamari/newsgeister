# NewsGeister – Architecture

Status: draft, 2026-12-10. Decisions are recorded as ADRs in [`docs/adr/`](adr/). Open questions are at the end.

## 1. What we are building

A news aggregator with a social layer. Users follow sources (RSS/Atom feeds or plain web pages), get a ranked **Stream**, see per-article **signals** (Facts, Hype, AI on 1–100), an AI summary ("what") and a reason ("why"). Users vote, talk to an **Agent** that turns complaints into switchable **rules**, and see what their **friends** read. Free accounts are public and later carry ads; the paid "Private" plan hides the feed, removes ads and unlocks extras (layouts, Morning PDF).

UI concepts: [`docs/designs/`](designs/) (stream, sources, add a source, friends, stats, agent, settings).

## 2. The one principle that keeps it affordable

**Expensive work happens once per article. Work per user must be (almost) free.**

| Once per article (models allowed) | Per user × article (no model calls by default) |
|---|---|
| fetch, extract main content, dedup | candidate selection: items from the user's sources |
| signals: facts, hype, AI (+ confidence) | hard filters: thresholds from Settings, rules from Agent |
| type + labels (opinion, press_release, funding_announcement, listicle, topics…) | score: embedding similarity, label/topic weights, source affinity, friends |
| "what" summary (cached per language) | "Why?" text built from the score's features |
| embedding vector | tile size = score bucket |

A model call per (user, article) grows with users × articles and is not allowed in the hot path. The only exception: a cheap decision call for *borderline* items against a user's free-text topic, rate-limited and cached (ADR 0003).

Agent rules that name a *semantic category* ("turn down funding announcements") are normalised to a **global label**. The label is classified once per article, so cost grows with the number of distinct labels, not with users.

## 3. Components

```
                    ┌──────────────────────── cmd/web (Laravel Go) ───────────────────────┐
  Browser ─────────▶│ routing, Inertia + React pages, auth, social login, policies,         │
  (Inertia/React)   │ Stream, Sources, Friends, Stats, Agent chat, Settings, /@handle       │
                    │ Stripe webhooks, Reverb broadcasting (live stream updates)            │
                    └───────────────┬──────────────────────────────────────────────────────┘
                                    │  (shared internal/ packages, one Go module)
              ┌─────────────────────┴─────────────────────┐
              │          PostgreSQL 17 + pgvector          │◀──── jobs table (Laravel Go database queue)
              └─────────────────────┬─────────────────────┘
                                    │
  ┌─────────────── cmd/fetcher (n instances, any host/IP) ───────────────┐   ┌──── cmd/worker ───────────────────┐
  │ due-source loop (SELECT … FOR UPDATE SKIP LOCKED on next_fetch_at)   │   │ extract → dedup → enrich → ready │
  │ RSS/Atom (gofeed), page watching (list extraction), ETag/304,        │──▶│ enrich = Decider (signals, labels)│
  │ per-domain rate limit, robots.txt, backoff, health status            │   │        + LLM (summary)            │
  └──────────────────────────────────────────────────────────────────────┘   │        + embedding                │
                                                                             │ rule backfills, digests, PDFs,    │
                    Object storage (S3-compatible)                           │ stats rollups                     │
                    raw HTML (short retention), images, PDFs ◀───────────────┴───────────────────────────────────┘

  External: model providers (LLM, Jev, embeddings) via internal/ai gateway · Stripe · email provider
```

One Go module, three binaries (ADR 0001). The fetcher is its own binary from day one so it can later run on other machines/IPs without a rewrite.

### 3.1 Package layout

```
cmd/
  web/        Laravel Go app (HTTP, Inertia pages, auth, broadcasting)
  worker/     queue consumers + workflows
  fetcher/    crawler loop
internal/
  domain/     pure Go: Source, Item, Signals, Label, Rule, User, Connection, Plan … (no framework imports)
  ingest/     discovery, fetching, extraction, dedup
  ai/         gateway: model registry from config, prompt/rubric versions, cost logging, retries
    decide/   Decider interface + jev and llm implementations
  rank/       feature extraction, scoring, "why" reasons
  rules/      rule DSL: parse, validate, evaluate, simulate ("would have hidden 9 of 212")
  policy/     visibility: who may see whose sources, reads, likes, comments
  store/      Postgres repositories (adapters; domain defines the interfaces)
app/          Laravel Go glue: handlers, jobs, workflows, policies calling internal/policy
resources/js/ React + TypeScript + Tailwind (Inertia pages)
evals/        hand-labelled articles + runner comparing scorers
```

Rule: `internal/domain`, `rank`, `rules`, `policy`, `ai`, `ingest` must not import Laravel Go. Only `cmd/` and `app/` do. (ADR 0001)

## 4. Ingest pipeline

```
source due ─▶ fetch ─▶ new entries ─▶ fetch article ─▶ extract main content ─▶ dedup/cluster ─▶ enrich ─▶ ready
                 │                                                                            │
                 └─ health: ok | failing | layout_changed | paused                            └─ Decider: signals + type + labels
                                                                                                  LLM: summary (default language)
                                                                                                  embedding
```

- **Item state machine** on `items.state`: `discovered → fetched → extracted → enriched → ready` (plus `failed`, `duplicate`). Each step is an idempotent job keyed by item id; a crash simply re-runs the step.
- **Feeds**: `gofeed`; respect ETag/Last-Modified; interval adapts to how often a source publishes (bounded, e.g. 10 min – 6 h).
- **Web pages without a feed**: a per-source *extraction config* (list selector, link pattern). When the list extraction breaks, the source goes to `layout_changed`; a repair workflow asks an LLM to propose a new config from the current HTML, validates it against recent known items and applies it automatically or flags it for review.
- **Main content**: readability-style extraction (`go-shiori/go-readability`), stored as cleaned text + minimal HTML (ADR 0005).
- **Dedup**: simhash on the text for near-identical copies; embedding distance for "same story, other outlet" → `story_clusters`. The stream shows one item per cluster, preferring a source the user follows.
- **Enrichment**: one Decider call returns signals + type + labels; one LLM call writes the summary; one embedding call. Each stores `model` and `rubric_version`, so we can re-score and compare.
- **Summaries in other languages** are generated lazily on first request per (item, language) and cached.

### 4.1 Adding a source (workflow)

The "Add a source" screen is a durable workflow: discover options (feed autodiscovery, section feeds, page watching) → fetch a few latest items → score them → show "already scored" previews → user confirms → activate. A source already known to the catalogue is shared, not duplicated: `sources` is global, `subscriptions` is per user.

## 5. Signals (ADR 0004)

| Signal | Meaning | Stored |
|---|---|---|
| **Facts** | Does the article back up what it says? Factual density (numbers, dates, names, quotes) and sourcing (links, attributions, primary sources). Not a truth check. | `facts_density`, `facts_sourcing`, shown as one number, + confidence |
| **Hype** | Marketing tone of the article's *own voice* (superlatives, sales pitch, no downsides). An article criticising hype scores low. | `hype` + confidence |
| **AI** | Likelihood the text was written by AI. | `ai_likelihood` + confidence + `ai_disclosed` |
| **Type / labels** | `report`, `opinion`, `announcement`, `press_release`, `listicle`, `sponsored`, `funding_announcement`, topics… | `type`, `labels text[]` |

AI detection is unreliable on single articles. Below a confidence threshold the UI shows "AI ?" instead of a number, and source-level averages (over the last 20 items) carry more weight than single scores. "Amount of AI" (per paragraph) is deferred.

## 6. Decision layer (ADR 0003)

| Job | Tool | Called |
|---|---|---|
| Summary ("what", per language) | LLM, model from config | once per item (+ per extra language) |
| Signals, type, labels | `Decider` – Jev, with an LLM-with-structured-output implementation as comparison/fallback | once per item; once per item per new global label (backfill 7 days) |
| Agent chat → rule proposals | LLM with tool calling, output = rule DSL JSON | per chat turn |
| Personal ranking | own code in `internal/rank` – no API call | per user × candidate, at read time |
| Borderline free-text topics | `Decider` | only for items in the uncertain score band, cached per (user topic, item) |

```go
type Decider interface {
    Decide(ctx context.Context, state string, questions []Question) ([]Answer, error) // Answer{Value, Confidence}
}
```

Model choice is configuration. The `evals/` set (≈300 hand-labelled German and English articles, including hard cases like critical articles about hype, verbatim press releases, human-written listicles) decides which implementation and model is used per task, on accuracy and cost.

### 6.1 Ranking

Ranking at read time ("fan-out on read"): candidates are items from the user's subscriptions in the last N days (a few hundred rows), one SQL query, scored in Go.

```
score = w1·cos(item.embedding, user.taste_vector)
      + w2·Σ label/topic weights
      + w3·source_affinity
      + w4·friend_signal
      − penalties(hype above threshold, …)
```

- v0: hand-tuned weights. v1: learn weights (logistic regression / gradient boosting) from votes and opens, a global model with per-user adjustment once a user has enough votes.
- `user.taste_vector`: decayed average of liked item embeddings minus disliked ones.
- Hard filters (Settings thresholds, active rules) run before scoring.
- "Why?" = the top contributing features, rendered from templates ("your topic 'transit', two friends read this source").
- Precomputing feeds per user can wait until read-time ranking is too slow.

### 6.2 Rules (Agent)

The Agent never filters directly. It proposes rules in a small DSL; the user applies them; `internal/rules` evaluates them deterministically.

```json
{ "id": "r_42", "name": "Turn down funding announcements", "enabled": true,
  "when":   { "all": [ { "label": "funding_announcement" } ] },
  "scope":  { "sources": "any" },
  "action": { "type": "downrank", "factor": 0.3 } }
```

Actions: `hide`, `downrank`, `boost`, `always_show`. Conditions: signal comparisons, labels, type, source, topic. Simulation ("would have hidden 9 of 212 in the last 7 days") runs the rule over stored items. A rule naming a label that doesn't exist yet creates a global label and triggers a backfill classification.

## 7. Social graph and privacy (ADR 0006)

- Friendship is **mutual**: request → accept. Stored as directed edges in `connections(from, to, status)`; friends = both edges `accepted`. A later one-way **follow** is a `kind` column, no migration of existing data.
- **Block** hides a user everywhere.
- All cross-user reads go through `internal/policy`. No handler reads another user's subscriptions, reads, likes or comments directly. Side paths ("Read by @mara" on catalogue cards, counts) go through the same policy.
- Free plan: profile public (sources, reads, likes). Private plan: hidden; friends see what the user actively shares (see open questions for the exact matrix).
- Reading behaviour can reveal political, religious or health views (GDPR Art. 9). Public visibility needs explicit, informed consent at signup and an easy switch.

## 8. Data model (first cut)

```
users(id, handle, display_name, email, plan, locale, timezone, settings jsonb, taste_vector vector, …)
connections(from_user_id, to_user_id, kind, status, created_at, accepted_at)
sources(id, kind[rss|atom|page], url, site_url, title, language, extraction_config jsonb,
        health, next_fetch_at, fetch_interval, etag, last_modified, avg_signals jsonb, …)
subscriptions(user_id, source_id, mode[all|filter|strong_only], topics text[], public bool, paused bool)
items(id, source_id, url, canonical_url, title, author, published_at, image_url, language,
      state, simhash, cluster_id, reading_minutes, …)
item_contents(item_id, text, html, extracted_at, extractor_version)          -- large, separate table
item_enrichments(item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences jsonb,
                 type, labels text[], embedding vector, model, rubric_version, created_at)
item_summaries(item_id, language, what, model, created_at)
labels(id, key, description, created_by_rule_id)
rules(id, user_id, name, dsl jsonb, enabled, created_at)
votes(user_id, item_id, value, reason, created_at)
saves(user_id, item_id, created_at)
recommendations(id, from_user_id, item_id, note, created_at) + recommendation_recipients
comments(id, recommendation_id, user_id, body, created_at)
events(user_id, item_id, kind[impression|open|vote|save|share], at, meta) -- partitioned by month
stats_daily(user_id, day, …)                                               -- rollups for Stats page
ai_calls(id, task, model, input_tokens, output_tokens, cost, latency_ms, item_id, at)
```

`events` is partitioned from day one (impressions grow fastest). `items` and `item_contents` can be partitioned by month later; the schema doesn't block it.

## 9. Infrastructure

- **PostgreSQL** with `pgvector`. Also hosts the job queue (Laravel Go database driver) so enqueueing happens in the same transaction as the data change.
- **Object storage** (S3-compatible): raw HTML (short retention, e.g. 30 days, for re-extraction), images, PDFs.
- **Redis**: optional, later, for cache and broadcasting fan-out.
- **Hosting**: any Linux server or Laravel Cloud. Fetchers are stateless and can run anywhere that reaches Postgres (or later an internal API).
- **Observability**: structured logs, error tracking, `ai_calls` cost dashboard per task and model, source health dashboard.
- **Billing**: `stripe-go`, Stripe Checkout + customer portal, webhooks set `users.plan`.
- **Email**: Laravel Go notifications for digest and invites.
- **PDF**: Typst or headless Chromium in a worker.

## 10. Scale

Unknown, so: build for one Postgres server, one web process, a few workers and one fetcher; keep these paths open:

| Pressure | Next step |
|---|---|
| many sources | more fetcher instances (SKIP LOCKED already supports it), different IPs |
| enrichment backlog | more workers; batch Decider questions per call |
| slow stream queries | partition items by month, precompute candidate lists, cache |
| events volume | partitions + rollups, later move raw events to columnar storage |
| model cost | the `ai_calls` table shows which task to switch to a cheaper model |

## 11. Open questions

1. **Showing stored content**: we store main content to score, dedup, search and re-score. Showing full text in the app or the Morning PDF is redistribution and needs a legal check (German/EU press publishers' right, copyright). Until then: show summary + excerpt + link out. Options: full text only for sources that permit it, or the PDF contains summaries + links.
2. **Visibility matrix** for private-plan users toward friends (sources? reads? activity?), whether "Read by @x" shows to strangers, and who sees comments on recommendations.
3. **Invites**: does signing up via an invite link make you friends automatically?
4. **Friend limit**: a cap keeps "What friends read today" cheap.
5. **Follow** concept: if it comes, what does a follower see compared to a friend?
6. **Jev**: confirm pricing, data retention, hosting region and terms on TypeSafe's own docs (jevai.net describes itself as an unofficial community site; Jev is in early access).
7. **Laravel Go maturity**: version and stability; mitigated by keeping domain logic framework-free.
8. **Ads**: own slots or a network (consent/tracking implications).
9. **Paywalled sources**: skip, teaser only, or user's own subscription?
