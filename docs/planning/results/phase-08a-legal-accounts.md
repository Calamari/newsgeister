# Phase 8a – Legal pages, accounts, limits, content rules: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-08a-legal-accounts.md`. How-tos:
- new: `docs/how-to/legal.md`, `moderation.md`, `limits.md` and `security.md`;
- updated: `accounts.md` (export, deletion, purge), `admin.md`, `social.md`, `billing.md` and `ingest.md`.

Also new: ADR 0009 "What we fetch and what we show". Architecture §9 (data model) and §10 are updated, and so is `.env.example` (`LEGAL_*`, `AI_DAILY_BUDGET_USD`, `EXPORTS_DISK`). Screenshots are in `docs/planning/results/phase-08a/`.

**No real email was sent.** Local mail went to Mailpit; tests use the mail fake. No model provider and no Mollie were called, live or test.

## The legal texts: stubs until the product owner writes them

The product owner writes the Impressum, the privacy policy and the terms before release ("You can add stubs for those pages for now, I'll add them before we release them"). Until then `/impressum`, `/privacy` and `/terms` serve **stubs** in both languages: the title, one line saying the text is still being written, and the operator's contact block from `LEGAL_*`; the Impressum stub links the contact form. Each stub file starts with the marker `stub: true`, and **production refuses to start while any page is a stub** unless `LEGAL_ALLOW_STUBS=true` (staging and the 8b deploy tests only).

The texts drafted in phase 8a are kept, unreviewed and not served, in `docs/legal/drafts/` with a README: starting material the product owner may use or ignore. They are not legal advice. `docs/how-to/legal.md` says where the real texts go, how to remove the marker and how to bump the terms version. The points to keep in mind when writing them are under "What the product owner should look at".

The operator's data still appears nowhere in a text: it comes only from `LEGAL_*`, shows as `[LEGAL_NAME is not set]` locally, and production refuses to start without name, address and email.

## What was built

### §1 Legal pages and consent
- **Pages.** `/impressum`, `/privacy` and `/terms`, in German and English, from versioned Markdown with Go templates (`internal/legal`, `legal/`). Since the fix round they serve stubs (above); the drafts are in `docs/legal/drafts/`.
  - Retention periods, the excerpt length, the session cookie's name and the billing and AI switches are filled in from code. `TestThePrivacyPolicyQuotesTheRetentionPeriods` checks the draft policy against the code, and `TestTheRetentionTableMatchesTheCode` the one list of periods in `docs/how-to/legal.md`.
  - The pages are linked from the footer of every page, from every sign-up form and from every email's footer.
- **`LEGAL_*` config.** Name, address and email are required in production; every binary refuses to start without them, and CI checks it. Phone, VAT ID, legal form, representative, register entry, editorial responsible and their address, supervisory authority, hosting provider and mail provider are optional. Values are trimmed and shown as plain text; `LEGAL_EMAIL` must be one address.
- **Contact form.** `/contact`, linked from the Impressum, mails `LEGAL_EMAIL` with the sender as Reply-To and sends the sender nothing (fix round).
- **Consent.** A required "I accept the terms" checkbox on sign-up by email, through an invite and with a provider. The privacy policy is linked below the box as information. Each account stores `users.terms_version` and `terms_accepted_at`.
- **New terms.** A non-blocking banner shows the change and an Accept button. `CurrentTerms.Blocking` sends people to `/terms` until they accept; it is built, tested and off.
- **Language.** Guest pages are in German and English, chosen by the switch in the footer (`locale` cookie) or by `Accept-Language`.
  - Covered: landing, sign-in, sign-up, password reset, legal pages, invites, opt-outs, unsubscribe, the notice form and the error pages.
  - Signed-in screens stay English apart from the footer.
- **Error pages.** Styled pages for 403, 404, 419, 429, 500 and 503, in both languages (`ErrorCard`).

### §2 Data export
- Settings → "Download my data" queues `privacy.export` on the new `privacy` queue. The job streams a ZIP (a README plus 28 JSON files) to the exports disk.
- The email carries a signed link (`/exports/{id}`). It is valid for 7 days and works for the signed-in owner only; signed out, it redirects to the login.
- The daily purge deletes the file after 7 days. There is one export per 24 hours.
- Other people appear by handle only. A test seeds markers in another person's private data and checks that none of them is in the export. Invites say "an address" and contain none.

### §3 Account deletion
- Settings → "Delete my account" asks for the handle and the password. An account without a password confirms through an emailed link that is valid for an hour.
- The person is signed out at once. The `privacy.delete-account` job then runs right away:
  1. `billing.CloseAccount`. While billing is off, a subscription that still looks live is ended in the database only, and logged for an admin to check at Mollie (fix round; it used to wait, for ever).
  2. Every session of the person is deleted.
  3. One transaction deletes or anonymises the person's data:
     - Reports they filed stay, without the reporter.
     - Reports about them keep the snapshot.
     - Receipts stay on an `account_tombstones` row for 8 years from the end of their year.
     - The handle is reserved for everyone for 90 days.
  4. The export files and the person's `exports/{id}/` folder are deleted.
  5. A confirmation goes to the old address, once.
- An hourly sweep queues again any deletion asked for more than an hour ago whose account still exists, and `/admin` warns about one pending for more than 24 hours (fix round).
- Every foreign key a deletion reaches has an index its cascade can use. The test checks them all, through the cascades, with generic plans. It found one missing: `recommendation_recipients.recommendation_id` had only a partial index (new migration `2026_12_27_000000`).

### §4 Deletion of expired data
- `privacy:prune` runs daily at 03:17. It has 12 steps, and each one logs its count.
- Every period is a constant in `internal/domain/retention.go`, which the privacy policy quotes. `TestTheDailyPurgeDeletesWhatHasExpired` checks what goes and what stays.

### §5 Rate limits
- **Inventory.** `docs/how-to/limits.md` lists every route, command and job that sends mail or calls a model, with its limits and the test that hits each one.
- **New limits:**
  - per IP per day, on sign-ups and password links;
  - per person per day, on verification links, email changes and deletion links;
  - per recipient address, by keyed hash of the address, on password links, email-change links, the address-in-use note and report receipts.
- **A global daily spend cap on model calls** (`AI_DAILY_BUDGET_USD`, default 25). `ai.Gateway.Do` checks it before every call, and every model call goes through the gateway.
- One test per limit.

### §6 Notice and action (DSA)
- **The notice form.** `/reports/new` is open to guests and linked as "Report content" in every footer. It asks for:
  - the reason;
  - the location, captured from the page;
  - an explanation;
  - optionally, a name and an email;
  - the good-faith statement.

  The report dialog on notes and comments asks for the same.
- **Emails.** The reporter gets a receipt and the decision, with a link to object. The author gets a statement of reasons on every hide (basis, ground, facts, no automated means, redress).
- **Objections.** Each party (reporter, and the author when the content is hidden) may object once to each decision, through a signed link that is valid for 183 days; a reversal is a new decision that can be objected to again. A decision applies to every report of the same content (fix round). An admin upholds or reverses it, and the outcome is recorded and emailed.
- **The admin page.** It has an Objected tab, the deadline state (7-day target) and the history (`report_events`).
- **Data kept.** The reporter's name and address are dropped once they have been told the decision. Reports are deleted 365 days after the last decision.

### §7 What we fetch and show
- **ADR 0009** is marked as needing a lawyer's check.
- **TDM reservation detection.** We read the `tdm-reservation` header, the meta tag and `/.well-known/tdmrep.json`. A reservation in the file is final, so the page is not fetched at all.
- **Reserved sources.** Their items keep the title, the link and a feed excerpt (at most 200 characters). Stored raw HTML is deleted, no text is stored, and no model reads it: enrich, summaries, labels, rescoring, the eval sample and the agent all skip it. `/admin/sources` shows the reservation.
- **Excerpt limit.** `domain.ExcerptLength = 200` everywhere. `TestNoViewShowsMoreOfAnArticleThanAnExcerpt` checks the stream, the agent page, the friends inbox, the public pages and the digest. The agent's answers keep at most `ExcerptLength` (200) characters repeated verbatim from each source across the whole answer, however the quotes are split (runs of 24 characters or more are counted; `domain.LimitQuotes`).

### §8 Security
- **Headers.**
  - A CSP with a nonce per request (`'strict-dynamic'`, no `unsafe-inline` for scripts);
  - HSTS in production;
  - `nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, a `Permissions-Policy` with everything off, `frame-ancestors 'none'`, `X-Frame-Options` and COOP.
- **Fonts.** Lexend is self-hosted, and a Vite plugin removes the design system's Google Fonts import.
- **Session cookie.** Secure, HttpOnly and SameSite=Lax in production.
- **Browser check.** `make browser-check` (Playwright) fails on any request to another host and on any CSP violation.

### §9 Design system
- **Phone navigation.** `PhoneNav`: a Menu button with `aria-expanded`; Escape closes it and returns focus. Both shells use it.
- **Mosaic side tiles** put the picture on top below 720px. This now applies to the design system's `Mosaic` too, not only to our `StreamTile`.
- **Styled error pages.**
- **`/dev/components`** now shows PhoneNav, Footer, LanguageSwitch, TermsConsent, TermsBanner, DataExport, AccountDeletion (`AccountData`), ErrorCard, and Mosaic's phone behaviour.

### Commits
`81e0271` legal pages and consent · `5c80c8f` security headers and Lexend · `272893d` export, deletion and purge · `987870b` notice and action · `ec57064` notice form outside the social routes · `7b97e3c` TDM and excerpts · `86daaf2` limits and the spend cap · `4ad4b12` design follow-ups · `6e94df8` the cascade index · `0e7a600` privacy policy: address hashes · `8c971e3` consent, banner and purge tests · `3343564` docs and CI · `3ca4d6b` checkbox label · `5f8c642` browser check path · `68ba00b` notice tests and APP_URL.

Fix round: `a5d008c` deletions and exports · `9b135ac` objections and one decision per content · `3eabb9c` the spend cap · `18749d4` quotes · `ff85787` tdmrep.json · `d58c48e` expired forms and form errors · `2eec2cc` operator data, contact form, `<html lang>`, APP_NAME · `edc7875` stub legal pages · and this result file.

## Decisions taken without the product owner

1. **Periods.**
   - Reports: decide within 7 days (our own target; the DSA says "timely"), objections for 183 days, and reports kept 365 days after the last decision.
   - Receipts: 8 years (BEG IV).
   - Handles: reserved 90 days for everyone after a deletion.
   - Invites: the record that a person invited an address (only its keyed hash) stays until that person deletes their account, so the address never gets a second invite from them.
2. **The objection is built** although Art. 19 DSA exempts small enterprises from Art. 20: it is one form and one admin decision. Art. 21 and 24 are documented as exempt.
3. **A TDM reservation in `tdmrep.json` is final**: we don't fetch the page to look for a header or meta tag that might lift it. That is stricter than TDMRep's own order of precedence.
4. **The daily spend cap defaults to $25** (`AI_DAILY_BUDGET_USD`) and applies only to priced models (fix round). When the spend can't be read, the last value read decides; if none was ever read, the call goes through with a warning.
5. **Limit numbers.**
   - Per address: password and email-change links 3 an hour and 5 a day; the address-in-use note 1 an hour and 3 a day; report receipts 3 a day.
   - Per IP per day: 20 sign-ups and 30 password-link requests.
   - Per person per day: 10 verification links, 10 email changes and 3 deletion links.
   - All these are guesses meant to stop floods, not normal use.
6. **The export link needs the owner signed in** as well as the signature, so a forwarded email leaks nothing.
7. **Deletion ends a live-looking subscription in the database only** while billing is off, and logs it (fix round; it used to wait, which could block a deletion for ever).
8. **The excerpt is 200 characters**, and the agent's answers keep at most 200 characters repeated verbatim from each source in all. ADR 0009 explains why.
9. **Signed-in screens stay English.** The spec allows it, and only guest pages and their emails are bilingual.
10. **The index fix is a new migration.** I didn't edit `2026_12_26`, even though it isn't on main.
11. **Fix round.**
    - **One decision per content item**, rather than grouping reports: deciding one report updates every report of the same note or comment (`moderation.md`).
    - **Quotes are counted in runs of 24 characters**; shorter runs are common phrases as often as quotes.
    - **"Paid" model** means a model with a non-zero price, or an unlisted model of a provider that has prices. Local and free models are never capped.
    - **A deleted address's keyed hash stays 30 days** in the cache, so mail already queued to it is dropped (except the deletion confirmation).
    - **A deleted account's Mollie customer row stays 60 days** without the account, then the purge deletes it.
    - **An unreadable `tdmrep.json` (5xx, timeout) counts as unknown for 2 minutes**; the article waits and is retried, and no model reads it meanwhile.
    - **Old `/@handle/recommends` links lead to the new owner** once a handle is free again after 90 days. This is the product owner's accepted decision (Minor 14), noted in `accounts.md`; no code change.
    - **`APP_NAME` defaults to NewsGeister** rather than being required in production.

## Smoke run results

These were run with the real binaries (`web`, and `worker --queue=mail,privacy`) on the dev database, with Mailpit; the script is `smoke8a.cjs`. A fresh account was used and deleted at the end. **No existing dev user's password was changed.** The three accounts left by aborted runs of the script were deleted afterwards, with their export files.

- Every guest page, in both languages, renders with the switch and the footer. There were no console errors; the only errors were the 404s on purpose.
- **Sign-up.**
  - Without the box, it is refused with "Please accept the terms to create an account."
  - With it, the verification email arrived in Mailpit and its link verified the address.
- **Export.**
  - The email "Your data is ready to download" arrived within 2 s.
  - The link answered 200 `application/zip` (8 KB). Signed out, it gave a 302 to `/login`.
  - The button is then disabled, and the page says when the next export is possible.
- **Phone navigation.** The Menu opens the navigation, and Escape closes it (`aria-expanded=false`).
- **Notice.** A German notice from a guest with an address got the receipt "Wir haben deine Meldung erhalten".
- **Deletion.**
  - After the handle and password, the person lands on `/`, and the email "Your NewsGeister account is deleted" arrives.
  - `/settings` then redirects to the login, and the export file is gone from the disk.
- **`make browser-check`** passed on the guest pages and on the signed-in pages (`/stream`, `/saved`, `/sources`, `/sources/add`, `/rules`, `/friends`, `/agent`, `/stats`, `/settings`): no request to another host and no CSP violation.
- **Found and fixed in the smoke run:**
  - the privacy sentence was part of the checkbox's accessible name (`3ca4d6b`);
  - the browser check loaded the admin-only `/people` (`5f8c642`).
- **Local note.** The MinIO container in this environment has other credentials than `.env`, so the S3 exports disk answered 403. The smoke run used `EXPORTS_DISK=local`. The export job retried and then succeeded on the local disk, as designed.

## Smoke run of the fix round

Real `web` and `worker` binaries built from the fix round, on the dev database (migrated with the two new migrations), with Mailpit, `EXPORTS_DISK=local` and `LEGAL_EMAIL=operator@example.invalid`. The accounts were made for the run and deleted at the end; **no existing dev user's password was changed.** Two aborted runs left four accounts behind; they were deleted with the sweep afterwards.

- **Stubs.** All six pages render the stub with the operator block; `<html lang>` is `en` and `de`. New screenshots `legal-*-{en,de}.png`.
- **Contact form** (guest, German, reached through the Impressum link): the message arrived in Mailpit to `operator@example.invalid` with the guest as Reply-To and the text in it; **0** emails to the guest. Screenshots `contact-form-de.png`, `contact-sent-de.png`.
- **Objection by both parties.** A guest reported a note (204, receipt "We received your report"); the admin hid it (report `hidden`, decision 1); the reporter's and the author's emails each carried an objection link; both objected; `report_objections` holds `author@1, reporter@1`.
- **Deletion with the sweeper.** The author asked for deletion while only the mail queue was worked; the queued `privacy.delete-account` job was then deleted by hand and the request backdated 25 hours. `/admin` showed "1 account deletion has been pending for more than 24 hours…". The sweep queued 1 job; the privacy worker deleted the account (23 ms); **1** confirmation email. A second sweep queued nothing and no second email went out. The admin then deleted their own account the normal way (1 email). The report stayed `hidden` with no author and no reporter address.
- **`make browser-check`** (with `/contact` added) passed on the guest pages and, with a temporary account, on the signed-in pages: no request to another host, no CSP violation. No console errors in the smoke pages.

## Benchmarks

**Deletion and export** (`TestPrivacyBenchmark`, on a temporary database `newsgeister_privacy_bench`, dropped afterwards):
- The database held 2,001 people, 349,610 votes, 520,000 events, 30,500 recommendations and 61,500 comments.
- The person had 50,000 votes, 5,000 read events (and 15,000 impressions), 500 recommendations, 1,000 comments, 200 friends, 1,000 saves and 40 subscriptions.

| | Before the index | After |
| --- | --- | --- |
| Foreign keys a deletion reaches, scanned in their generic plan (table scans discouraged) | 1 (`recommendation_recipients.recommendation_id`) | **0** |
| Deletion, the whole job (target < 5 s) | 1.107 s, 1.118 s | **48, 48, 50, 51 ms** |
| Export to memory (target < 30 s) | | **194–231 ms** (4 runs) |
| Export size | | 0.6 MB zipped; 29 files, 12.1 MB of JSON (`votes.json` 9.1 MB) |
| Export memory (target < 200 MB) | | heap peak 12.9–15.3 MB (17.5 MB with the ZIP itself held for inspection); 44.8 MB allocated in all; process peak RSS 58–63 MB |
| Export to the disk, as the job writes it | | 183–216 ms |

**`/stream` with and without the security headers** (`TestStreamCSPBenchmark`, the stream benchmark's database, alternating rounds): p95 was 139.5 ms with them and 142.0 ms without. That is no regression; the difference is noise.

**Fix round, the reviewer's benchmarks, before → after:**

| | Before (reviewer, `bb640a8`) | After |
| --- | --- | --- |
| `TestReviewPrivacyBench`: export to memory, 3 runs | 172–211 ms, heap peak 11.5–13.5 MB | 187–252 ms, heap peak 10.8–12.6 MB |
| export to the disk | 202 ms | 190 ms |
| deletion `EXPLAIN ANALYZE` | 36–41 ms | 46–51 ms |
| foreign keys reached / with a seq scan | 39 / 0 | 39 / 0 |
| the deletion job (now with the lock, the export folder and the address hash) | 52 ms | 82 ms (target < 5 s) |
| export file left after the deletion | yes (Major 2) | no |
| `BenchmarkReviewGateway` no cap / with cap, 6 runs each | 1.09–2.01 / 1.16–1.58 µs/op, 6 allocs | 1.21–1.91 / 1.11–1.55 µs/op, 6 allocs |

The privacy bench ran on a temporary database `newsgeister_fix_bench` seeded with the reviewer's `bench_seed.sql`, dropped afterwards; the gateway's "before" ran in a worktree of `bb640a8`. The stream-with-and-without-headers p95 was not re-run: the fix round adds no header and no work to `/stream`.

## Checks

- `make lint`: gofmt, go vet, the `internal/` import rule, and frontend lint and format all pass.
- `make test`: all 20 Go packages pass, and so does `tsc --noEmit`.
- `go test -race -count=1` passes on the touched packages: `internal/ai/...`, `internal/ingest`, `internal/domain`, `internal/legal`, `internal/privacy`, `internal/store`, `limits`, `moderation`, `privacy`, `security`, `legal`, `tests/feature`.
- `npm run types:check`, `npm run check` and `npm run build` all pass.
- **Clean checkout** (`git archive HEAD` under `env -i`, no `.env`, a fresh database):
  - `npm ci`, the type check, the lint check and the build pass;
  - `go vet ./...` and `go test -count=1 ./...` pass (20 packages).
  - The first run found a test that assumed `.env`'s `APP_URL`; it was fixed in `68ba00b`.
- **CI's Go steps** were replayed on the clean checkout with only the workflow's environment:
  - "Binaries start" with the new CI-only `LEGAL_*` placeholders: migrate, fetcher, eval, queue ping and worker;
  - "Production refuses a Mollie test key";
  - "Production refuses SMTP to Mailpit";
  - the new "Production refuses to start without the operator's data".
- The temporary databases are dropped. `git status` is clean and everything is pushed.

**Fix round, before → after:**

- **The reviewer's repros** (overlays): before, all 8 reproduced; after, all 8 pass. Two needed adapting to the fixed code: the export repro calls `ExportReady`, which now also returns whether the row was still waiting; the stuck-deletion repro expected the job to fail five times, and it now succeeds at the first attempt. Each Major is also ported as a regression test.
- `make lint`: passes (before: passes).
- `make test`, 3 uncached runs: 20 of 20 packages pass each time, 49–50 s; `tests/feature` 38.8–39.6 s (before: 19 of 20, `TestADecisionTellsTheReportersAndTheAuthor` flaky, feature 41.2 s). The two objection tests also passed 20 runs in a row.
- `go test -race -count=1` on the touched packages (`internal/ai/...`, `internal/domain`, `internal/ingest`, `internal/store`, `mailers`, `tests/feature` and the packages without tests): passes; `tests/feature` 67.0 s (before 73.9 s).
- **CI's Go steps from a clean copy** (`git archive`, `env -i`, a fresh database): gofmt, vet, the import rule, the four binaries, "Binaries start" (with `LEGAL_ALLOW_STUBS=true`), the Mollie, SMTP and operator-data refusals, and `go test -count=1 ./...` (20 packages, feature 40.7 s) pass. The new "Production refuses stub legal pages" step is also in `ci.yml`.
- **Clean `npm ci`** (130 packages), `types:check`, `npm run check` and `npm run build` pass.
- Temporary databases dropped, servers stopped, `go clean -cache`, `git status` clean, pushed.

## What the product owner should look at

**Legal points to keep in mind when writing the texts** (from the reviewer and the fix round; none of this is legal advice, and a lawyer should review the texts):

1. **Impressum (§ 5 DDG).** For a company: legal form, who represents it, register court and number (`LEGAL_FORM`, `LEGAL_REPRESENTATIVE`, `LEGAL_REGISTER`), and the VAT ID if there is one. A second fast way to reach you besides email (the `/contact` form is there; a phone number is optional). The person responsible for editorial content under § 18 (2) MStV and their address (`LEGAL_EDITORIAL_RESPONSIBLE`, `LEGAL_EDITORIAL_ADDRESS`). The § 36 VSBG statement. The DSA single point of contact (Art. 11, 12) and the AI-summary wording (Art. 50 (4) AI Act).
2. **Privacy policy (Art. 13 GDPR).** Controller and contact; whether a data protection officer is needed (§ 38 BDSG, Art. 37 GDPR); purpose and legal basis of each processing, with the legitimate interests named; the recipients (hosting, mail, Anthropic, Mollie); the transfer basis for Anthropic (the EU-US Data Privacy Framework, or the standard contractual clauses as a fallback); every retention period (the list in `docs/how-to/legal.md`); the rights, including the complaint to the supervisory authority; whether giving the data is required; automated decisions (Art. 22); cookies (§ 25 TDDDG); the contact form; receipts kept 8 years without the buyer's email address (a question for the tax adviser, `docs/how-to/legal.md`).
3. **Terms: changes need active acceptance.** A clause that treats silence as acceptance is void against consumers (§ 307 BGB, BGH XI ZR 26/20 of 27 April 2021; § 308 no. 5 BGB). The code never treats silence as acceptance: `users.terms_version` changes only at sign-up with the box ticked and on **Accept** (`TestSilenceNeverAcceptsNewTerms`). Decide what happens to someone who never accepts. Also: liability (§§ 307–309 BGB), minimum age, termination, and before billing the paid terms, the right of withdrawal and the cancellation button (§ 312k BGB).
4. **DSA Art. 14.** The terms must describe, in plain language, any restrictions on what people may post, and how moderation works: the policies, procedures, measures and tools, whether anything is automated, human review, and the internal complaint system (the objections). `docs/how-to/moderation.md` describes what the app does.
5. **DSA size (Art. 19).** Confirm that the business is a micro or small enterprise; if not, Art. 20–24 apply in full.
6. **ADR 0009's seven questions**, especially how long full texts may be kept and whether summarising for display is covered by § 44b UrhG.
7. **Production config.** `LEGAL_*` values, and remove `LEGAL_ALLOW_STUBS` once the texts are written.
8. **Product numbers.** The limit numbers and the $25 daily model budget (Decisions 4 and 5), the invites record (Decision 1), and the 7-day target for reports.

## How to test it

1. Run `make start` and `make migrate`, then `make dev`. Start `make worker`: it works the new `privacy` queue.
2. Open http://localhost:8000/impressum, `/privacy` and `/terms`: stubs, with placeholders while `LEGAL_*` are empty. Switch the language in the footer. Follow the Impressum's link to `/contact` (set `LEGAL_EMAIL` to send).
3. Sign up at `/register`: first without the box, then with it. The verification email is in Mailpit (http://127.0.0.1:8125).
4. In Settings → Your data, press **Download my data**. The email in Mailpit links to the ZIP.
5. Open `/reports/new` signed out, with an email address. The receipt is in Mailpit. As an admin, decide the report at `/admin/reports`; then use the link in the decision email to object.
6. In Settings → Delete my account, type the handle and the password. The confirmation is in Mailpit.
7. Narrow the window below 720px for the Menu button. `/dev/components` shows the new components.
8. Tests: `go test ./tests/feature -run 'Legal|Terms|Export|Deleting|Cascade|Purge|Limit|Moderation|Report|TDM|Excerpt|Security'`.
9. Benchmark: `PRIVACY_BENCH_DATABASE_URL=… go test ./tests/feature -run PrivacyBenchmark -v`, on an empty database.

## Known limitations and follow-ups

- Signed-in screens are English only.
- Art. 21 (dispute settlement) and Art. 24 (transparency reports) are not done, and are documented as exempt.
- `item_contents` of unreserved articles has no retention period (ADR 0009, question 3).
- We don't read reservations in a site's terms or `ai.txt`-style files (ADR 0009, question 5).
- `stats_daily.source_id`, `votes.item_id`, `saves.item_id` and `eval_flags.item_id` have no leading index. These matter only when an item or source is deleted, which nothing does today; they are not on the account-deletion path.
- The stream ranking benchmark's p95 on a fresh seed is still above its 150 ms target. That is known from phase 3 and not changed here.

## Review findings and fixes

The independent review found 4 Majors, 14 Minors and some nits, and reproduced each Major. All are addressed on this branch; each Major's repro is ported as a regression test.

| Finding | Fix | Commit |
| --- | --- | --- |
| **M1** A deletion could get stuck for good (billing off, a stale pending subscription) | Billing off: the subscription is ended locally and logged. An hourly sweep re-queues deletions asked for more than 1 h ago; `/admin` warns after 24 h. Tests: `TestAStalePendingSubscriptionDoesNotBlockADeletion`, `TestTheHourlySweepRetriesAFailedDeletion`, `TestTheOverviewWarnsAboutWaitingDeletions` | `a5d008c` |
| **M2** The export ZIP could outlive the deletion | `ExportReady` checks the row was updated; export and deletion share a per-person lock; the deletion removes `exports/{id}/`; the purge removes orphaned folders. Tests: `TestAnExportFileDoesNotOutliveTheDeletion`, `TestAnExportJobAfterTheDeletionDoesNothing` | `a5d008c` |
| **M3** The spend cap blocked free and local models | Only priced models are capped; `limits.md` fixed. Test: `TestTheDailyBudgetLeavesFreeModelsAlone` | `3eabb9c` |
| **M4** One objection per report, whoever came first | Objections per party and decision (`report_objections`); a new decision opens new objections; one decision per content item, documented in `moderation.md`. Tests: `TestTheReporterObjectingLeavesTheAuthorTheirObjection`, `TestAReversalCanBeObjectedTo`, `TestEveryReportOfTheSameContentHasOneDecision` | `9b135ac` |
| Minor 1: a failed spend read ignored a known overspend | The last value read decides; never read: allow with a warning. `TestAFailedSpendReadKeepsAKnownOverspend` | `3eabb9c` |
| Minor 2: notice mails carried the sender's text | "Where" names only a path on our host, no query or fragment; guest receipts name nothing typed in. `TestAGuestsReceiptCarriesNoTextOfTheirs`, `TestAnAccountsMailNamesThePathOnly` | `9b135ac` |
| Minor 3: `LimitQuotes` could be beaten by chunking | A per-source budget of `ExcerptLength` across the answer; result file's "40 characters" corrected. `TestLimitQuotesCountsEveryPieceOfASource` | `18749d4`, this commit |
| Minor 4: receipts kept the email | `billing_receipts.email` nulled on deletion (and for existing tombstones); the reasoning is a question for the tax adviser in `legal.md` | `a5d008c`, `edc7875` |
| Minor 5: billing rows of a deleted person | Payments, subscriptions and duplicates lose the person; closed customers are purged after 60 days | `a5d008c` |
| Minor 6: reporter details on reports open for ever | The purge clears them after 365 days; the overview counts reports open more than 7 days. `TestOldOpenReportsLoseTheReportersDetails` | `9b135ac` |
| Minor 7: flaky `TestADecisionTellsTheReportersAndTheAuthor` | The statement goes deterministically on the first report; 20 runs pass | `9b135ac` |
| Minor 8: `<html lang>` | The language the page is written in, also on client visits. `TestTheHTMLLangIsThePagesLanguage` | `2eec2cc` |
| Minor 9: "Laravel" as the app name | `APP_NAME` defaults to NewsGeister (mail sender, session cookie). `TestTheAppIsNeverCalledLaravel` | `2eec2cc` |
| Minor 10: handles stored as text | `eval_entries.labelled_by` cleared; the completeness test scans every text column | `a5d008c` |
| Minor 11: unreadable `tdmrep.json` meant "no reservation" | A 5xx or timeout is unknown, cached 2 minutes; the article waits and nothing is stored or sent to a model. `TestAServerErrorLeavesTheTDMFileUnknown`, `TestAnUnknownTDMFileKeepsTheArticleWaiting` | `ff85787` |
| Minor 12: the export lacked previous handles | `previous_handles.json` | `a5d008c` |
| Minor 13: orphaned export files | See M2 | `a5d008c` |
| Minor 14: old `/@handle/recommends` links reach a new owner after 90 days | Accepted product decision; noted in `accounts.md` and Decisions | this commit |
| Nit: `LEGAL_*` values | Trimmed; empty or a literal `\n` is unset; `LEGAL_EMAIL` validated; shown as plain text with the address's lines. `TestTheOperatorsDataIsPlainText`, `TestProductionRefusesBlankOrBrokenLegalValues` | `2eec2cc` |
| Nit: a second confirmation mail | Sent once per account. Smoke run: 1 email after two sweeps | `a5d008c` |
| Nit: mail jobs to deleted accounts | Dropped by every mailer, except the confirmation. `TestMailToADeletedAccountIsDropped` | `a5d008c` |
| Nit: the spend read | 2 s timeout, no lock held during the read. `TestASlowSpendReadDoesNotStallOtherCalls` | `3eabb9c` |
| Nit: CSRF failure page | 419, the styled Error page in the page's language. `TestAnExpiredFormShowsTheErrorPage` | `d58c48e` |
| Nit: form errors | `aria-invalid`, `aria-describedby` and `role="alert"` (`TextInput`, `TextArea`) | `d58c48e` |
| Legal additions | Optional `LEGAL_FORM`, `LEGAL_REPRESENTATIVE`, `LEGAL_REGISTER`, `LEGAL_EDITORIAL_ADDRESS`; the `/contact` form; reports about one's own content in the Art. 15 export (`reports_about_you.json`); silence is never acceptance (`TestSilenceNeverAcceptsNewTerms`) | `2eec2cc`, `9b135ac` |
| Change of plan: legal texts | The product owner writes them: stub pages, production refuses stubs without `LEGAL_ALLOW_STUBS`, drafts moved to `docs/legal/drafts/`; the text-only additions (Anthropic transfer, receipts, DPO, lawyer note) dropped; the legal points listed under "What the product owner should look at" | `edc7875` |

### Accepted by the coordinator after the fix round

- **The legal pages are stubs, at the product owner's request (2026-12-11).** The product owner writes the Impressum, privacy policy and terms before release. Production refuses to start with a stub unless `LEGAL_ALLOW_STUBS=true` (staging only). The unreviewed drafts in `docs/legal/drafts/` are starting material, not legal advice.
- **Art. 21 (out-of-court dispute settlement) and Art. 24 (transparency reports) DSA are not built.** If the business is a small enterprise, Art. 19 exempts it. The product owner confirms this with the lawyer.
- **Old `/@handle/recommends` links pass to the new owner** once a deleted handle is released after 90 days. All of the old owner's recommendations are deleted, so nothing of theirs shows. Accepted.
- **Receipts are kept for 8 years without the email address** (§ 147 AO, § 14b UStG after BEG IV). A tax adviser confirms this before billing is switched on.
- **The limit numbers and the $25 daily budget for paid models** are first guesses, listed in `docs/how-to/limits.md`. Revisit after launch traffic.
- **Stream p95 on a fresh seed** is still the phase 3 tail; phase 8b sets `GOGC` in the deployment and measures under load.
