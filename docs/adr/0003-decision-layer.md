# ADR 0003: Decision layer – models per article, code per user

Status: accepted · 2026-12-10

## Context
Every article needs signals, labels and a summary. Every user needs a personal ranking. Model calls per (user, article) grow with users × articles. Agent rules can name semantic categories ("funding announcements") that need classification. Jev (TypeSafe AI) is a decision model for classification/scoring with confidence values, priced on input tokens only, currently in early access.

## Decision
- **Per article, once**: a `Decider` returns signals, type and labels with confidences; an LLM writes the summary; an embedding model writes the vector.
- **`Decider` interface** with two implementations: Jev and an LLM with structured output. Selection per task via config, decided by the `evals/` set on accuracy and cost.
- **Agent rule categories** become global labels; classified once per article (7-day backfill on creation). Cost scales with distinct labels, not users.
- **Personal ranking** is own Go code (`internal/rank`) at read time: hand-tuned weights first, a learned model from votes later. No model call in the hot path.
- **Exception**: borderline items vs. a user's free-text topics may call the Decider, only inside an uncertain score band, cached.
- All calls go through `internal/ai`, which logs model, tokens, cost and latency to `ai_calls`.

## Consequences
+ Cost is roughly linear in articles, not in users.
+ Models can be swapped by config and judged by evals.
− Personal relevance is less "intelligent" than an LLM per user; mitigated by labels, embeddings and learned weights.
− Jev's data handling, region and terms must be confirmed on TypeSafe's own docs before production use.
