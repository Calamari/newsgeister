# Phase 8a – Launch readiness: legal pages, accounts, limits, content rules (spec)

**Goal:** everything a person or a regulator can ask of the app before it opens to the public in Germany:
- the legal pages, and consent at sign-up;
- data export and account deletion;
- rate limits wherever a person can make us send mail or call a model;
- reports that meet the notice-and-action rules;
- stored content shown within the law;
- no request to a third party just by opening a page.

Phase 8 is split in two, each with its own PR. Operations (deployment, backups, monitoring, mail provider webhooks, the load check) is phase 8b.

**Read first:**
- `AGENTS.md`;
- `docs/planning/plan.md` (phase 8 and its carried-over list);
- ADR 0005 (store main content), ADR 0006 (social graph and visibility), ADR 0008 (billing);
- `docs/how-to/accounts.md`, `social.md`, `digest.md`, `billing.md`, `mail.md`, `admin.md`;
- `internal/policy`, the reports flow (`handlers/reports`, `handlers/adminreports`), the `limit_uses` ledger;
- `routes/web.go` (the throttles);
- the design system README and `/dev/components`.

**Ground rules:**
- The texts are drafts for a lawyer to check. Every legal page says so in a comment in its source, and the result file lists them under "what the product owner should look at". Never present a draft as legal advice.
- Never invent the operator's personal data. Name, address, email, phone and VAT/tax status come from config (`LEGAL_*`). Production refuses to start without the required ones. Locally they show clearly as placeholders.
- No new third-party requests from the browser. No analytics, no tracking cookies, no cookie banner (only strictly necessary cookies; document which ones and why in the privacy policy).

## 1. Legal pages and consent
- **Pages** (guest-reachable, in German and English, linked from the footer of every page, the sign-up form and every email's footer):
  - `/impressum` (§ 5 DDG, § 18 MStV for the editorial parts such as summaries; contact point under Art. 11 and 12 DSA);
  - `/privacy` (Art. 13 GDPR): controller; purposes and legal bases per processing (account, stream and scoring, agent, social, invites with hashed addresses, digest, billing when it is on, logs, backups); processors and recipients (hosting, mail provider, Anthropic with the transfer basis, Mollie once billing is on); retention per data type; rights; the supervisory authority; the cookies used;
  - `/terms`: what the service is; the free and paid plans (paid only once billing is on; the page says so through the same switch); rules for content and conduct; how reports and moderation work; liability as far as German law allows; termination; changes to the terms with notice.
- **Config:** `LEGAL_NAME`, `LEGAL_ADDRESS`, `LEGAL_EMAIL` required in production; `LEGAL_PHONE`, `LEGAL_VAT_ID`, `LEGAL_EDITORIAL_RESPONSIBLE` optional. Texts live as versioned Markdown or TSX under `resources/`, not in the database.
- **Consent at sign-up:** a required checkbox "I accept the terms" with links to the terms and the privacy policy (privacy is information, not consent; word it so). Store `terms_version` and `terms_accepted_at` per user, also for social sign-up and for invite sign-up.
- **New terms version:** people who accepted an older version see a non-blocking banner with the change and an "accept" button. Blocking is only required for a change to the paid terms; build the mechanism, don't block now.
- **Language:** guest pages (landing, login, sign-up, legal pages, opt-out, unsubscribe) in German and English, chosen by `Accept-Language` with a switch. This closes the "guest navigation is English only" issue from phase 7.

## 2. Data export
- Settings → "Download my data". It queues a job that writes one ZIP (JSON files plus a README explaining each file) to storage:
  - account (handle, email, plan, settings, terms acceptance);
  - sources and subscriptions, rules and agent conversations, votes, saved items, read and open history, stats;
  - friends (handles only), friend requests, blocks, recommendations sent and received (other people as handles only), the person's own comments, reports they filed (without the reported content's other authors);
  - invites they sent (recipient addresses are only stored as a keyed hash, so the export says so and contains no addresses);
  - digest settings and sends; billing customer, subscriptions, payments and receipts.
- The person gets an email with a signed link valid for 7 days. The file is deleted after 7 days. One export per 24 h per person.
- Never another person's email address, never another person's private data.

## 3. Account deletion
- Settings → "Delete my account": re-enter the password (or confirm by email for social-login accounts) and type the handle.
- Deletion runs in a queued job, right away. Order:
  1. `billing.CloseAccount` (cancels at the provider when billing is on, refunds per ADR 0008; a no-op when billing is off);
  2. log the person out everywhere;
  3. delete or anonymise every row. Comments, recommendations, friend edges, invites, votes, rules, agent history, digest data, sessions: deleted. Reports they filed: kept with the reporter removed. Reports about them: kept for the moderation record, with the snapshot. Billing receipts: kept for the legal retention period, linked to a tombstone, not to the deleted person (document the period and the basis);
  4. send a confirmation email to the old address.
- Add the indexes the cascades need (every foreign key to `users` that a delete scans). Test that deleting a user with a realistic amount of data finishes in under 5 s.
- The handle is blocked from reuse for 90 days.
- The privacy policy states what is kept and why.

## 4. Deletion of expired data
- A daily scheduled command deletes:
  - expired and unused invites, and opt-out entries per their documented retention;
  - expired exports;
  - expired sessions and password reset tokens;
  - `schedule_runs` and other bookkeeping beyond their window.
- Each retention period is written once (a Go constant or config) and quoted in the privacy policy from the same source, or by a test that checks both agree.

## 5. Rate limits
- List every route, command and job that can make us send an email or call a model, with its current limit. Put that list in `docs/how-to/limits.md`.
- Add what's missing. Per person and per IP where both matter; per recipient address for mail (keyed hash, never the address); global daily caps for model spend already exist (phase 4); check that every model call goes through them.
- Every limit has a test that hits it.

## 6. Reports and the notice-and-action rules
- Check the reports flow against Art. 16 and 17 DSA (and Art. 20 where it's cheap; small enterprises are exempt):
  - **Notice:** reason, where (the link is captured automatically), an explanation, optionally the reporter's name and email, and a good-faith statement. A guest can report public pages.
  - **Confirmation** of receipt to the reporter when they gave an address, and of the decision.
  - **Statement of reasons** to the affected person when content is removed or an account is limited: what, why, on which basis (law or terms), whether it was automated, and how to object.
  - **Objection:** the affected person can object once per decision; an admin decides again; the outcome is recorded.
- Admin reports page shows the deadline state and the history. All of this stays friend-scoped as today: no new visibility.
- Write `docs/how-to/moderation.md`.

## 7. Stored content within the law
- Read § 44b UrhG (text and data mining) and § 87f UrhG / Art. 15 DSM Directive (press publishers). Write ADR 0009 "What we fetch and what we show", clearly marked as needing a lawyer's check:
  - **Fetching:** we already respect robots.txt. Also honour machine-readable TDM reservations: the `tdm-reservation` HTTP header and meta tag, and `/.well-known/tdmrep.json` (TDMRep). A source with a reservation is fetched for the feed entry and link only: no full-text storage, no model calls on its text. Show this on the source in `/admin/sources`.
  - **Showing:** check every place the app shows stored text (stream cards, item page, digest, public pages, recommendations, agent answers). Show the title, our own summary, a short excerpt (a constant, default 200 characters), and the link. Never the full stored text. Note what the excerpt length is based on.
- Tests for the reservation detection and for the excerpt limit in every view.

## 8. No third-party requests, security headers
- Self-host Lexend (WOFF2, the weights in use, with its OFL licence) and remove any Google Fonts request.
- Add a Content Security Policy without `unsafe-inline` for scripts (Inertia and Vite in production need a nonce or hashes; the dev server may relax it), `Strict-Transport-Security` in production, `X-Content-Type-Options`, `Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy`, and `frame-ancestors 'none'`.
- A test loads every guest page and the main signed-in pages in Playwright and fails on any request to another host.
- Session cookie `Secure`, `HttpOnly`, `SameSite=Lax` in production; check it.

## 9. Design-system follow-ups
- Collapsed phone navigation in `AppShell`.
- Side tiles in `Mosaic`.
- Styled error pages (404, 419, 429, 500, 503) in both languages.

## Tests
- Every legal page renders in both languages, without placeholders in production config, and production refuses to start without `LEGAL_NAME`, `LEGAL_ADDRESS`, `LEGAL_EMAIL`.
- Sign-up without the checkbox fails; all three sign-up paths store the version.
- Export: contains the person's data, no other person's email or private data (seed a marker in another person's private data and check it's absent), link expiry, one per 24 h.
- Deletion: every table is checked after deletion (a test lists all tables with a `user_id`-like column and fails on a new one that isn't handled); receipts survive without a link to the person; the handle can't be reused; `billing.CloseAccount` is called.
- Limits from §5. Notice-and-action flow from §6. TDM reservation and excerpt limit from §7. No third-party requests from §8.

## Benchmarks
- Deleting a person with 50k votes, 5k read events, 500 recommendations and 1k comments: under 5 s, and no table scan (`EXPLAIN` the cascades).
- Exporting the same person: under 30 s, memory under 200 MB.
- No regression on `/stream` p95 from the CSP nonce and headers middleware.
