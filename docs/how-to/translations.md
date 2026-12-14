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
- **Emails** carry their language: `notices.Email{Language: ...}` with `notices.Pick`, or a `Language` field picked in `Build`.

## Still English

- Operator texts: the admin overview's warnings and monitor:check's alert emails, the rubric prompt, and logs.
- Label keys, shown humanised as chips on articles and in admin (e.g. "Open source"): they are operator-defined taxonomy.
- Generated sentences: rule explanations (`internal/rules/explain.go`), the agent's quick-answer replies and proposals (`agent/quick.go`), and why a story is shown (`internal/rank/why.go`).
