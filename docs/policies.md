# Policies

What to check in a change, besides correctness. Each section starts with **when** it applies and lists questions to answer with yes, no or "doesn't apply". The `check-policies` skill (`.agents/skills/check-policies/`) reads this file in every code review: say "check policies" to run it on its own.

Add a policy as a new `## Check when …` section with `- ` questions. Keep each question checkable from the diff, the running app or a test, and put the why in a few words where it isn't obvious.

## Check when building and adapting logged out pages

Landing, legal, login and sign-up pages, public recommendation and invite pages, and anything else a guest or a search engine sees.

- Is OpenGraph information shown and accurate (`og:title`, `og:description`, `og:image`, `og:url`, `og:type`), in the page's language, and does a shared link preview look right?
- Does the page have its own `<title>` and meta description, not the app's default?
- Is `<html lang>` right for the page, and is the page readable in both English and German?
- Should search engines see it? Private or per-person pages (invites, a person's recommendations, digest links) send `noindex`; public pages don't.
- Does the page show only what a stranger may see: no reading history, friends or other private data (ADR 0006)?
- Does it work on a phone and with the service worker (no signed-in page cached for a guest)?
- Are the footer's legal links (Impressum, privacy, terms) there and in the page's language?
- Is the first view fast without a signed-in session: no props or requests only a signed-in user needs?

## Check when adding or changing text people read

Any string in a page, component, toast, validation message, email or generated sentence.

- Does every string exist in English and German (`texts = {en, de}` + `useTexts`, `legal.Pick` for toasts, `legal/messages.go` for validation, `internal/text/locales/*.toml` for generated sentences), and does `npm run i18n:check` pass?
- Are dates, times and numbers formatted with `useFormat()`, not by hand?
- Are plurals and sentences built from whole translatable templates, not by gluing words together?
- Does the German use the project's terms and tone (informal *du*, Artikel, Quellen, der Digest, Tarif, Abo, Meldungen)? See `docs/how-to/translations.md`.
- Does the layout still fit with the longer German text, on a phone too?
- Is the text short and plain: one idea per sentence, no jargon or internal names (job, worker, ranking score), buttons named by what they do?
- Do error messages say what happened and what to do next?
- Do emails carry the recipient's language (`Lang`) and the matching footer?

## Check when adding or changing an action or a page load

A handler, a button that posts, a page's props, a job a person waits for.

- Does the action answer quickly? Slow work (fetching feeds, LLM calls, images, mail) goes to a queued job, and the person sees a processing state right away.
- Is the number of queries fixed, not one per row (no N+1)? Are relationships loaded in one query?
- Do new `WHERE`, `ORDER BY` or join columns have an index, and is the query plan checked on realistic data for hot paths (stream, catalogue, admin lists)?
- Are lists paginated or limited, never "load all"?
- Are expensive props that the page doesn't need for its first paint deferred (`inertia.Defer`) or loaded on demand?
- Does the page avoid sending props it doesn't use (smaller payload, nothing private)?
- Does the frontend avoid a new heavy dependency or a large import on a page that doesn't need it (check the built bundle size)?
- Are repeated clicks safe (button disabled while processing, server idempotent), and is a costly action throttled?
- For a change to a hot path: was it measured (test timing, `EXPLAIN ANALYZE`, benchmark) and is the number noted in the PR?

## Check when building or changing UI

Any page or component under `resources/js/`.

- Are common components used and not duplicated? First a design system component from `@ds`, then one of ours in `resources/js/components/`; no near-copy of an existing component or of a block that already exists on another page.
- If a new component was unavoidable: is it on `/dev/components`, styled in `resources/css/components.css` with tokens only, and listed for review?
- If the same markup now appears on two or more pages, was it extracted into one component?
- Are colours, spacing, radii and type from `tokens.css` only (no hex, font sizes, pixel radii, Tailwind colour or spacing utilities, no extra shadows)?
- Are the design system files unchanged?
- Is it usable with a keyboard and a screen reader: labels on inputs, `alt` on pictures, visible focus, buttons for actions and links for navigation?
- Does it have an empty, a loading and an error state where they can happen?
- Does it work on a phone width?

## Check when adding Go code that repeats something

New helpers, services, clients or parsers.

- Does an existing package or helper already do it (`internal/`, `services/`, an official Laravel Go package, a maintained community package)? Our own code only when none fits, with a note why.
- Is the logic in one place, not copied into a second handler, job or command?
- Does nothing under `internal/` import Laravel Go (ADR 0001)?

## Check when touching people's data, friends or ranking

Social features, the stream, recommendations, profiles, exports, admin views.

- Do friends never influence ranking, and does reading stay private (ADR 0006)?
- Can a person only see and change what is theirs or what was shared with them (policy checks on every route, not only hidden buttons)?
- Are secret or private model fields kept out of props and JSON (`json:"-"`)?
- Is new personal data covered by the account export, deletion and the privacy notice?

## Check when adding routes, forms or webhooks

- Is the route behind the right middleware (auth, verified, admin) and does it check the policy for the record?
- Is every input validated (`r.Validate`, `validation.For`), with limits on length and size?
- Is a public or costly endpoint throttled?
- Do webhooks verify their signature?
- Are redirects to user-supplied URLs avoided or checked?

## Check when changing the database

- Is the migration forward-only and safe on a full table (no long lock; `NoTransaction` and a concurrent index where needed)?
- Are existing rows backfilled or given a sensible default?
- Do factories and seeders still match the schema?

## Check when calling an AI model or an outside service

- Does the call go through the existing gateway and budget (`internal/ai`), with the cheapest model that does the job?
- Is there a timeout, a retry limit and a fallback when the service is down?
- Is the cost per user capped (`limits/`), and is the call queued rather than made inline?
- For a change to prompts or scoring: was the eval run (`docs/how-to/eval.md`) and the result noted?

## Check when a change alters how something works

- Is the matching how-to in `docs/how-to/` or `docs/troubleshooting.md` updated?
- Does a notable decision have an ADR in `docs/adr/`?
- Are there tests for the new behaviour (feature tests for routes, direct tests for jobs)?
