# ADR 0005: Store extracted main content

Status: accepted · 2026-12-10 (display of full text pending legal review)

## Context
Signals need the full text. Re-scoring after model or rubric changes, dedup, search and the Morning PDF need it later too.

## Decision
- Store the extracted main content (clean text + minimal HTML) in `item_contents`, separate from the hot `items` table.
- Store raw HTML in object storage with short retention (e.g. 30 days) for re-extraction.
- Record `extractor_version` to allow re-extraction.
- Until legally cleared, the UI shows summary + excerpt + link to the original; full text is used for processing only.

## Consequences
+ Re-scoring, dedup, full-text search and future PDF are possible.
− Storage grows with articles; table can be partitioned by month.
− Showing or distributing full text (app, PDF) is redistribution and needs a legal check (copyright, press publishers' right in DE/EU).
