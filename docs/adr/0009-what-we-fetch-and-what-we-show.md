# ADR 0009: What we fetch and what we show

Status: accepted for launch · 2026-12-11 (phase 8a), pictures added 2026-12-12 · **draft: needs a lawyer's check before launch.** Nothing here is legal advice. It records what the app does and why we think that is within German and EU copyright law. The open questions at the end are what we want a lawyer to answer.

## Context

NewsGeister reads publishers' feeds, fetches the article pages, extracts their text and lets language models read it: to score it (signals), embed it (taste and clustering), summarise it and answer the person's questions about it (the agent). It shows people a tile per story and sends a morning digest. ADR 0005 decided to store the extracted text and to show only a summary, an excerpt and the link "until legally cleared". This ADR is that clearing, as far as we can take it without a lawyer.

The rules that matter:

- **§ 44b UrhG (text and data mining, Art. 4 DSM Directive 2019/790).**
  - Copies of lawfully accessible works may be made for text and data mining (§ 44b (2)).
  - They must be deleted once they are no longer needed for it (§ 44b (2) sentence 2).
  - The use is not allowed when the rightsholder has reserved it (§ 44b (3)). For works available online, the reservation counts only if it is in machine-readable form.
  - Scoring, embedding and summarising an article is, in our reading, text and data mining in the sense of § 44b (1): automated analysis to gain information about patterns, trends and correlations. Whether a summary shown to people is still only TDM is one of the open questions.
- **§§ 87f–87k UrhG (press publishers' right, Art. 15 DSM Directive).**
  - A press publisher has the exclusive right to make its press publications available online for use by information society service providers (§ 87g (1)).
  - Hyperlinks are exempt (§ 87g (2) no. 2), as is "the use of individual words or very short extracts of a press publication" (§ 87g (2) no. 1).
  - The law gives no length for "very short".
- **The articles themselves are works** (§ 2 UrhG). Copying them for people to read, rather than for analysis, needs a licence or an exception. The quotation right (§ 51 UrhG) needs a purpose of our own (discussion, criticism), which a news reader doesn't have.
- **Publishers' pictures** are works too (photographs: § 2 (1) no. 5 or § 72 UrhG). Hotlinking them also sends the reader's address to the publisher's host (see the privacy policy). The Federal Court of Justice (BGH) has held that showing small preview pictures ("Vorschaubilder") of pictures that are freely on the web is not unlawful when the rightsholder put them there without technical measures against it: in *Vorschaubilder I* (29 April 2010, I ZR 69/08) by implied consent ("schlichte Einwilligung"), confirmed in *Vorschaubilder II* (19 October 2011, I ZR 140/10) and, for pictures put online without consent, *Vorschaubilder III* (21 September 2017, I ZR 11/16, after CJEU *GS Media*, C‑160/15). Those were search engines, not news readers.
- **`og:image` and feed pictures** (`<enclosure>`, `media:content`) are what publishers name for previews: the picture they want shown when their article is shared or listed.
- **The W3C TDM Reservation Protocol (TDMRep, Community Group Final Report)** is the machine-readable form many European publishers use for the § 44b (3) reservation. It has three techniques:
  1. `/.well-known/tdmrep.json`, a list of path rules;
  2. the `tdm-reservation` and `tdm-policy` response headers;
  3. `<meta name="tdm-reservation">` and `<meta name="tdm-policy">` in the page.

  Later techniques supersede earlier ones. robots.txt is not a TDM reservation under TDMRep, but we already obey it for every request.

## Decision

### What we fetch

- **Every request** goes out as `NewsGeisterBot/0.1 (+…)`:
  - it obeys robots.txt (RFC 9309, cached per origin);
  - it keeps one request per host at a time and a delay between requests;
  - it sends no cookies and no personal data.

  This was already the case (ADR 0005, `internal/ingest/client.go`).
- **TDMRep** (`internal/ingest/tdm.go`):
  - **The file.** Before an article page is fetched, the origin's `/.well-known/tdmrep.json` is read like any page: same user agent, robots.txt, the host's turn. It is cached per origin for 24 hours, as robots.txt is. Matching works like this:
    - Rules match the URL's path as a prefix; `*` is a wildcard and a final `$` anchors the end, as in robots.txt.
    - The first matching rule wins.
    - A missing (404), forbidden or unparseable file declares nothing.
    - **A server error, a timeout or a network error leaves the reservation unknown** (`ingest.ErrTDMUnknown`): nothing of the page is fetched or stored and no model reads it; the item waits and is tried again with the item job's backoff (30 s, 2 min, 10 min; failed after the fourth error). The unknown state is kept for 2 minutes per origin, so the site isn't asked again for each of its items meanwhile.
  - **A reservation in the file is final for us.** We don't fetch the page to look for a meta tag that might lift it. This is stricter than TDMRep, which lets the page's own metadata supersede the file.
  - **The header and the meta tag.** Otherwise the page is fetched, and its `tdm-reservation` header and then its meta tags (in `<head>`) supersede what the file said:
    - `1` reserves;
    - `0` doesn't;
    - any other value leaves the previous value unchanged (TDMRep: "unset");
    - a redirect to another origin is checked against that origin's file.
  - **A reserved article** is not stored: no raw HTML, no `item_contents` row. If raw HTML of the page was stored before reservations were checked, it is deleted. The item keeps:
    - its title;
    - its link;
    - its feed entry cut to the excerpt length (`items.feed_content`, at most `domain.ExcerptLength` characters);
    - `items.tdm_reserved = true`.
  - **The source** records when a reservation was first found, and the policy link if one was given (`sources.tdm_reserved_at`, `tdm_policy`).
  - **/admin/sources** shows the reservation on the source list, on the source page (with the count of reserved items and the policy link) and on each reserved item.
- **No model reads a reserved article** (`internal/ai/enrich`):
  - enrichment takes it to ready with the language detected from the title (locally), and without signals, embedding, summary, labels or a shadow score;
  - `Summarize`, `Rescore` and `Label` return without a call;
  - it is never sampled for the eval set;
  - the agent gets its title and a note that the text is not available, and no text.

  It shows in the stream unscored, like an item whose scorer gave no answer.
- **Unreserved articles** are processed as before: text stored for scoring, embedding, summarising, clustering and re-scoring; raw HTML kept for `RAW_HTML_RETENTION_DAYS` (30) for re-extraction.

### What we show

Everywhere the app shows an article, it shows its title, our own summary (one or two sentences a model writes in its own words, never a copied sentence) or, without one, **an excerpt of at most `domain.ExcerptLength` = 200 characters** (the "…" included), and the link to the original. It never shows the stored full text:

| Where | What of the article |
|---|---|
| Stream tiles, Saved, the story's page (`/agent`) | title, summary or 200-character excerpt, link (`store.StreamStories`) |
| A friend's or recipient's recommendation | the same tile |
| Public recommendation pages (`/@handle/recommends`) | title, source, date, link, signals: no text, no summary |
| Morning digest | title, summary or 200-character excerpt, link (the same tiles) |
| Recommendation emails | title and link |
| Source previews when adding a source | title and 200-character excerpt (`store.PreviewItems`) |
| The agent's answers | at most 200 characters of an article it read, verbatim (whitespace aside), in all of an answer: passages are kept in order until 200 are used up, the rest is cut and marked "…", so quoting in pieces doesn't get around it; runs shorter than 24 characters are not counted (`domain.LimitQuotes`) |
| Publisher pictures | a small copy we made and serve ourselves (`/img/…`, at most 960 px wide), for the stream's tiles, Saved and the story's page; else generated art. Never in the digest, emails or public pages. See "Pictures" below. |

### Pictures

Since 2026-12-12 a story's tile shows its article's picture again (8a had turned it off), as a preview, not as the article's picture in full:

- **Which picture.** Only the one the publisher names for previews: the feed entry's picture or the page's `og:image`. Never a picture from the article body.
- **How it's fetched.** As every other request: `NewsGeisterBot`, robots.txt obeyed (also for the picture's own host), one request per host at a time, no cookies, the same address checks (no private networks). At most 10 MB, one attempt plus two tries again for server errors, then the generated cover.
- **What we keep.** A re-encoded WebP copy, 480 and 960 px wide, with no metadata (no EXIF, no GPS, no XMP, no captions or credits copied), stored on our disk and served from `/img/<hash>-<width>.webp`. Readers' browsers never contact the publisher, which also keeps the privacy reason of 8a.
- **How long.** `domain.RetainItemImages` = 30 days after the copy was made, or until the item goes, whichever is first (`make prune`). A source's pictures can be turned off on its admin page; its copies are deleted at the next prune.
- **TDM reservation.** An article that reserves text and data mining (TDMRep, above) gets **no picture**. A preview copy isn't TDM, so the reservation doesn't strictly cover it; but a publisher that opts out of machine use is unlikely to want our copy of its picture either, and showing the generated cover costs nothing. It is open question 8.
- **No picture of our own making.** We don't crop to faces, add captions or combine pictures. The only change is the size, a cut of extreme shapes (wider than 3:1, taller than 1:2) to the middle, and the turn the picture's EXIF orientation asks for.

**Why 200 characters.** It is about one or two sentences: enough to recognise the story, too little to replace reading it. It is a product decision, not a threshold from the law. The law ("very short extracts") gives no number. We kept it to a constant so that a lawyer's answer changes one line.

The **admin evaluation pages** (`/admin/eval`) show the stored full text to admins, who need it to label the eval set. That is internal processing for quality control, not making the text available to the public. It is open question 4.

## Consequences

- **Reserved sources work as link lists.** Title, link and a short excerpt; no signals, no summary, no taste matching, no clustering with other sources. The admin page shows which sources these are, so that the product owner can ask a publisher for a licence.
- One more request per origin and day (`tdmrep.json`), within the same politeness rules.
- Items fetched before this phase are not checked again for a reservation. Items still waiting with raw HTML are checked for the meta tag when they are next processed.
- Tests:
  - `internal/ingest/tdm_test.go` covers parsing, matching and precedence;
  - `tests/feature/tdm_test.go` covers the whole path: file, header, meta, precedence, robots.txt, no text, no scores, the admin page and the stream;
  - `tests/feature/excerpt_test.go` covers the excerpt in every view;
  - `internal/domain/quotes_test.go` covers the agent's quotes.

## Open questions for the lawyer

1. Is scoring, embedding and **summarising for display** covered by § 44b UrhG? Or is the shown summary a use of its own (an adaptation, § 23 UrhG, or a use under § 87g)?
2. Is a 200-character excerpt a "very short extract" under § 87g (2) no. 1 UrhG? Is our title + summary + excerpt + link combination a use of the press publication at all?
3. § 44b (2) sentence 2 requires deleting copies once they are no longer needed. We keep `item_contents` with no end date so that items can be re-scored after a rubric or model change. Is that "needed"? Or should we set a retention period (for example 90 days)?
4. Is showing full text to admins for labelling the evaluation set covered? It is internal, a handful of items a day, and kept in `eval_entries.content_snapshot`.
5. Is honouring TDMRep (file, header, meta) plus robots.txt enough as "machine-readable" opt-out detection? Or must we also read reservations in a site's terms of use, `X-Robots-Tag: noai`-style headers or `ai.txt`? We read none of those today.
6. Does sending an unreserved article's text to our model providers (Anthropic, Voyage) for analysis need anything beyond § 44b? Both process it as our processors, and under their API terms neither trains on it.
7. Feed entries: publishers syndicate them for display in feed readers. For a reserved source we still keep the title and a 200-character excerpt of the feed entry. Is that fine?
8. **Pictures.** Is a 480/960 px copy of the publisher's `og:image` or feed picture, shown next to the title and link as a preview, covered by the BGH's *Vorschaubilder* case law (implied consent of a rightsholder who puts the picture online without protection), or does it need § 87g / a licence? Does it matter that we store and serve the copy ourselves (for the readers' privacy) instead of linking to it? Should a TDM reservation also stop the picture, as we decided, or is that unnecessary? Is 30 days a fitting retention?
