# Moderation: notices, decisions, statements of reasons and objections

How reports work, and how they meet the notice-and-action rules of the Digital Services Act (DSA). Phase 8a, §6. The legal texts that describe it to people are the terms (section on reports) and the privacy policy; both are drafts for a lawyer (`docs/how-to/legal.md`).

Code: `handlers/reports` (taking a notice), `handlers/notices` (the full form), `moderation/` (the emails), `handlers/adminreports` (deciding), `handlers/objections` (objecting), `internal/store/reports.go` (the records). Tests: `tests/feature/moderation_test.go` and `reports_test.go`.

## Which rules apply to us

| Article | What it asks | Where |
| --- | --- | --- |
| Art. 16 DSA, notice and action | A way for anyone to report illegal content, with the reason, the exact location, an explanation, optionally a name and an email, and a statement of good faith; a confirmation of receipt; the decision, with the means of redress | The notice form and the report dialog; the receipt and decision emails |
| Art. 17 DSA, statement of reasons | When we restrict content: tell the person affected what, why, on which basis (law or terms), the facts, whether automated means were used, and how to object | The statement of reasons email on every hide |
| Art. 20 DSA, internal complaints | An objection to a decision, free of charge, for at least six months, decided by a person | The objection form, linked from each decision |
| Art. 11 and 12 DSA, points of contact | An email address for authorities and for users | The Impressum (`LEGAL_EMAIL`) |

**Art. 19 exempts micro and small enterprises** (fewer than 50 people and at most €10 million turnover, Recommendation 2003/361/EC) from Section 3 of Chapter III, which includes Art. 20 (internal complaints), Art. 21 (out-of-court dispute settlement), Art. 22 (trusted flaggers), Art. 23 (measures against misuse) and Art. 24 (transparency reports). NewsGeister qualifies, so Art. 20 is not required; we built the objection anyway because it is one form and one admin decision. Art. 21 and 24 are not done beyond a mention: the statement of reasons points to certified dispute settlement bodies in general, none is named, and no transparency report is published. Art. 24 (3) still applies: on request, we tell the Digital Services Coordinator (in Germany the Bundesnetzagentur) our average monthly active users. Art. 15 (transparency reports) exempts small enterprises too (Art. 15 (2)). If the business grows beyond a small enterprise, all of this comes back. A lawyer should confirm the size test and these exemptions.

## Reporting

- **Signed-in people** report a friend's note or comment from its menu (the report dialog, `ReportDialog.tsx`). The dialog captures the page's address as the location, asks for a reason, an optional explanation and the good-faith statement, and links to the full form.
- **Anyone**, signed in or not, can use the full form at `/reports/new` (linked "Report content" in every page's footer). It asks for everything Art. 16 (2) lists: the reason, the location (an address on this site; the form fills in the page it came from), an explanation (required here), optionally a name and an email address, and the good-faith statement. Guest pages show it in German or English.
- **Reasons**: illegal content, harassment, spam, other. Illegal content is a notice under the law; the others are breaches of the terms.
- A report of a note or comment keeps a **snapshot** of the text as it was, so the decision can be checked later even if the text changes or the author deletes it. A report of a page (target `page`) keeps the location only.
- **Reporters stay anonymous**: the admin page never shows who reported, and the author is never told.
- **Limits** (`docs/how-to/limits.md`): 5 reports a minute and 50 a day per person or IP (and 10 requests a minute); the confirmation emails to one address, at most 3 a day (keyed hash of the address).

## Emails (`moderation/`)

All go out on the `mail` queue, in German or English: the reporter's in the language of the page they reported from (the switch or `Accept-Language`), the author's in their summary language.

1. **Receipt**: to the reporter, if they gave an address (or have an account).
2. **Decision**: to the reporter: what we decided and why, with a link to object.
3. **Statement of reasons**: to the author when their note or comment is hidden: the text concerned, the decision, the basis (law, with the provision, or the terms, with the section), the facts the admin wrote, that no automated means detected or decided it, and the ways to object (our objection link, an out-of-court dispute settlement body under Art. 21, the courts). It goes once per decision, on the report the admin decided.
4. **Objection outcome**: to whoever objected (with an account): upheld or reversed. After a reversal it says what the content's state is now and, where the objector may object to the new decision, carries the link for it.

**Mail to an address someone typed in carries nothing they wrote.** The notice form takes any address, so its receipt and decision could go to someone who never asked: those mails name the reason (one of our four) and our decision, never the location, the explanation or the name. Mail to an account's address names the page by its path on NewsGeister (`APP_URL` plus the path; no query string, no fragment), or "a note" / "a comment".

A reporter's name and address are deleted from the report once they have been told the decision (`reporter_notified_at`), and from a report still open after 365 days. Each email footer has the legal links.

## Deciding (`/admin/reports`)

- Tabs: **Open**, **Hidden**, **Dismissed**, **Objected** (an objection waiting).
- Each open report shows its **deadline state**: our own target is a decision within 7 days (`moderation.DecideWithin`); the DSA asks for "timely" without a number. Older reports are marked overdue, and the `/admin` warning about open reports says how many are past it.
- **Hide…** (for pages: **Act on it…**) asks for the basis (law or terms), a ground from a fixed list (`moderation.Grounds`) and the facts in the admin's words; these become the statement of reasons. A hidden note or comment shows "Removed by NewsGeister" to everyone. A page notice records the decision; what to do about the page (a story's source, a public recommendation) is done by hand.
- **Dismiss** keeps the content and tells the reporter.
- **A decision is the content's, not the report's.** Deciding one report of a note or comment applies the same decision to every report of it, open or decided (`store.DecideReport`, `decideContent`): each report whose status differs gets it as a new decision, its parties are told as of a first decision, and objections still waiting on those reports are marked `superseded`. Reports that already say the same keep their decision. So a note reported three times is either hidden for all three reports or shown for all three, and the note is hidden exactly when its reports say "hidden". The report card says how many other reports a decision applies to. (We chose this over grouping reports under one content record: it needs no new table, and each notice still gets its own decision email.) A page notice (target `page`) has no content to match and is decided alone.
- The **history** (`report_events`: received, decided, objected, objection decided, with the admin's handle) is under each report.

## Objections

- Each decision email carries a signed link (`/reports/{report}/objection/{party}`), for the reporter or the author, valid for 183 days (`moderation.ObjectionWindow`, Art. 20 (1): at least six months).
- **Each party may object once to each decision** (`report_objections`, unique per report, party and decision number): the reporter's objection doesn't take away the author's, and the author can object only while their content is hidden (there is nothing to object to otherwise). The form says when an objection to this decision is already in.
- An admin decides each objection on the Objected tab: **Uphold** keeps the decision; **Reverse** turns it around for the content, as a new decision on every report of it (decision number + 1). Reversing a hide shows the text again; reversing a dismissal hides it and needs a basis, ground and facts like any hide, so the author gets a statement of reasons with a new objection link. The outcome and the admin's note are recorded and emailed to the objector; everyone else is told the new decision as of a first one. **A new decision can be objected to again**, by either party, within the window of its own link.

## Retention

Reports with their history and objections are kept for 365 days after the last decision on them or on an objection, and never while an objection waits (`domain.RetainReports`), then deleted by the daily purge (`privacy:prune`). A report still open after 365 days loses the reporter's name and address. The person's data export has the reports they filed (with their objections) and the reports about their own content with our decisions (`reports_about_you.json`: the reported text, the reason, the decision with its basis, ground and facts, their objections; never who reported or what the reporter wrote). When an account is deleted, reports it filed stay without the reporter; reports about its content stay with the snapshot (`docs/how-to/accounts.md`).

## Visibility

Moderation adds no visibility: a reported note or comment is still only seen by the people who could see it before (ADR 0006). The admin sees the snapshot, the location and the reason.
