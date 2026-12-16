# Translations

Every screen is in English and German (informal "du"); only the local dev pages (`resources/js/pages/Dev/`, `legal.EnglishOnly`) are English. The language is the footer switch's `locale` cookie, else `Accept-Language`, else English (`legal.Locale`).

## Screens

Each page and component keeps its texts in a table next to the code:

```tsx
const texts = {
    en: { save: 'Save', saved: (n: number) => `${n} saved` },
    de: { save: 'Speichern', saved: (n: number) => `${n} gespeichert` },
};

const t = useTexts(texts); // from lib/i18n
```

- `useTexts` requires the same keys in `de` as in `en`, so a missing German text fails `npm run types:check`.
- Dates, times, numbers and euros come from `useFormat()` (`lib/format.ts`), which writes them the German way on German pages.
- Some design system components have English built in (DailyBars, SignalCompare, ProposalOption, Composer). Screens use our own versions instead: `PeriodBars`, `SignalComparison`, `ProposalChoice` and `AgentComposer`.
- `npm run i18n:check` (also in CI) finds English left in JSX: text, string attributes such as `label`, `title`, `placeholder` and `aria-label`, and string literals shown as children. Brand words, paths and URLs are allowed; mark a deliberate exception with an `i18n-ignore` comment on the line.

Words used so far: Quellen, Artikel (stories), Stream, Freunde, Einstellungen, Gemerkt, Statistik, Regeln, Agent, Digest (der Digest), Tarif, Abo, Meldungen, Fakten / Hype / KI.

## Server texts

- **Toasts and props** a handler writes: `legal.Pick(r, en, de)`. `TestEveryToastIsInBothLanguages` fails on a bare English toast.
- **Validation messages** (the framework's, `rule.X.Message(...)`, `web.Invalid`, rate limit messages) and errors from packages that don't know the request (domain errors, the agent's stored notices, the source discovery job): written in English and translated by the catalog in `legal/messages.go`. `legal.TranslateErrors` (the app's `web.Errors.Render`) translates validation errors before they are shown; `legal.Translate(ctx, message)` translates one message. Add the German for a new message there; `TestEveryValidationMessageHasGerman` checks the messages the handlers write.
- **Generated sentences** (rule explanations, the agent's quick answers and proposals, effect lines, rule counts, Why) come from message files in `internal/text/locales/` (`en.toml` is the source), through `text.In(lang)`: `T(id, data)` for a template, `N(id, count, data)` for a plural, plus `List`, `Quote` and `LanguageName`. Add the message to `en.toml` and every other file; `internal/text`'s tests check that they match. ADR 0011 explains why.
- **Labels** have their title and description per language in `label_translations`. English is the label's own `title` and `description`. A model translates new labels (`jobs.TranslateLabel`, daily `labels:translate`), and admins correct them on the label's admin page. Read titles with `store.LabelTitles(lang)` or `rules.Names`, never from the key. ADR 0013 explains why.
- **Emails** carry their language: `notices.Email{Language: ...}` with `notices.Pick`, or a `Language` field picked in `Build`.

## Still English

- Operator texts: the admin overview's warnings and monitor:check's alert emails, the rubric prompt, and logs.
- Label keys (only in rules' JSON and admin); article types other than in German, from the frontend table.

## Adding a language

1. Copy `internal/text/locales/en.toml` to `<code>.toml` and translate it, with the language's CLDR plural forms.
2. Add the language to `Languages` in `internal/legal`, the frontend's `{ en, de }` tables (the `Locale` type in `lib/i18n.ts`), `localeTag` in `lib/format.ts`, and the catalog in `legal/messages.go`.
3. After deploying, run `laravel labels:translate` (or wait for the daily run) so that a model translates every label. Check the seed labels' texts on `/admin/labels` and correct them where needed.
