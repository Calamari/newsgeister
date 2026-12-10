# NewsGeister – Architecture

Status: draft, 2026-12-10. Decisions are recorded as ADRs in [`docs/adr/`](adr/). Open questions are at the end.

## 1. What we are building

A news aggregator with a social layer. Users follow sources (RSS/Atom feeds or plain web pages), get a ranked **Stream**, see per-article **signals** (Facts, Hype, AI on 1–100), an AI summary ("what") and a reason ("why"). Users vote, talk to an **Agent** that turns complaints into switchable **rules**, and **recommend** articles to friends. Reading behaviour is always private; only explicit recommendations are public, on a per-user page ("what @xyz recommends"). Users appear only by pseudonymous handle, never by email. Free accounts later carry ads; the paid plan removes ads and adds the combined "what all your friends recommend" feed and extras (layouts, Morning PDF).

UI concepts: [`docs/designs/`](designs/) (stream, sources, add a source, friends, stats, agent, settings).

## 2. The one principle that keeps it affordable

**Expensive work happens once per article. Work per user must be (almost) free.**

| Once per article (models allowed) | Per user × article (no model calls by default) |
|---|---|
| fetch, extract main content, dedup | candidate selection: items from the user's sources |
| signals: facts, hype, AI (+ confidence) | hard filters: thresholds from Settings, rules from Agent |
| type + labels (opinion, press_release, funding_announcement, listicle, topics…) | score: embedding similarity, label/topic weights, source affinity |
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
  eval/       eval runner (CLI)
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
internal/evals/ eval set storage + runner comparing scorers (curation UI lives in app/, admin only)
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

Model choice is configuration. An eval set decides which implementation and model is used per task, on accuracy and cost.

### 6.0 Eval set, built live

The eval set is not labelled up front. It grows from production: the scorer runs on real articles, and an admin picks articles, corrects their scores and labels, and adds them to the set.

**Curation UI** (admin only, in `cmd/web`): a list of scored articles with filters, an article view with the extracted text, and an edit form for facts (density, sourcing), hype, AI, type and labels, plus a note.

**Where candidates come from** (to avoid only picking interesting cases):
- a random daily sample (a few articles), so the set reflects normal traffic
- low confidence from the scorer
- disagreement: a second scorer runs in shadow mode on a small share of articles; large differences become candidates
- user feedback: "The score seems wrong" in the Agent and 👎 with a reason
- hard cases noticed by hand (critical articles about hype, verbatim press releases, human-written listicles)

**Rules that keep the set useful:**
- **Blind mode**: the form can hide the model's scores until the admin has entered their own, to avoid anchoring on the model's number.
- **Snapshot**: an eval entry stores the article text as it was scored (`item_contents` row or a copy), so a later re-extraction doesn't change what was judged.
- **Rubric version**: each entry records the rubric version it was labelled under; a rubric change flags entries for review.
- **Dev / test split**: entries are assigned at random (e.g. 70/30). Prompts are tuned against *dev* only; *test* is used to compare models and must not be looked at while tuning, otherwise the scores flatter the prompt.
- **Runner**: `go run ./cmd/eval --task signals --scorer jev-1.14 --split test` scores all entries, reports error per signal (mean absolute error, and accuracy within ±10), label precision/recall, cost and latency, and stores the run for comparison.

### 6.1 Ranking

Ranking at read time ("fan-out on read"): candidates are items from the user's subscriptions in the last N days (a few hundred rows), one SQL query, scored in Go.

```
score = w1·cos(item.embedding, user.taste_vector)
      + w2·Σ label/topic weights
      + w3·source_affinity
      − penalties(hype above threshold, …)
```

- v0: hand-tuned weights. v1: learn weights (logistic regression / gradient boosting) from votes and opens, a global model with per-user adjustment once a user has enough votes.
- `user.taste_vector`: decayed average of liked item embeddings minus disliked ones.
- Hard filters (Settings thresholds, active rules) run before scoring.
- "Why?" = the top contributing features, rendered from templates ("your topic 'transit'", "you liked the last three release notes"). Friends never influence ranking..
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

## 7. Social graph, recommendations and privacy (ADR 0006)

**Identity**: the `@handle` is the user's pseudonym and the only name other users ever see. It is unique on the platform (case-insensitive) and there is no separate display name. Email addresses are never shown to other users, and nothing in the UI or API reveals whether an email address has an account.

Handle rules (defaults, adjustable): 3–30 characters, letters, digits, `_`; reserved words (admin, support, newsgeister, …) blocked; after a rename the old handle stays reserved for 90 days so nobody can take it over and impersonate.

**What is visible to whom**

| What | Anyone (public) | Friends | Only me |
|---|---|---|---|
| My public recommendations: `/@handle/recommends` | ✅ | ✅ | ✅ |
| Recommendations sent to a friend, **free plan** | ✅ (always public, also on my page) | ✅ recipient's inbox | ✅ |
| Recommendations sent to a friend, **paid plan, marked non-public** | ❌ | ✅ recipients only | ✅ |
| My sources, reads, likes, votes, rules, stats | ❌ | ❌ | ✅ |
| Combined "what all my friends recommend" feed | – | – | ✅ paid plan |
| Comments on my public recommendations | ❌ | ✅ all my friends (read and write) | ✅ |
| Comments on my non-public recommendations (paid) | ❌ | ✅ recipients only | ✅ |

**Free vs. paid recommendations**: on the free plan every recommendation is public, including ones sent to a specific friend or email address; the send dialog must say so before sending. On the paid plan the user chooses per recommendation: public, or only to the chosen recipients (with a default in Settings).

Friends never influence ranking. They show up in a separate "what your friends recommend" section.

**Comments** belong to a recommendation. On a public recommendation the recommender's friends can read and write them; on a non-public one only its recipients can; strangers on the public page see the recommendation but no comments. A commenter's handle is therefore visible to the recommender's other friends, even if they aren't friends with each other.

**Friendship** is mutual. It is stored as directed edges in `connections(from, to, kind, status)`: friends = both edges `accepted`. A later one-way **follow** is a `kind` value, no migration. `blocked` hides a user everywhere.

**Recommending by email / invite flow**

```
@georg recommends an item to an email address
  → check email_suppressions (HMAC match) → if opted out: do nothing, still show "sent"
  → send the email immediately (plain address used only in memory for this send)
  → store invites(token, inviter_id, email_hmac, item_id, note, expires_at) – no plain address

recipient signs up via the link     → friendship created at once (both edges accepted),
                                      recommendation appears in their inbox
recipient signs up on their own     → pending invites matching their verified email
  with the same email                 become a friend request + the recommendation in their inbox
email already has an account        → delivered in-app as friend request + recommendation;
                                      the sender sees "sent" either way (no account enumeration)
```

**No friend limit.** Two consequences:
- The friends' recommendation feed is built at read time: `recommendations WHERE from_user_id IN (friends) ORDER BY created_at DESC LIMIT n`, with an index on `(from_user_id, created_at)`. If users with thousands of friends make this slow, switch them to a precomputed inbox (fan-out on write) without changing the API.
- Abuse is limited by rate (friend requests and invites per day), not by count.

**Invite emails** are sent from our server. A personal invitation triggered by one user for one specific person is treated as acceptable. Content rules that keep it a personal message, not advertising:
- the sender's `@handle`, the recommended article and the sender's own note are the content; no marketing copy beyond a short line about what NewsGeister is
- one email per invite, no reminders or follow-up sequences
- rate limits per sender (per day and per recipient)
- **an opt-out button in every email**: one click, no login, also as a `List-Unsubscribe` one-click header (RFC 8058). It adds the address to `email_suppressions`; no further recommendations or invites are ever sent to it.

**No plain recipient addresses are stored.** Without the recipient's consent we keep only a keyed hash: `HMAC-SHA256(server_secret, normalized_email)`. A plain SHA-256 would not be enough, because email addresses are guessable and could be found by trying lists of addresses; the secret key prevents that. The hash is used to:
- match pending invites when someone signs up with that verified email
- find an existing account with that email (computed from `users.email` on lookup)
- check the opt-out list before sending

Since the plain address isn't kept, an invite email can't be re-sent later. Invites expire (e.g. 30 days) and are then deleted; suppression entries are kept for as long as they are needed to honour the opt-out.

UI changes this model requires in the existing mock-ups are listed in [`design-changes.md`](design-changes.md).

**Policy enforcement**: every cross-user read goes through `internal/policy` (wired into Laravel Go policies). With reading behaviour private, the catalogue shows only anonymous counts ("read by 12 people"), never handles, not even to friends. Counts below a minimum (e.g. 5) are shown as "a few readers", so a single reader cannot be identified.

## 8. Data model (first cut)

```
users(id, handle citext unique, email, plan, locale, timezone, settings jsonb, taste_vector vector, …)
connections(from_user_id, to_user_id, kind, status, created_at, accepted_at)
invites(token, inviter_id, email_hmac, item_id, note, expires_at, accepted_by, accepted_at)
email_suppressions(email_hmac, opt_out_token, created_at)
sources(id, kind[rss|atom|page], url, site_url, title, language, extraction_config jsonb,
        health, next_fetch_at, fetch_interval, etag, last_modified, avg_signals jsonb, …)
subscriptions(user_id, source_id, mode[all|filter|strong_only], topics text[], paused bool)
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
recommendations(id, from_user_id, item_id, note, public bool, created_at) + recommendation_recipients(recommendation_id, user_id | invite_token)
comments(id, recommendation_id, user_id, body, created_at)
events(user_id, item_id, kind[impression|open|vote|save|share], at, meta) -- partitioned by month
stats_daily(user_id, day, …)                                               -- rollups for Stats page
eval_entries(id, item_id, content_snapshot, expected jsonb, rubric_version, split[dev|test], source[random|low_conf|disagreement|user_flag|manual], labelled_by, notes, created_at)
eval_runs(id, task, scorer, split, metrics jsonb, cost, created_at) + eval_results(run_id, entry_id, predicted jsonb)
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
2. **Free vs. paid, friends side** (assumed, please confirm): free users get direct recommendations in their inbox and can open each friend's recommendations page; paid adds the combined feed of all friends' recommendations, non-public recommendations, no ads, layouts and the Morning PDF.
3. **Follow** concept: if it comes, a follower sees the same as the public (the recommendations page), plus notifications?
4. **Jev**: confirm pricing, data retention, hosting region and terms on TypeSafe's own docs (jevai.net describes itself as an unofficial community site; Jev is in early access).
5. **Laravel Go maturity**: version and stability; mitigated by keeping domain logic framework-free.
6. **Ads**: own slots or a network (consent/tracking implications).
7. **Paywalled sources**: skip, teaser only, or user's own subscription?

## 12. Accepted risks

- **Server-sent invite emails** (§7): German case law has treated "tell a friend" emails sent by a service as unsolicited advertising, even when a user triggered them (BGH, I ZR 208/12). We send personal invitations anyway, with the content rules, rate limits and one-click opt-out above. Revisit if the emails start to look like marketing, or before a growth campaign built on them.
