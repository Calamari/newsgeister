# ADR 0013: Label titles and descriptions in many languages

Status: accepted · 2026-12-15

## Context

A label (`funding_announcement`) had only a key and an English description, which the labeller reads. Screens made a title from the key, so German readers saw „Funding announcement“ on article chips, in rule explanations, in the agent's effect lines and on Stats. Labels are not a fixed list: people's rules create new ones while the app runs (ADR 0004, phase 4), so their texts can't live in `internal/text/locales/` like the generated sentences (ADR 0011). More languages will come.

## Options

1. **A column per language** (`title_de`, `description_de`, …). Simple to read, but every new language needs a migration and code.
2. **A jsonb field on `labels`** holding every language. No join, but it's harder to record per language who wrote a text and when, and to keep an admin's correction apart from a model's.
3. **A translation table** with one row per label and language, plus a job that translates new labels with a model, and an admin form to correct them.
4. **Locale files.** These don't work for labels created at runtime.

## Decision

**Option 3.**

- **English stays on `labels`**: a new `title` column next to `description`. The labeller, the agent's `list_labels` and `rules.Explain` keep reading English, as in ADR 0011.
- **`label_translations(label_id, language, title, description, written_by, …)`** holds every other language. `written_by` is the model that translated it, or `admin`.
- **The fifteen seed labels** get their German texts in the migration, written by hand (`written_by = admin`).
- **New labels**: the agent writes an English title next to the definition (`new_labels[].title`; without one, the key gives it). Creating the label queues `jobs.TranslateLabel` on the labels queue. It makes one call (task `label_translation`, Haiku by default) that writes every language in `internal/legal.Languages` the label still lacks. Until that's done, and while the model is disabled or over budget, screens show the English title.
- **`labels:translate`** (daily at 05:53, and by hand) queues the job for every label, merged ones aside, that lacks a language. It catches up after failures, and it fills in every label once a language is added.
- **Admins** see and correct each language on `/admin/labels/{id}`. A job never overwrites an admin's text. A new English title deletes the models' translations, which the job then writes again. "Translate again" deletes one translation and queues the job.
- **Readers** get titles in their language: `store.LabelTitles(lang)` for rule explanations (`rules.Names`), the agent's effect lines and quick answers, and Stats; `StreamStory.LabelTitles` for article chips.

## Consequences

- Adding a language now also translates every label, with no code: run `labels:translate` after deploying, or wait for the daily run.
- The proposal for a rule that creates a label shows the label's English title, because the label is only created, and so translated, when the person applies the proposal.
- Rule names are stored as they were written, like other stored sentences (ADR 0011). A quick answer's "Turn down X" name keeps the title it had then.
- Types (`report`, `opinion`, …) are a fixed list. Their German names stay in the frontend table.
