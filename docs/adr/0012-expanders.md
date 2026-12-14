# ADR 0012: Expanders for digest feeds

Status: accepted · 2026-12-14

## Context

Some feeds aren't feeds of articles. Each entry of a newsletter such as TLDR (`tldr.tech/api/rss/tech`) is an issue: a page that links to fifteen articles on other sites, with sponsors, job ads and the newsletter's own links in between. Read as one article, the issue becomes one long story with a summary of everything, scored as a whole.

We want each linked article as a story of its own, and the sponsors left out. Every newsletter is laid out differently, and layouts change, so the rules per newsletter must be easy to write, try and fix without a deploy.

## Options

1. **CSS selectors in a form** (list selector, link selector, title selector, exclusion list). Simple and safe, but most newsletters need a condition somewhere: "drop links whose title ends in (Sponsor)", "the section name is the nearest h3 before the link". A form grows into a poor language.
2. **A small script per newsletter, run in a sandbox.** Full control over what is kept and why, readable diffs, and a model can write it.
3. **Ask a model for every issue** which links are articles. No rules to keep up, but a model call per issue, a model reading every newsletter, and results that change from run to run.

For option 2, the candidate languages:

- **Starlark** (`go.starlark.net`, maintained by Google, used by Bazel, Buck2 and others): a Python dialect made to be embedded. It is deterministic, has no file, network or clock access unless the host gives it, can be cancelled, and counts its execution steps.
- **JavaScript** (`goja`): familiar, but a much larger surface to sandbox, with no step limit of its own.
- **Lua** (`gopher-lua`): small, but fewer people read it, and a sandbox means removing its standard libraries one by one.
- **Expr languages** (`expr-lang/expr`, CEL): safe, but expressions only, without loops over a page.

## Decision

**Option 2 with Starlark.** An *expander* is a script for the pages that a URL pattern matches. It runs in the pipeline after the page is fetched and before extraction, and returns the links to keep and the links to drop, each with a reason.

- **Sandbox** (`internal/ingest/expand`): no `load`, no clock, no network, no files. The script gets the page as an object with CSS selectors (goquery and cascadia), plus `keep`, `drop` and a `re` module (Go RE2, so no catastrophic backtracking). Each run is limited to `EXPANDER_MAX_STEPS` (10 million) steps and `EXPANDER_TIMEOUT` (2 s), at most 500 results and 50 printed lines. A script's error or a limit fails the run, never the process.
- **The pipeline has the last word** (`ingest.CheckLinks`). It resolves and canonicalises each link and drops links that aren't http(s), repeat an earlier one, point at the page itself, or lead to the digest's own site (by registrable domain, unless the expander allows it). It keeps at most 200 links (`MaxExpandedLinks`). A script can't add an item of another source, or anything but a link with a title, a teaser (2,000 bytes at most) and a section.
- **Kept links become items** of the digest's source, with `parent_item_id`, `digest_section` and `digest_position`, and go through the pipeline like any article: robots.txt, TDM reservations, dedup, scoring. The digest item becomes `expanded`, a terminal state that the stream never shows. A linked article inherits the issue's publication time and falls back to the issue's teaser when its page can't be read, as any item falls back to its feed entry.
- **A digest is never shown as one article.** A source marked as a digest (`sources.is_digest`) whose page no expander matches, whose script fails or which keeps nothing, fails with the reason. Its raw HTML stays for `RAW_HTML_RETENTION_DAYS`, so it can run again once the script is fixed. Three failed or empty runs in a row mark the expander `failing` (health on the admin pages and in the monitor's overview).
- **Versions.** Every save is a new version. Only a version that ran without error in a dry run on a page can be switched on. A dry run reads a stored page or fetches an address, and shows what the pipeline would keep and drop, without writing anything.
- **The assistant** writes or adapts a script on an admin's request: the model (task `expander_draft`) gets the API reference, the worked example, up to three stored pages trimmed to their structure, and the admin's instruction. Each draft is tried on those pages in the same sandbox, and the errors are given back to the model, up to three rounds. The result is saved as a version that isn't switched on, with a warning when it keeps under 90 % of the links that the last good runs kept. The admin reads the diff, tries it and switches it on. At most `EXPANDER_DRAFTS_PER_DAY` (20) drafts per admin a day.

Georg decided the visible parts:

- A story from a digest says "via TLDR Tech" on its tile. The digest's section stays off the tile; it is for admins.
- Readers follow the whole digest. There are no subscriptions to one section.
- A failed expansion holds the issue back rather than showing it as one article.

## Consequences

- A new newsletter takes a source marked as a digest and an expander, written by hand from the example or by the assistant, with no deploy.
- Scripts are code that admins write and run on our workers. The sandbox and the limits keep a bad script to a failed run. Only admins can save, try or switch on a script.
- The assistant sends a stored newsletter page to Anthropic. It refuses pages that reserve text and data mining, as the pipeline does.
- A layout change fails issues and turns the expander `failing`. The admin asks the assistant to adapt the script ("The layout changed"), tries the draft, switches it on and runs the failed pages again.
- `item_expansions` (each run, with the dropped links) and finished drafts are deleted after `RetainExpansionRuns` (30 days) by `privacy:prune`. Versions stay until the expander is deleted.
