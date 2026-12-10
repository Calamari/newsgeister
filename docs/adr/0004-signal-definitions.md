# ADR 0004: Signal definitions (Facts, Hype, AI)

Status: accepted · 2026-12-10

## Decision
- **Facts (1–100)**: how well the article backs up what it says. Two stored sub-scores: *density* (numbers, dates, names, places, direct quotes) and *sourcing* (links, attributions, primary sources). Shown as one number. Not a truth check.
- **Hype (1–100)**: marketing tone of the article's *own voice*: superlatives, sales language, calls to action, no downsides. Articles that report critically on hype score low.
- **Announcements are a type/label, not hype**: `product_announcement`, `press_release`, `funding_announcement`, `sponsored`.
- **AI (1–100)**: likelihood the text was written by AI, with confidence and a `disclosed` flag (publisher's own AI label). Per-paragraph "amount" is deferred.
- Each score stores confidence, `model` and `rubric_version`.
- UI: below a confidence threshold show "AI ?"; source averages over the last 20 items are shown on source level.
- The eval set is built live: the admin picks scored production articles (random sample, low confidence, scorer disagreement, user flags, hard cases), corrects scores and labels, and adds them. Entries keep a content snapshot and rubric version and are split into dev (for tuning) and test (for comparing models). See architecture §7.1.

## Consequences
+ Clear rubrics make prompts, evals and user explanations consistent.
+ Re-scoring after rubric changes is possible (needs stored content, ADR 0005).
− AI likelihood stays the weakest signal; false positives against human authors are a reputational risk.
