# NewsGeister – Architecture

Status: draft, 2026-12-10. Decisions are recorded as ADRs in [`adr/`](adr/), the build order in [`planning/plan.md`](planning/plan.md), UI changes to the mock-ups in [`planning/design-changes.md`](planning/design-changes.md). Open questions and accepted risks are at the end.

## 1. What we are building

A news aggregator with a social layer.

- Users follow **sources**: RSS/Atom feeds or plain web pages without a feed, added by URL or picked from a shared **catalogue**.
- They get a ranked **Stream**. Every article shows an AI summary ("what"), a reason ("why?") and three **signals** on 1–100: **Facts**, **Hype**, **AI**.
- They vote (👍/👎), save, and talk to an **Agent** that turns "what is wrong with this story" into a **rule** they can switch off again.
- They **recommend** articles to friends, also by email to people who aren't on NewsGeister yet. Friends are mutual.
- **Reading behaviour is always private.** Only recommendations are public, on a page per user: `/@handle/recommends`. Users appear only by their unique pseudonymous `@handle`, never by email.

UI concepts: [`designs/`](designs/) (stream, sources, add a source, friends, stats, agent, settings). They predate the privacy model; see [`planning/design-changes.md`](planning/design-changes.md).

## 2. Plans

| | Free | Paid |
|---|---|---|
| Stream, sources, signals, summaries, Agent, rules, Stats | ✅ | ✅ |
| Recommendations sent to you (inbox), each friend's recommendations page | ✅ | ✅ |
| Your recommendations | always public | public or recipients-only, chosen per recommendation |
| Combined "what all your friends recommend" feed | – | ✅ |
| Ads | later | none |
| Presentation styles (even grid, compact list) | mosaic only | ✅ |
| Agent messages to the language model a day | 20 (`AGENT_DAILY_MESSAGES_FREE`) | 100 (`AGENT_DAILY_MESSAGES_PAID`) |
| The Digest (daily email) | ✅ | ✅ |
| Morning PDF (later) | – | ✅ |

Entitlements are checked in one place (`internal/domain.Plan.Entitlements`, read through `User.Entitlements(ctx)`), so plan contents can change without touching features.

Paid is a Mollie subscription, monthly or yearly, at €4.00 a month or €40.00 a year (`BILLING_PRICE_MONTHLY`, `BILLING_PRICE_YEARLY`, the same everywhere). Under the default tax mode, `small_business` (§ 19 UStG), no VAT is charged and the receipts say so; `vat` mode adds VAT per payment. The upgrade is a first payment at Mollie's hosted checkout; once it is paid, the app makes the subscription on the mandate it gave. Cancel, Keep, switching between monthly and yearly and changing the payment method are our own pages in Settings, and so are the receipts (our own, numbered without gaps, with the country and tax mode per payment). The plan is derived from the payments as Mollie reports them: Paid until the end of the last paid period, plus a 7-day grace after a failed payment or a chargeback while the subscription runs. It is worked out from those stored dates whenever it is read, so it ends on time even when Mollie can't be asked or billing is off; `users.plan` is a cache. Mollie's webhook carries only an id; the app fetches the payment with its own key (ADR 0008, `docs/how-to/billing.md`). Back on Free, earlier recipients-only recommendations keep their audience, the stream returns to Mosaic (the chosen style is kept), and the friends' feed becomes its preview. Without a Mollie key billing is off and `users:plan` sets plans; that is how the app launches, until the business exists and the checklist in `docs/how-to/billing.md` is done.

## 3. The principle that keeps it affordable

**Expensive work happens once per article. Work per user must be (almost) free.**

| Once per article (models allowed) | Per user × article (no model calls by default) |
|---|---|
| fetch, extract main content, dedup | candidate selection: items from the user's sources |
| signals: facts, hype, AI (+ confidence) | hard filters: thresholds from Settings, rules from the Agent |
| type + labels (opinion, press_release, funding_announcement, listicle, topics…) | score: embedding similarity, label/topic weights, source affinity |
| "what" summary (cached per language) | "Why?" text built from the score's features |
| embedding vector | tile size = score bucket |

A model call per (user, article) grows with users × articles and is not allowed in the hot path. The one exception: a cheap decision call for *borderline* items against a user's free-text topic, only in an uncertain score band, cached (ADR 0003).

Agent rules that name a *semantic category* ("turn down funding announcements") are normalised to a **global label**. The label is classified once per article, so cost grows with the number of distinct labels, not with users.

## 4. Stack and components

- **Go**, one module, three binaries plus a CLI (ADR 0001).
- **Laravel Go** for the web layer: routing, Inertia with **React + TypeScript + Tailwind**, auth and social login, policies, queues, durable workflows, broadcasting (Reverb), notifications.
- **PostgreSQL** with **pgvector** for data, job queue and embeddings (ADR 0002).
- **Object storage** (S3-compatible) for raw HTML, images, PDFs.
- **Model providers** behind our own gateway: an LLM (summaries, Agent), **Laya** (self-hosted decision model, runs as its own container), an embedding model (ADR 0003, ADR 0007).
- **Mollie** for payments (billing logic is ours), an email provider for digests, invites and receipts.

```
                    ┌──────────────────────── cmd/web (Laravel Go) ───────────────────────┐
  Browser ─────────▶│ routing, Inertia + React pages, auth, social login, policies,         │
  (Inertia/React)   │ Stream, Sources, Friends, Stats, Agent, Settings, /@handle/recommends │
                    │ admin: source health, eval curation · Mollie webhook · Reverb         │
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
                                                                             │ rule backfills, invites, digests, │
                    Object storage (S3-compatible)                           │ PDFs, stats rollups               │
                    raw HTML (short retention), images, PDFs ◀───────────────┴───────────────────────────────────┘

  Laya container (decisions, HTTP) · External: LLM, embeddings via internal/ai · Mollie · email provider
```

The fetcher is its own binary from day one so it can later run on other machines and IPs without a rewrite.

### 4.1 Package layout

```
cmd/
  web/          Laravel Go app (HTTP, Inertia pages, auth, broadcasting, admin)
  worker/       queue consumers + workflows
  fetcher/      crawler loop
  eval/         eval runner (CLI)
  molliefake/   a fake Mollie for trying billing locally (not built into bin/)
internal/       ── no Laravel Go imports below this line ──
  domain/       Source, Item, Signals, Label, Rule, User, Connection, Recommendation, Plan …
  ingest/       discovery, fetching, extraction, dedup
    expand/     the Starlark sandbox for expander scripts (ADR 0012)
  ai/           gateway: model registry from config, prompt/rubric versions, cost logging, retries
    decide/     Decider interface + laya and llm implementations
  rank/         features, scoring, "why" reasons
  rules/        rule DSL: parse, validate, evaluate, simulate
  policy/       visibility: who may see what of whom
  evals/        eval set storage, metrics, runs
  store/        Postgres repositories (adapters for the interfaces their consumers define, e.g. ingest.Store)
  billing/      Provider interface, a thin Mollie client, StandingOf (payments → paid-through), tax modes; molliefake/ for tests
main.go, bootstrap/, routes/, handlers/, jobs/, commands/, models/, …
                Laravel Go glue at the module root, as the framework expects
                (the Go module is named `app`; there is no app/ directory)
resources/js/   React + TypeScript (Inertia pages), built from resources/design-system
```

`internal/*` must not import Laravel Go; only `cmd/` and the glue packages at the root do. `scripts/check-internal-imports.sh` enforces this in CI. Framework risk stays in the web layer (ADR 0001). `cmd/worker`, `cmd/fetcher` and `cmd/eval` are thin entries into framework commands (`queue:work`, `fetcher:run`, `eval:run`), so they get config, database, logging and signal handling from the framework.

## 5. Ingest pipeline

```
source due ─▶ fetch ─▶ new entries ─▶ fetch article ─▶ extract main content ─▶ dedup/cluster ─▶ enrich ─▶ ready
                 │                                                                            │
                 └─ health: ok | failing | layout_changed | paused                            └─ Decider: signals + type + labels
                                                                                                  LLM: summary (default language)
                                                                                                  embedding
```

- **Item state machine** on `items.state`: `discovered → fetched → extracted → enriched → ready` (plus `failed`, `duplicate`, `skipped` for pages without article text and without usable feed content, and `expanded` for a digest issue that became its linked articles). An `extracted` item with a `cluster_id` has passed dedup; `enriched` has signals, `ready` also an embedding and cluster. Each step is an idempotent job keyed by item id; a crash re-runs the step. When the page can't be fetched for good or has no article text, the feed entry's own content stands in if it has enough words (`content_origin = feed`).
- **Feeds**: `gofeed`; respect ETag/Last-Modified and robots.txt (RFC 9309, `grobotstxt`); interval adapts to how often a source publishes (half the mean gap of the latest ten entries, bounded 10 min – 6 h); failures back off exponentially from 10 min and turn a source `failing` after 5 in a row. Per host: one request at a time and at least 2 s between requests, across all fetcher and worker processes (a turn per host in `host_turns`, claimed with one conditional upsert; a dead process's turn runs out after 3× the request timeout). Redirects are followed one hop at a time, each with its robots.txt check, SSRF check and its host's turn. The fetcher claims due sources by setting a lease on `next_fetch_at` (`FOR UPDATE SKIP LOCKED`), so several fetchers can run side by side. How-to: `docs/how-to/ingest.md`.
- **Digest feeds** (ADR 0012, how-to: `docs/how-to/expanders.md`): an entry of a newsletter such as TLDR is an issue that links to many articles. An *expander*, a Starlark script matched to the issue's address, runs after the fetch (or on the feed entry) and before extraction. The links it keeps, after the pipeline's own checks (http(s), not the issue itself, no repeats, not the digest's own site, at most 200), become `discovered` items of the same source with `parent_item_id`, section and position. The issue becomes `expanded` (terminal, never shown). An issue of a source marked as a digest that no expander can expand is `failed`, never shown as one article. Admins write, try and switch on versions under `/admin/expanders`; an assistant (model task `expander_draft`) drafts and adapts scripts, never switching them on.
- **Web pages without a feed** (after launch; feeds only until then): a per-source *extraction config* (list selector, link pattern). When list extraction breaks, the source goes to `layout_changed`; a repair workflow asks an LLM to propose a new config from the current HTML, validates it against recently known items, and applies it or flags it for review.
- **Main content**: readability-style extraction (`codeberg.org/readeck/go-readability`, the maintained successor of `go-shiori/go-readability`), stored as clean text + minimal HTML sanitised with `bluemonday` (ADR 0005). Raw HTML goes to object storage under `raw/YYYY/MM/DD/<item_id>.html` for 30 days (configurable) for re-extraction.
- **Dedup**: canonical URL (tracking parameters stripped, `rel=canonical` honoured) per source, then a 64-bit simhash over the article's words: an item within 3 bits of an item from the last 7 days that passed dedup becomes `duplicate` with `duplicate_of` set to the original and `cluster_id` to the original's cluster (texts under 50 words are not compared). Candidates come from four indexed 16-bit simhash bands (within 3 bits, two hashes share one); dedup holds advisory locks on the item's bands, so near-copies processed at once are deduplicated one after the other. "Same story, other outlet": after scoring, an item joins the cluster of the most similar item from another source within 48 h at cosine similarity ≥ 0.85 (Voyage embeddings, `CLUSTER_THRESHOLD`). The lookup compares the item exactly with every embedded item of other sources in the window (pgvector distance over a partial index on the publication time; about 70 ms for 6,000 items in the window at 50,000 items in all); an approximate HNSW index would return its nearest candidates before the window and source filters and miss matches. The stream shows one item per cluster, preferring a source the user follows.
- **Enrichment** (job on the `enrich` queue; how-to: `docs/how-to/scoring.md`): language (lingua-go), one Decider call returns signals + type + labels (rubric in `internal/ai/rubric`), one embedding call, clustering, source averages. One job works on an item at a time (a cache lock per item). A retry repeats only what isn't stored, plus the cheap writes that may not have happened (stored score → signals, clustering an item that isn't ready). A disabled provider (no key) leaves items waiting; after 6 hours of retries an item is `failed` with `failed_step = enrichment`, and `scoring:backfill --failed` queues it again. A share of items (10 %) is also scored by a shadow Decider in its own job (`shadow` queue), which can't fail the item. The summary is a separate job on the `summaries` queue; an item is `ready` without it. Scores store `scorer`, `model` and `rubric_version`, so we can re-score and compare.
- **Summaries in other languages** are generated on first request per (item, language) and cached.

### 5.1 Adding a source

A durable workflow behind the "Add a source" screen: discover options (feed autodiscovery, section feeds, page watching) → fetch a few latest items → score them → show "already scored" previews → user confirms → activate. `sources` is global and shared through the catalogue; `subscriptions` is per user.

## 6. Signals (ADR 0004)

| Signal | Meaning | Stored |
|---|---|---|
| **Facts** | Does the article back up what it says? Factual density (numbers, dates, names, places, quotes) and sourcing (links, attributions, primary sources). Not a truth check. | `facts_density`, `facts_sourcing` (shown as one number) + confidence |
| **Hype** | Marketing tone of the article's *own voice*: superlatives, sales pitch, no downsides. An article criticising hype scores low. | `hype` + confidence |
| **AI** | Likelihood the text was written by AI. | `ai_likelihood` + confidence + `ai_disclosed` |
| **Type / labels** | `report`, `opinion`, `announcement`, `press_release`, `listicle`, `sponsored`, `funding_announcement`, topics… Announcements are a type, not hype. | `type`, `labels text[]` |

AI detection is unreliable on single articles. Below a confidence threshold the UI shows "AI ?" instead of a number, and source averages (last 20 items) carry more weight than single scores. "Amount of AI" (per paragraph) is deferred.

## 7. Decision layer (ADR 0003)

| Job | Tool | Called |
|---|---|---|
| Summary ("what", per language) | LLM, model from config | once per item (+ per extra language) |
| Signals, type, labels | `Decider`: Laya (self-hosted), with an LLM-with-structured-output implementation for comparison and fallback | once per item; once per item per new global label (7-day backfill) |
| Agent chat → rule proposals | LLM with tool calling, output = rule DSL JSON | per chat turn |
| Personal ranking | own code in `internal/rank`, no API call | per user × candidate, at read time |
| Borderline free-text topics | `Decider` | only in the uncertain score band, cached per (topic, item) |

```go
type Decider interface {
    Decide(ctx context.Context, state string, questions []Question) (Decision, error) // Answers by question ID, each with value, confidence, route
    Name() string                                                                     // scorer name, e.g. "laya-multilingual"
}
```

Which Decider scores is configuration (`SIGNALS_SCORER`, default `auto`): with an Anthropic key the LLM Decider (`llm-sonnet`) is active and Laya runs as its shadow on 10 % of items; without a key Laya is active and no shadow runs. An LLM scorer configured without a key is disabled, never replaced: items wait. When the LLM gives no usable answer (a refusal, or an answer cut off or malformed twice), Laya answers as the fallback; without one the item gets no signals and goes to review. The failure is stored in `item_scores.error`.

All model calls go through the gateway in `internal/ai` (timeouts, retries with backoff, a concurrency limit per provider), which logs every attempt with task, provider, model, tokens, cost (null without a price) and latency to `ai_calls`. Model choice per task is configuration (`internal/ai/defaults.json`, overridable with `AI_CONFIG_FILE` and env), decided by the eval set.

### 7.1 Eval set, built live

The eval set is not labelled up front. The scorer runs on real articles; an admin picks articles, corrects scores and labels, and adds them to the set.

- **Curation UI** (admin only): scored articles with filters, the extracted text, an edit form for facts (density, sourcing), hype, AI, type, labels, and a note.
- **Candidate sources**, so the set doesn't only hold interesting cases:
  - a small random daily sample
  - low scorer confidence
  - disagreement with a second scorer running in shadow mode on a small share of articles
  - user feedback: "The score seems wrong" in the Agent, 👎 with a reason
  - hard cases found by hand (critical articles about hype, verbatim press releases, human-written listicles)
- **Blind mode**: hides the model's scores until the admin has entered their own.
- **Snapshot**: each entry keeps the article text as it was scored.
- **Rubric version** per entry; a rubric change flags entries for review.
- **Dev / test split** at random (~70/30). Prompts are tuned on *dev* only; *test* compares models.
- **Runner**: `go run ./cmd/eval --task signals --scorer laya-multilingual --split test` reports error per signal (mean absolute error, share within ±10), type and `ai_disclosed` accuracy, label precision/recall/F1, cost and p50/p95 latency, and stores the run. How-to: `docs/how-to/eval.md`.

### 7.2 Ranking

At read time: candidates are items from the user's subscriptions in the last N days (a few hundred rows), one SQL query, scored in Go.

```
score = w1·cos(item.embedding, user.taste_vector)
      + w2·Σ label/topic weights
      + w3·source_affinity
      − penalties(hype above threshold, …)
```

- Hard filters (Settings thresholds, active rules) run first.
- v0: hand-tuned weights. v1: weights learned from votes and opens (logistic regression or gradient boosting), a global model with per-user adjustment once a user has enough votes.
- `taste_vector`: decayed average of liked item embeddings minus disliked ones.
- "Why?" = the top contributing features, rendered from templates ("your topic 'transit'", "you liked the last three release notes").
- **Friends never influence ranking.**
- Precomputed feeds per user only when read-time ranking gets too slow.
- v0 as built (phase 3): weights, filters, visits and "unread" in `docs/how-to/stream.md`. Taste similarity uses the first 256 embedding dimensions (`halfvec`), which keeps 50,000 candidates within the 150 ms target without a vector index.

### 7.3 Rules (Agent)

The Agent never filters directly. It proposes rules in a small DSL; the user applies them; `internal/rules` evaluates them deterministically.

```json
{ "id": "r_42", "name": "Turn down funding announcements", "enabled": true,
  "when":   { "all": [ { "label": "funding_announcement" } ] },
  "scope":  { "sources": "any" },
  "action": { "type": "downrank", "factor": 0.3 } }
```

Actions: `hide`, `downrank`, `boost`, `always_show`. Conditions: signal comparisons, labels, type, source, language, topic. Simulation ("would have hidden 9 of 212 in the last 7 days") ranks the stored items of the last 7 days with the stream's own code, with and without the rule. A rule naming a label that doesn't exist yet creates a global label and triggers a backfill. As built (phase 4): `docs/how-to/agent.md`.

## 8. Social: identity, friends, recommendations, privacy (ADR 0006)

### 8.1 Identity

The `@handle` is the user's pseudonym and the only name other users see. It is unique (case-insensitive); there is no separate display name. Emails are never shown to others, and nothing reveals whether an email address has an account.

Handle rules (adjustable): 3–30 characters, letters, digits, `_`; reserved words (admin, support, newsgeister, …) blocked; after a rename the old handle stays reserved for 90 days.

### 8.2 Who sees what

| What | Anyone | Friends | Only me |
|---|---|---|---|
| My public recommendations, `/@handle/recommends` | ✅ | ✅ | ✅ |
| Recommendations sent to a friend, free plan | ✅ (always public) | ✅ recipient's inbox | ✅ |
| Recommendations sent to a friend, paid, marked recipients-only | ❌ | ✅ recipients only | ✅ |
| Comments on my public recommendations | ❌ | ✅ all my friends (read and write) | ✅ |
| Comments on my recipients-only recommendations | ❌ | ✅ recipients only | ✅ |
| My sources, reads, likes, votes, rules, stats | ❌ | ❌ | ✅ |
| Combined feed of my friends' recommendations | – | – | ✅ paid |

- On the free plan the send dialog says "recommendations are public" before sending.
- A commenter's handle is visible to the recommender's other friends, even if they aren't friends with each other.
- Catalogue and source cards show only anonymous counts, never handles, not even to friends. Small counts (below ~5) show as "a few readers".
- Whoever may see a recommendation (signed in) may open its item, whether or not they subscribe to its source, and so vote on it, save it and ask the agent about it; for a public recommendation that includes strangers. It changes only their own stream. The store reads candidate recommendations in SQL and `policy.CanOpenRecommendedItem` decides in Go.
- **Blocks** hide both people from each other: requests, search, inbox, feed and comments. On the public page a viewer across a block (either way) gets the signed-out view (`policy.PublicView`), not a 404, which would tell them about the block. For the person who was blocked that is exactly what any signed-in stranger sees (strangers get no summaries or comments either), with the same props and the Recommend button; only the person who blocks loses that button and gets Unblock.
- **After an unfriend** recommendations already in the inbox stay; comments on them are no longer shown or writable.
- Every cross-user read goes through `internal/policy` (framework-free, a table test per row above and per viewer: anonymous, stranger, friend, recipient, owner, blocked, blocking). Handlers call it through `social.Allow` for anything of someone else's and `social.AllowOwn` for the viewer's own things; the `social.Checked` middleware fails any social route that answers without a policy decision, and a route-coverage test fails when a social route isn't in its table, or renders other people's things while asking only about the viewer's own (`docs/how-to/social.md`). Lists of the viewer's own data (friend cards, requests, the friend picker, the blocked list, the invite page) are scoped in SQL to the viewer and need no per-row check; recommendation cards, search results and comments are checked row by row.

### 8.3 Friends

Mutual, stored as directed edges in `connections(from, to, kind, status)`: friends = both edges `accepted`. A later one-way **follow** is a new `kind`, no migration. `blocked` hides a user everywhere. A declined request, and one across a block, stays on the sender's edge as `declined`, so the sender only ever sees "requested". `hidden_from_sender` marks a request its sender can't see: one an email invite made (showing it would tell them the address has an account), or a declined one they took back (it stays declined, so asking again doesn't reach the other person). A request by handle that takes over a hidden one shows dated then. An email invite never makes friends and never answers a request.

**No friend limit.** The friends' recommendation feed is built at read time (`recommendations WHERE from_user_id IN (friends) ORDER BY created_at DESC LIMIT n`, indexed on `(from_user_id, created_at)`); users with very many friends can be switched to a precomputed inbox later without an API change. Abuse is limited by rate (friend requests, recommendations, invite addresses and comments over any 24 hours, counted in `limit_uses` under a per-person advisory lock in the writing transaction), not by count.

### 8.4 Recommending by email (invites)

```
@georg recommends an item to an email address
  → the request queues one social.invite job per address (address encrypted with APP_KEY)
    and answers "sent" – the same work and answer whatever the address is
the worker, on the mail queue:
  → check email_suppressions (HMAC) → opted out: send nothing
  → over a limit (1 per sender and address ever, 3 per address in 30 days, recorded in
    invite_sends for every delivery, email or in-app): send nothing
  → email has a verified account      → in-app, never a friendship: nothing between the two:
                                         a request hidden from the sender + the recommendation;
                                         friends or a request either way: the recommendation only;
                                         declined or blocked: nothing
  → otherwise store invites(token_hash, inviter_id, email_hmac, recommendation_id, expires_at)
    – no plain address – and send the email (plain address only in memory for this send)

recipient signs up via the link       → friends at once, recommendation in their inbox (account and
                                        claim in one transaction; a used link refuses sign-up while
                                        sign-up is closed)
recipient signs up on their own       → pending invites matching their verified email are
  with the same email                   delivered as to an account (above)
the sender sees "sent" either way, and nothing on their side differs (no account enumeration)
```

- **Content** is personal: sender's `@handle`, the article, the sender's note, one short line about NewsGeister. No marketing copy, one email per invite, no reminders, rate-limited per sender and per recipient.
- **Opt-out button in every email**: one click, no login, plus a `List-Unsubscribe` one-click header (RFC 8058). The address goes to `email_suppressions`; nothing is sent to it again.
- **No plain recipient addresses stored**: only `HMAC-SHA256(server_secret, normalized_email)`. A plain hash isn't enough because addresses are guessable. The HMAC matches invites at signup, finds existing accounts, and checks opt-outs.
- An invite can't be re-sent (the address is gone). Invites expire after 30 days and are deleted daily.
- **The key** is `EMAIL_HMAC_KEY`, its own secret (not `APP_KEY`), required in production and never rotated: the opt-out list is kept under it.
- **Matching accounts**: `users.email_hmac` holds the HMAC of each account's address (set at sign-up and email change, backfilled before each delivery), so the worker finds a verified account by the same hash.
- **Copied links**: Friends → "Copy a link" makes a single-use invite without an address (30 days, at most 20 open); only the token's SHA-256 is stored.

## 9. Data model (first cut)

```
users(id, handle citext unique, email, email_hmac, password, provider, provider_id, is_admin, plan,
      plan_override, plan_override_until, settings jsonb, terms_version, terms_accepted_at,
      deletion_requested_at, …)
handle_reservations(handle citext, user_id, reserved_until)                    -- old handles, 90 days; user_id
                                                                                -- null: a deleted account's
user_tastes(user_id, vector vector(1024), votes, updated_at)                    -- the taste vector
connections(from_user_id, to_user_id, kind, status[pending|accepted|declined|blocked],
            hidden_from_sender, created_at, updated_at, accepted_at)
invites(id, token_hash, inviter_id, email_hmac, recommendation_id, expires_at, accepted_by,
        accepted_at, created_at)
      -- token only as SHA-256; email_hmac empty for a copied link; the note is the recommendation's
invite_sends(inviter_id, email_hmac, created_at)                               -- deliveries (email or in-app), for the limits
limit_uses(user_id, kind, created_at)                                          -- uses of the daily limits, last 24 h
email_suppressions(email_hmac, created_at)
      -- the opt-out link carries the HMAC with a signature under a key derived from
      -- EMAIL_HMAC_KEY (HKDF), so no token is stored

sources(id, kind[rss|atom|page], url, site_url, title, language, extraction_config jsonb,
        health, next_fetch_at, fetch_interval, etag, last_modified, last_fetched_at,
        consecutive_failures, last_error, avg_signals jsonb, is_digest, …)
subscriptions(user_id, source_id, mode[filter|strong_only], topics text[], paused bool, activated_at)
source_discoveries(id, user_id, url, status[pending|done|failed], error, options jsonb)  -- Add a source
items(id, source_id, url, canonical_url, guid, title, author, published_at, image_url, language,
      state, simhash, simhash_band0..3, cluster_id, duplicate_of, reading_minutes, fetched_at,
      fetched_url, content_type, feed_content, content_origin[page|feed], error,
      failed_step[enrichment], parent_item_id, digest_section, digest_position, …)
      -- parent_item_id: the digest issue an expander made the item from (ADR 0012)
      -- unique (source_id, canonical_url); simhash_band0..3 are generated 16-bit slices of
      -- simhash, each indexed, for the near-duplicate lookup; partial indexes on
      -- coalesce(published_at, created_at) (and source_id) for enriched/ready items serve the
      -- cluster window and the source averages
host_turns(host, token, held_until, free_at)                                     -- politeness across processes
item_contents(item_id, text, html, extracted_at, extractor_version)            -- large, separate table
expanders(id, name, url_pattern, source_ids bigint[], input[page|entry], allow_same_site,
          active_version_id, health[ok|failing|empty], consecutive_failures, last_error, last_run_at, created_by)
expander_versions(id, expander_id, script, note, origin[admin|assistant], keeps_fewer, tried_at, created_by)
item_expansions(item_id, expander_id, expander_version_id, outcome[expanded|failed|empty], kept, new_items,
                dropped jsonb, error, steps, duration_ms, ran_at)                -- each run, 30 days
expander_drafts(id, expander_id, kind[write|adapt], instruction, item_ids, base_version_id,
                status[pending|done|failed], version_id, rounds, error, requested_by)  -- the assistant's
item_enrichments(item_id, scorer, facts_density, facts_sourcing, hype, ai_likelihood, ai_disclosed,
                 confidences jsonb, type, labels text[], model, rubric_version,
                 embedding vector(1024), embedding_model, created_at, updated_at,
                 taste_embedding halfvec(256), facts, ai_confidence)
      -- the active scorer's values (null after a scorer gave no usable answer and no
      -- fallback could) and the embedding; what the app reads. The last three are
      -- generated columns for the stream (docs/how-to/stream.md)
item_scores(id, item_id, scorer, model, rubric_version, facts_density, facts_sourcing, hype,
            ai_likelihood, ai_disclosed, type, labels text[], confidences jsonb, min_confidence,
            route[auto|review], raw jsonb, latency_ms, truncated, error, created_at)
      -- every scorer's result (active, shadow, fallback); unique (item_id, scorer, rubric_version);
      -- error is set, and the values null, when the scorer gave no usable answer (a refusal)
item_summaries(item_id, language, what, model, created_at)

labels(id, key, title, description, rubric, active, created_by, merged_into, backfill_total, backfill_done,
       backfill_started_at, created_at, updated_at)
      -- global; rubric: one of the signals rubric's own questions; created_by only for limits and admin;
      -- title and description in English (the labeller reads the description)
label_translations(label_id, language, title, description, written_by, created_at, updated_at)
      -- the other languages (ADR 0013); written_by: the translating model or "admin", whose texts a model never overwrites
label_requests(label_id, user_id, created_at)                                  -- whose rules use a label (counted, never shown)
item_labels(item_id, labeller, model, labels text[], checked text[], probabilities jsonb, error, created_at, updated_at)
      -- every labeller's answer; the LLM labeller's is copied to item_enrichments.trusted_labels / labels_checked
rules(id, user_id, name, dsl jsonb, enabled, created_at, updated_at)
agent_conversations(id, user_id, item_id, state[idle|pending|failed], created_at, updated_at)  -- deleted after 30 days
agent_messages(id, conversation_id, role[person|agent|quick|notice], body, proposals jsonb, created_at)
eval_flags(id, item_id, user_id, note, created_at, handled_at)                 -- "The score seems wrong"
votes(user_id, item_id, value[-1|1], reason, created_at, updated_at)
saves(user_id, item_id, created_at)

recommendations(id, from_user_id, item_id, note, note_hidden_at, public bool, created_at)
recommendation_recipients(recommendation_id, user_id | invite_id, created_at, read_at)
comments(id, recommendation_id, user_id, body, hidden_at, created_at)
reports(id, reporter_id, recommendation_id, comment_id, target[note|comment|page], location, snapshot, author_id,
        reason, explanation, reporter_name, reporter_email (encrypted), good_faith, status[open|hidden|dismissed],
        basis[law|terms], ground, statement, automated, handled_by, handled_at, author_notified_at,
        reporter_notified_at, decision (1 for the first, +1 per reversal), created_at)
      -- recommendation_id and comment_id are set null when those go; snapshot keeps the text; the reporter's
      -- name and address are dropped once they were told the decision; deleted 365 days after the last decision;
      -- a decision applies to every report of the same note or comment
report_objections(id, report_id, party[reporter|author], decision, text, created_at,
                  outcome[upheld|reversed|superseded], decided_at, decided_by)  -- one per party per decision
report_events(id, report_id, kind, actor_id, note, created_at)                -- each report's history
data_exports(id, user_id, status, path, size, error, created_at, ready_at, expires_at)  -- "Download my data", 7 days
account_tombstones(id, deleted_at, receipts_retained_until)                  -- all that is left of a deleted account

billing_customers(id, user_id unique → null when closed, provider, provider_customer_id, dashboard_url, paid_until,
                  past_due_since, grace_ends, plan_paid_through, payment_method, sync_version, synced_at,
                  intent_version, checkout_payment_id, closed_at, mandate_invalid, email_sync_needed, …)
      -- one Mollie customer per person, made at the first upgrade; the standing as last derived; a
      -- closed account's customer stays as a tombstone (closed_at), so late payments are refunded
billing_subscriptions(id, user_id, provider, provider_subscription_id, provider_customer_id, status, interval,
                      amount_cents, currency, mandate_id, start_date, next_payment_date, canceled_at,
                      ended_by[person|app|null: Mollie], …)
billing_payments(id, user_id, provider, provider_payment_id, provider_subscription_id, sequence_type, purpose,
                 status, amount_cents, refunded_cents, charged_back_cents, method, mandate_id, paid_at,
                 period_start, period_end, tax_mode, vat_country, vat_evidence, vat_rate_basis_points, net_cents, tax_cents, …)
      -- Mollie's state as last read back; users.plan_paid_through follows it. These tables keep a user from
      -- being deleted until billing.CloseAccount ran (on delete restrict)
billing_receipt_numbers(id = 1, last)                                          -- the gap-free receipt counter
billing_receipts(id, number unique, user_id → set null, email (null once the account is deleted), amounts, vat, period, paid_at, mail_queued_at)
      -- kept for the books; the EU totals are summed from them; mail_queued_at is the mail outbox
billing_duplicates(id, user_id, provider, kind[payment|subscription|method|closed], provider_object_id,
                   kept_object_id, refund …)                         -- refunds and endings the app made
billing_events(provider, id, kind, deliveries, processed, received_at, processed_at, queued_at, unknown_until)
      -- webhook calls, 30 days; queued_at: a job is waiting; unknown_until: Mollie didn't know the id
events(user_id, item_id, kind[impression|open|vote|save|unsave|recommend], at, meta)  -- partitioned by month
stats_daily(user_id, day, source_id, arrived, shown, opened, liked, disliked, signal sums …)  -- rollups for Stats
digest_settings(user_id, enabled, minute, weekdays_only, stories, timezone, next_digest_at,
                next_digest_day, suppressed_reason, suppressed_at, …)
      -- the morning digest, opt-in; next_digest_at is the next due moment in UTC, worked out
      -- from the local time and timezone (internal/digest); a partial index serves the due query
digest_sends(id, user_id, local_date, due_at, status[queued|sending|sent|skipped|failed],
             reason[nothing_new|late|off|no_address|mailer|error], stories, recommendations, attempts,
             covers_until, email, delivering_until, error, sent_at, …)
      -- unique (user_id, local_date): one digest per local day; covers_until is where the next
      -- digest's candidates start; email is the outbox (the rendered email, kept while sending);
      -- a partial index on (due_at) of queued and sending rows serves the sweeps; kept 90 days
digest_link_hits(user_id, link, at)
      -- the story links' recent hits, to tell a mail scanner's burst from a reader; kept a day
      -- items.ready_at is when an item became ready, so "new since the last digest" is exact
schedule_runs(task, expression, finished_at, duration_ms, succeeded, error, last_failed_at)
      -- each scheduled task's last run, for /admin/jobs; jobs.started_at (set by a trigger
      -- when a worker takes a job) is when the running attempt began
stats_rollups(id, rolled_until, events_until)                                  -- how far the rollup got

eval_entries(id, item_id, title, source_title, url, language, content_snapshot, expected jsonb,
             rubric_version, split[dev|test], origin[random|low_conf|disagreement|user_flag|manual],
             labelled_by, notes, created_at, updated_at)
eval_runs(id, task, scorer, model, split[dev|test|all], rubric_version, entries, errors, metrics jsonb,
          cost, p50_latency_ms, p95_latency_ms, created_at)
eval_results(id, run_id, entry_id, predicted jsonb, error, latency_ms, cost)
eval_samples(id, item_id unique, day, created_at)                              -- the daily random sample
ai_calls(id, task, provider, model, input_tokens, output_tokens, cost, latency_ms, item_id, error, at)
      -- tokens and cost are null when unknown (a failed attempt, a model without a price)
```

`events` is partitioned from day one. `items` and `item_contents` can be partitioned by month later.

## 10. Infrastructure and operations

- **Hosting**: any Linux server or Laravel Cloud. Fetchers are stateless and can run anywhere that reaches Postgres.
- **Redis**: only when a measured need appears.
- **Billing**: Mollie through our own thin client (`internal/billing`); `POST /billing/webhook` (id only, no signature, throttled) queues a job on the `billing` queue that fetches the payment, then the customer's subscriptions, payments and mandates from Mollie, and stores the paid-through date; no Mollie call runs inside a transaction. An hourly check syncs people whose paid period or grace ended, processes calls whose job was lost and re-reads every customer once a day. Receipts go out on the `mail` queue. `make mollie-fake` serves a fake Mollie for local runs (ADR 0008).
- **Email**: Laravel Go mail. The Digest (a daily email at the person's chosen time) is a scheduler task plus one job per person, not a workflow: every minute `digest:queue-due` claims the people whose `next_digest_at` has come (batches of 500, `FOR UPDATE SKIP LOCKED`), inserts a `queued` row in `digest_sends` (unique per person and local day), moves `next_digest_at` to the person's time on the next local day (DST-correct, `internal/digest`) and pushes a `digest.send` job on the `digest` queue after the commit. The job is an outbox: it builds and renders the digest outside a transaction, then one transaction re-checks the row and the settings under their locks, stores the rendered email with an ID derived from the row, marks it `sending` and records the impressions; after the commit, with nothing held, it delivers the stored email and marks it `sent`. Retries and the scheduler's sweep deliver the same email under the same ID (the provider's idempotency key), so a failure after the provider took it sends nothing twice. More than 3 hours late: skipped if never built, failed if never delivered. A separate `worker digest` (2 job slots) keeps a big morning from slowing the stream. Story links (`/d/{token}`) and the one-click unsubscribe are signed with keys derived from `EMAIL_HMAC_KEY`. How-to: `docs/how-to/digest.md`. Mailers: Laravel Go's `log`, `resend`, `ses` and `failover`, plus our own `smtp` (net/smtp; Mailpit locally) and `eusend` (its HTTP API), one file each in `mailers/`, registered at boot (`docs/how-to/mail.md`).
- **Scheduler**: Laravel Go's task scheduler (`schedule:work`) for periodic jobs (rollups, the daily `privacy:prune` of expired data, the morning digests every minute). Crawling stays on `sources.next_fetch_at` (ADR 0002).
- **PDF**: Typst or headless Chromium in a worker.
- **Observability**: structured logs, error tracking, source health dashboard, `ai_calls` cost dashboard per task and model. `/admin` warns about what needs an admin (a stuck queue, failed jobs and digests, failing sources, open reports, refused refunds) and links each admin page; `/admin/jobs` shows the queues, running and failed jobs (Retry, Forget, never the payload) and the scheduler's last runs (`schedule_runs`, from `schedule.TaskFinished`). How-to: `docs/how-to/admin.md`.
- **GDPR and the legal pages** (phase 8a): Impressum, privacy policy and terms as versioned Markdown in German and English, with the operator's data only from `LEGAL_*` (production refuses to start without it) and every retention period quoted from `internal/domain/retention.go` (`docs/how-to/legal.md`). Consent at every sign-up (`users.terms_version`), a non-blocking banner for new terms. "Download my data" streams a ZIP of JSON files on the `privacy` queue, linked by a signed email for 7 days, once a day. "Delete my account" runs right away on the `privacy` queue: `billing.CloseAccount`, sign-out everywhere, one transaction that deletes or anonymises every row (reports filed stay without the reporter, reports about the person keep their snapshot, receipts stay for the books on an `account_tombstones` row), then a confirmation to the old address; every cascade it reaches has an index. `privacy:prune` deletes what is past its retention daily (`docs/how-to/accounts.md`).
- **Notice and action** (DSA Art. 16, 17 and 20): anyone can report a page with the notice form; reporters get a receipt and the decision, authors a statement of reasons, and the reporter and the author may each object once to each decision, which an admin decides again (`docs/how-to/moderation.md`).
- **Limits**: every route, job and command that sends mail or calls a model is limited per person, IP and, for mail, per recipient address (a keyed hash); every model call also stops at a daily spend cap (`AI_DAILY_BUDGET_USD`) (`docs/how-to/limits.md`).
- **What we fetch and show** (ADR 0009): text and data mining reservations are honoured (no full text, no model calls); every view shows at most the title, our summary, a 200-character excerpt and the link.
- **Browser security**: a nonce-based CSP, HSTS and the other headers, self-hosted fonts, no request to another host (`docs/how-to/security.md`).

## 11. Scale

Unknown, so: one Postgres server, one web process, a few workers, one fetcher. Paths that stay open:

| Pressure | Next step |
|---|---|
| many sources | more fetcher instances (SKIP LOCKED already supports it), different IPs |
| enrichment backlog | more workers; several Decider questions per call |
| slow stream queries | partition items by month, precompute candidates, cache |
| events volume | partitions + rollups, later columnar storage |
| model cost | `ai_calls` shows which task to move to a cheaper model |

## 12. Open questions

1. **Laya quality on German** and which engine to use (classic multilingual encoder vs. the newer LLM-reader engine): decided by the eval set in phase 2. Production hosting: CPU server sizing.

2. **Showing stored content**: we store main content for scoring, dedup, search and re-scoring. Showing full text in the app or the Morning PDF is redistribution and needs a legal check (copyright, German/EU press publishers' right). Until then: summary + excerpt + link out.
3. **Follow**: if it comes, a follower sees what the public sees (recommendations page), plus notifications?
4. **Laravel Go maturity**: version and stability; mitigated by keeping `internal/` framework-free.
5. **Ads**: own slots or a network (consent and tracking implications).
6. **Paywalled sources**: skip, teaser only, or the user's own subscription?

7. **Text-and-data-mining reservations** (§44b UrhG): several German publishers reserve their content against text and data mining (robots.txt, TDM-Rep headers). Whether scoring and LLM summaries of their articles fall under that needs a legal check before launch; technically we can honour such reservations per source.

## 13. Accepted risks

- **Server-sent invite emails** (§8.4): German case law has treated "tell a friend" emails sent by a service as unsolicited advertising, even when a user triggered them (BGH, I ZR 208/12). We send personal invitations anyway, with personal content only, rate limits and one-click opt-out. Revisit before any growth campaign built on them.
- **AI likelihood** can be wrong about human authors; shown with confidence, "AI ?" when unsure, and source averages preferred.
