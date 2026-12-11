# Phase 8a – Legal pages, accounts, limits, content rules: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-08a-legal-accounts.md`. How-tos:
- new: `docs/how-to/legal.md`, `moderation.md`, `limits.md` and `security.md`;
- updated: `accounts.md` (export, deletion, purge), `admin.md`, `social.md`, `billing.md` and `ingest.md`.

Also new: ADR 0009 "What we fetch and what we show". Architecture §9 (data model) and §10 are updated, and so is `.env.example` (`LEGAL_*`, `AI_DAILY_BUDGET_USD`, `EXPORTS_DISK`). Screenshots are in `docs/planning/results/phase-08a/`.

**No real email was sent.** Local mail went to Mailpit; tests use the mail fake. No model provider and no Mollie were called, live or test.

## The legal drafts: for a lawyer before launch

**None of these texts is legal advice.** Each is a draft, and each source starts with a comment that says so and lists what to check. None may go live before a lawyer (and, for the receipts, a tax adviser) has reviewed it. The operator's data appears nowhere in them: it comes only from `LEGAL_*`, shows as `[LEGAL_NAME is not set]` locally, and production refuses to start without name, address and email.

| Draft | Points to check (also in the file's header comment) |
| --- | --- |
| `resources/legal/{en,de}/impressum.md` | Whether a phone number or another fast electronic contact is needed besides email (§ 5 (1) no. 2 DDG). The § 36 VSBG statement. The wording on AI summaries (Art. 50 (4) AI Act). The § 18 (2) MStV editorial section. The DSA contact point (Art. 11, 12). |
| `resources/legal/{en,de}/privacy.md` | The legal basis named for each purpose. The transfer basis for Anthropic (Art. 46 GDPR or an adequacy decision; check Anthropic's current DPA). Every retention period. The receipts' 8 years (BEG IV; a tax adviser should confirm). The cookie section (§ 25 TDDDG). The invite HMACs under Art. 6 (1)(f). |
| `resources/legal/{en,de}/terms.md` | The liability clause (§§ 307–309 BGB). The minimum age. The notice for changes (§ 308 no. 5 BGB). Termination. Before billing is switched on: the paid terms, the right of withdrawal (§§ 312g, 355, 356 (5) BGB, the model notice) and the cancellation button (§ 312k BGB). |
| `docs/adr/0009-what-we-fetch-and-what-we-show.md` | Seven open questions. Does § 44b UrhG cover summarising for display? Is 200 characters a "very short extract" (§ 87g)? How long may `item_contents` be kept (§ 44b (2))? Is TDMRep plus robots.txt enough opt-out detection? The feed excerpt of reserved sources. |
| `docs/how-to/moderation.md` | Whether NewsGeister qualifies for the Art. 19 DSA exemption (small enterprise), and what still applies (Art. 24 (3)). |
| The moderation emails (`moderation/moderation.go`) | The wording of the statement of reasons (Art. 17 (3) DSA) and of the redress information. |

## What was built

### §1 Legal pages and consent
- **Pages.** `/impressum`, `/privacy` and `/terms`, in German and English, from versioned Markdown with Go templates (`internal/legal`, `legal/`).
  - Retention periods, the excerpt length, the session cookie's name and the billing and AI switches are filled in from code. `TestThePrivacyPolicyQuotesTheRetentionPeriods` checks that the policy and the code agree.
  - The pages are linked from the footer of every page, from every sign-up form and from every email's footer.
- **`LEGAL_*` config.** Name, address and email are required in production; every binary refuses to start without them, and CI checks it. Phone, VAT ID, editorial responsible, supervisory authority, hosting provider and mail provider are optional.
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
  1. `billing.CloseAccount`. It is a no-op while billing is off, but it waits if a subscription is still live.
  2. Every session of the person is deleted.
  3. One transaction deletes or anonymises the person's data:
     - Reports they filed stay, without the reporter.
     - Reports about them keep the snapshot.
     - Receipts stay on an `account_tombstones` row for 8 years from the end of their year.
     - The handle is reserved for everyone for 90 days.
  4. A confirmation goes to the old address.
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
- **Objections.** Each decision takes one objection, through a signed link that is valid for 183 days. An admin upholds or reverses it, and the outcome is recorded and emailed.
- **The admin page.** It has an Objected tab, the deadline state (7-day target) and the history (`report_events`).
- **Data kept.** The reporter's name and address are dropped once they have been told the decision. Reports are deleted 365 days after the last decision.

### §7 What we fetch and show
- **ADR 0009** is marked as needing a lawyer's check.
- **TDM reservation detection.** We read the `tdm-reservation` header, the meta tag and `/.well-known/tdmrep.json`. A reservation in the file is final, so the page is not fetched at all.
- **Reserved sources.** Their items keep the title, the link and a feed excerpt (at most 200 characters). Stored raw HTML is deleted, no text is stored, and no model reads it: enrich, summaries, labels, rescoring, the eval sample and the agent all skip it. `/admin/sources` shows the reservation.
- **Excerpt limit.** `domain.ExcerptLength = 200` everywhere. `TestNoViewShowsMoreOfAnArticleThanAnExcerpt` checks the stream, the agent page, the friends inbox, the public pages and the digest. The agent's answers are cut to quotes of at most 40 characters of a source (`domain.LimitQuotes`).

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

## Decisions taken without the product owner

1. **Periods.**
   - Reports: decide within 7 days (our own target; the DSA says "timely"), objections for 183 days, and reports kept 365 days after the last decision.
   - Receipts: 8 years (BEG IV).
   - Handles: reserved 90 days for everyone after a deletion.
   - Invites: the record that a person invited an address (only its keyed hash) stays until that person deletes their account, so the address never gets a second invite from them.
2. **The objection is built** although Art. 19 DSA exempts small enterprises from Art. 20: it is one form and one admin decision. Art. 21 and 24 are documented as exempt.
3. **A TDM reservation in `tdmrep.json` is final**: we don't fetch the page to look for a header or meta tag that might lift it. That is stricter than TDMRep's own order of precedence.
4. **The daily spend cap defaults to $25** (`AI_DAILY_BUDGET_USD`). When the database can't be read, the cap lets the call through rather than stopping all scoring.
5. **Limit numbers.**
   - Per address: password and email-change links 3 an hour and 5 a day; the address-in-use note 1 an hour and 3 a day; report receipts 3 a day.
   - Per IP per day: 20 sign-ups and 30 password-link requests.
   - Per person per day: 10 verification links, 10 email changes and 3 deletion links.
   - All these are guesses meant to stop floods, not normal use.
6. **The export link needs the owner signed in** as well as the signature, so a forwarded email leaks nothing.
7. **Deletion waits rather than deletes** while a Mollie subscription is still live and billing is off. Billing launches off, so this only matters after it is switched on.
8. **The excerpt is 200 characters**, and the agent's answers keep no run of more than 40 characters from a source. ADR 0009 explains why.
9. **Signed-in screens stay English.** The spec allows it, and only guest pages and their emails are bilingual.
10. **The index fix is a new migration.** I didn't edit `2026_12_26`, even though it isn't on main.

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

## What the product owner should look at

1. **The legal drafts** (the table at the top): a lawyer, and a tax adviser for the receipts' period. Nothing may go live without that review.
2. **`LEGAL_*` values** for production: name, address, email, and the optional ones. Decide whether a phone number is needed.
3. **The DSA size test.** Confirm that the business is a micro or small enterprise (Art. 19). If not, Art. 20–24 apply in full.
4. **ADR 0009's seven questions.** Especially how long full texts may be kept (`item_contents` has no end date) and whether summarising for display is covered by § 44b.
5. **The limit numbers and the $25 daily model budget** (Decisions 4 and 5).
6. **The invites record** is kept until the sender deletes their account (Decision 1). The alternative is to delete it after a period and accept a second invite to the same address.
7. **The 7-day decision target for reports** and who works the admin queue.

## How to test it

1. Run `make start` and `make migrate`, then `make dev`. Start `make worker`: it works the new `privacy` queue.
2. Open http://localhost:8000/impressum, `/privacy` and `/terms`. Switch the language in the footer. The placeholders show while `LEGAL_*` are empty.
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
- Empty per-person directories can stay on the local exports disk after the files are deleted. S3 has no directories.
- The stream ranking benchmark's p95 on a fresh seed is still above its 150 ms target. That is known from phase 3 and not changed here.

## Review findings and fixes
