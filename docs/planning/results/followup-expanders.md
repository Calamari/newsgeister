# Follow-up – Expanders for digest feeds: result

Design: ADR 0012. How-to: `docs/how-to/expanders.md`. Updated: `architecture.md` (§4.1, §5, §9), `ingest.md`, `admin.md`, `deploy.md`, `.env.example`.

**No model was called.** The assistant is tested with the fake writer (`AI_FAKE`), and the pipeline against `httptest` sites. The worked example is tested on a made-up issue (`internal/ingest/expand/testdata/digest.html`), not on a copy of TLDR.

## What was built

- **Sandbox** `internal/ingest/expand`: Starlark (`go.starlark.net`) with a page API on goquery and cascadia, `keep`, `drop` and `re` (RE2). Limits are steps, time, results and printed lines. `TrimHTML` cuts a page down to its structure for the model.
- **Pipeline** `internal/ingest/expansion.go`:
  - It matches expanders by pattern and source and runs them on the fetched page or the feed entry.
  - `CheckLinks` checks what a script returned.
  - Kept links become child items in one transaction with the run record and the issue's `expanded` state.
  - A digest issue never falls back to its feed entry.
  - Three failed or empty runs in a row turn an expander `failing`, or `empty` when the last kept nothing.
- **Admin**:
  - `/admin/expanders` lists the expanders and creates new ones.
  - `/admin/expanders/{id}` has four tabs:
    - Script: settings, versions, the editor and Switch on.
    - Try it: dry runs.
    - Runs: paginated, with links and drop reasons, and Run failed pages again.
    - Assistant.
  - The source page has **Mark as digest** and the source's recent expansions.
- **Assistant**: `expanders.WriteDraft` runs as the `expanders.draft` job on the `discovery` queue. It tries each draft in the sandbox for up to 3 rounds and warns when the draft keeps fewer links than the last good runs.
- **Tiles**: an article from a digest shows "site via Digest" (`StreamStory.via`).
- **Prune**: `privacy:prune` deletes runs and finished drafts after 30 days.
- **Found on the way**: gift-link tokens (`accesstoken`, `unlocked_article_code`, `pwapi_token`) are now stripped from canonical URLs.

## New components, for review

The design system has nothing for code, so these are our own, in `resources/js/components/` and on `/dev/components`:

- `CodeArea`, `CodeBlock`, `ScriptDiff` (`Code.tsx`): a script editor (the TextArea field with code lines), read-only code or output on a sunken block, and a line diff. The diff marks added lines in `--status-ok` and removed lines in `--status-warn`.
  - **Deviation:** `.app-code` uses the system monospace stack (`ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`). `tokens.css` has no monospace family, and code in the text face can't be read.
  - The diff comes from the `diff` package (jsdiff).
- `ExpanderSettingsFields` (`ExpanderSettings.tsx`): the expander's fields, shared by the new-expander form and the Script tab.
- `ExpanderStatus` (`SourceStatus.tsx`): the expander's health as a StatusBadge.

## Tests

- `internal/ingest/expand`: the example, the page API, 12 script errors and limits, `Check`, `TrimHTML`.
- `internal/ingest`: patterns, matching order, `CheckLinks`.
- `tests/feature/expanders_test.go`: the pipeline end to end, entry input, the three ways an issue fails, health, no feed fallback, and the tile's "via".
- `tests/feature/admin_expanders_test.go`:
  - create, and the pattern check;
  - a version must be tried before it is switched on;
  - the dry run's result;
  - the assistant writes a draft that isn't switched on;
  - Mark as digest;
  - the prune.
