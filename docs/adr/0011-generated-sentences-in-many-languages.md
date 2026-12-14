# ADR 0011: Generated sentences in many languages

Status: accepted · 2026-12-14

## Context

Most texts on the screens are fixed. PR #19 gave each one a German version: `useTexts` tables in the frontend, `legal.Pick` in handlers, and the catalog in `legal/messages.go`. Some sentences, though, are put together from parts:

- **Rule explanations.** `internal/rules` builds them from a rule's conditions: "Hide stories with AI above 80 and facts below 40, from any source."
- **The agent's quick answers.** Their replies, the proposals' titles and descriptions, the effect lines ("Would have hidden 3 of the 40 stories…"), and the rule counts and statuses on Your rules.
- **Why a story is shown.** `internal/rank`.

These sentences can't be translated one fixed text at a time:

- Word order differs between languages. German puts the verb last: "Artikel mit KI über 80 aus jeder Quelle ausblenden."
- Plurals differ. English and German have two forms, Polish has four and Arabic six.
- Quotation marks and list joining differ.

More languages will come, so adding one should not mean writing Go code.

## Options

1. **A Go type per language** that builds each sentence. This gives full control, but each new language needs a developer.
2. **Message files per language** with whole-sentence templates and CLDR plurals, through a maintained library: `github.com/nicksnyder/go-i18n/v2`, the most used Go i18n library, which loads TOML, JSON or YAML and follows the CLDR plural rules.
3. **`golang.org/x/text/message`**. It has plurals, but its catalogs live in Go code or need its own generator, and it has no named template values.

## Decision

**Option 2.** `internal/text` wraps go-i18n. It is framework-free, so `internal/` can use it (ADR 0001).

- **One file per language** in `internal/text/locales/`. `en.toml` is the source; any language without a file, or a message missing from one, falls back to it. A new language is a new file with no code change.
- **Whole-sentence templates with named values** (`{{.Stories}} aus {{.Scope}} {{.Action}}.`), so each language orders the parts its own way. A sentence is assembled from small messages, each of them a template too.
- **Plurals by count** (`t.N("agent.stories", n, nil)`), with the CLDR forms of each language (`one`, `few`, `many`, `other` …).
- **The language's own quotation marks, lists and language names:** `Quote`, `List`, and `LanguageName` (from `golang.org/x/text/language/display`).
- **Rendered in the reader's language when they ask.** The rule explanations, counts and Why are written at request time; the rule counts' cache keeps only the numbers. Stored sentences, meaning agent messages and rule names, are written in the language of the request that made them. The agent's reply job gets that language with the job (`Reply.Language`, `legal.WithLang`). Agent messages stored in English before this change are still shown in German through `legal/messages.go`.
- **The language model still sees English.** `rules.Explain` stays English for the agent's tools.
- **Checks:** `internal/text`'s tests check that every language file has every message of the source, has an `other` form for each plural, and uses no value that the source doesn't pass.

## Consequences

- Adding a language takes a new `locales/<code>.toml`, the language in `internal/legal.Languages`, and German-style texts in the frontend tables and `legal/messages.go`.
- `legal/messages.go` and the frontend's `{en, de}` tables are fixed texts. They work for two languages but would be tedious for many. A later step could move the Go catalog into the same message files, and the frontend into per-language JSON. That is not decided here.
- Still English: the admin overview's warnings and monitor:check's alert emails (operator texts), and label keys (operator taxonomy).
