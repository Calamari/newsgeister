# NewsGeister – Rough plan

Status: draft for review, 2026-12-10. Architecture: [`architecture.md`](../architecture.md).

The order follows one idea: **get real articles flowing and scored early.** The eval set is built from production articles, and every later feature (stream, rules, recommendations) needs scored articles. So ingest and scoring come first, then a stream you use yourself every day, then the Agent, then social, then money. Until launch, sources are **feeds only** (RSS/Atom); web pages without a feed come after launch readiness.

Sizes are relative: **S** = days, **M** = one to two weeks, **L** = several weeks, for one developer working with a coding agent.

---

## Phase 0 – Foundations · S

Goal: a running skeleton that every later phase builds on.

- [ ] Spike: check the Laravel Go version, docs, and that Inertia + React, database queue, workflows and raw SQL with pgvector work together. If something essential is missing, decide before going further.
- [ ] Repo layout as in architecture §4.1; `cmd/web`, `cmd/worker`, `cmd/fetcher`, `cmd/eval`.
- [ ] Local setup: Docker Compose with Postgres 17 + pgvector, object storage (MinIO), mail catcher.
- [ ] CI: `go test`, `go vet`, linter, frontend type check; a rule that `internal/` doesn't import Laravel Go.
- [ ] Migrations for sources, items, item_contents, item_enrichments, item_summaries, ai_calls.
- [ ] `internal/ai` gateway skeleton: model registry from config, cost logging to `ai_calls`.

**Done when** all binaries start locally and in CI, and a test job runs end to end through the queue.

## Phase 1 – Ingest · M

Goal: articles from a fixed list of RSS sources arrive reliably, extracted and deduplicated.

- [ ] `sources` with health status and `next_fetch_at`; fetcher loop with `SKIP LOCKED`, ETag/304, robots.txt, per-domain rate limit, backoff.
- [ ] RSS/Atom via `gofeed`; item state machine; idempotent jobs.
- [ ] Main content extraction; raw HTML to object storage with retention.
- [ ] Dedup: simhash for copies (story clusters by embedding come in phase 2).
- [ ] Admin page: sources, health, last fetch, item counts.
- [ ] Seed list of ~20–30 sources you actually read (German and English).

**Done when** the seed sources have ingested for a week without manual fixes.

## Phase 2 – Scoring and eval · M

Goal: every article has signals, type, labels, summary and embedding; you can build the eval set and compare scorers.

- [ ] Rubric v1 for facts, hype, AI, type and labels as prompts/schemas (architecture §6).
- [ ] `Decider` interface with Laya (local container) and LLM implementations; summary via LLM; embeddings.
- [ ] Enrichment step in the pipeline; story clusters by embedding.
- [ ] Shadow scorer on a small share of articles for disagreement candidates.
- [ ] Admin curation UI: candidate lists (random, low confidence, disagreement, manual), blind mode, edit form, dev/test split, content snapshot.
- [ ] `cmd/eval` runner with metrics, cost and stored runs.
- [ ] Cost dashboard from `ai_calls`.

**Done when** ~100 eval entries exist and the first scorer decision (Laya vs. LLM, which engine/model) is made on test-split numbers.

**Your input needed:** labelling time; the Anthropic API key as an environment variable.

## Phase 3 – Personal stream (you use it daily) · L

Goal: a single user can sign up, add sources and read a ranked stream.

- [ ] Auth: registration, email verification, login, social login; unique handle (rules in architecture §8.1).
- [ ] Subscriptions; Add-a-source workflow with feed discovery (feeds only, no page watching yet) and scored previews; catalogue with anonymous counts.
- [ ] Stream page (mosaic tiles), signals, summary, "Why?", 👍/👎, save; events for impressions and opens.
- [ ] Ranking v0 (hand-tuned weights), taste vector, Settings thresholds as hard filters.
- [ ] Settings: profile, ranking thresholds, summary language and length.
- [ ] Sources page (without friend columns, see [design-changes.md](design-changes.md)).

**Done when** you use NewsGeister instead of your current reader for two weeks.

## Phase 4 – Agent, rules and stats · M

Goal: users can explain what they don't want and see what the filter learned.

- [ ] Rule DSL: parser, validation, evaluation, simulation over stored items.
- [ ] Global labels from rules + backfill classification.
- [ ] Agent chat: LLM with tool calling that proposes rules; quick answers; "score seems wrong" feeds eval candidates.
- [ ] "Your rules" list with on/off.
- [ ] Stats page: rollups from events, funnel, signals of read vs. arrived, by source.

**Done when** a rule created in the Agent changes the stream and the simulation numbers match what happens afterwards.

## Phase 5 – Social · L

Goal: friends, recommendations and invites, with the privacy model enforced by tests.

- [ ] `internal/policy` with tests for every row of the visibility table (architecture §8.2), written first.
- [ ] Friend requests, accept, block; friend list; handle search.
- [ ] Recommend from a stream tile; inbox; `/@handle/recommends` public page; comments for friends.
- [ ] Invite by email: HMAC storage, suppression list, one-click opt-out + `List-Unsubscribe`, rate limits, signup via link → friends, signup by email match → friend request.
- [ ] Friends page per [design-changes.md](design-changes.md).

**Done when** you and a few test users use it, and the policy tests cover every visibility case.

## Phase 6 – Plans and billing · M

Goal: the paid plan exists and its features work.

- [ ] Mollie first payment and subscription, our own plan pages and receipts, webhook → `users.plan`; entitlements in one place (changed from Stripe by the product owner, 2026-12-11).
- [ ] Paid features: recipients-only recommendations, combined friends' feed, even grid and compact list layouts.
- [ ] Settings: plan box, recommendation default visibility.

**Done when** a test customer can subscribe, use the paid features, cancel, and drop back to free cleanly.

**Your input needed:** price.

## Phase 7 – Morning digest · S

Goal: the morning email with the top stories.

- [ ] Morning digest per user and timezone (a scheduler task and one job per digest rather than a workflow, see `docs/how-to/digest.md`); email template; on/off and time in Settings.

**Done when** the digest arrives at the chosen time in the user's timezone, with the same ranking as the stream.

## Phase 8 – Launch readiness · M

Split in two: 8a legal pages, accounts, limits, content rules (`docs/planning/results/phase-08a-legal-accounts.md`); 8b operations.

- [x] Privacy policy, Impressum, terms; consent at signup (8a; the texts are drafts for a lawyer).
- [x] Data export and account deletion; deletion of expired invites (8a).
- [x] Rate limits everywhere a user can trigger email or model calls (8a, `docs/how-to/limits.md`).
- [x] Backups and restore test, monitoring, alerting, error tracking (8b, `docs/planning/results/phase-08b-operations.md`).
- [x] Load check with realistic source and user numbers (8b, report in the 8b result file).
- [x] Carried over from phases 3–7:
  - [x] deployment choices, including `GOGC` for the stream's p95 tail (8b: ADR 0010, `docs/how-to/deploy.md`);
  - [x] self-hosted Lexend font (8a);
  - [x] a legal look at § 44b UrhG and at what we show of stored content (8a: ADR 0009, a draft for a lawyer);
  - [x] the email provider (Resend or SES) with bounce and complaint webhooks, which call `digest.SuppressFor` for the morning digest, and real invites and digests sent to test inboxes (8b: Resend and eusend webhooks; the provider choice and the sends to test inboxes are on `docs/how-to/launch.md`);
  - [x] account deletion calling `billing.CloseAccount`, and the indexes for the cascades (8a);
  - [x] the reports flow checked against the notice-and-action rules (8a, `docs/how-to/moderation.md`);
  - [x] the design-system follow-ups (collapsed phone nav in AppShell, side tiles in Mosaic) (8a).
- Not part of launch readiness: payments. The app launches with billing switched off; turning it on follows the "Turn on billing" checklist in `docs/how-to/billing.md` once the business exists (product owner, 2026-12-11).

## Phase 9 – Web pages without a feed · M

Goal: sources without RSS work and repair themselves. Comes after launch readiness on purpose: feeds only until then, so the rest of the system can be tested on clean, predictable input.

- [ ] Page watching with extraction configs; "watch this page" option in Add a source.
- [ ] Detect `layout_changed`; LLM repair workflow with validation and admin review.

**Done when** a handful of feedless sources run for two weeks with at most review clicks, no code changes.

## Later

- Morning PDF (paid; needs the legal check on showing full text, open question 1, otherwise summaries + links only)
- Ads (open question 5)
- Follow (open question 2)
- Learned ranker v1 from votes
- Several fetcher instances on other IPs
- "Amount of AI" per paragraph
- Paywalled sources (open question 6)

---

## Things to check in this plan

1. Is the order right for you? The main alternative: social (phase 5) before the Agent (phase 4), if friends and invites matter more for early growth than rules. (Already changed: web pages without a feed moved after launch readiness, Morning PDF moved to later.)
2. Is phase 3's bar, that you use it daily for two weeks, the right gate before building social?
3. Do you want a closed beta with a few friends between phases 5 and 7, before billing?
4. Anything from your intro or the mock-ups that isn't in any phase?
