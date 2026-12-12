# Legal pages, consent and the operator's data

The Impressum, the privacy policy and the terms; the consent at sign-up; the banner for new terms; the language of the guest pages. Phase 8a, §1.

> **The served texts are stubs.** The product owner writes the real Impressum, privacy policy and terms before release. Until then each page shows its title, one line saying the text is still being written, and the operator's contact block from `LEGAL_*`; the Impressum also links the contact form. Production refuses to start while any page is a stub, unless `LEGAL_ALLOW_STUBS=true` (staging and deploy tests only).
>
> Unreviewed drafts from phase 8a are in `docs/legal/drafts/` (see its README): starting material to use or ignore, not legal advice.

## Where things are

| What | Where |
| --- | --- |
| The texts (Markdown with Go templates) | `resources/legal/{en,de}/{impressum,privacy,terms}.md` (stubs for now) |
| Unreviewed drafts | `docs/legal/drafts/{en,de}/`, not served |
| Rendering, the terms version, the language match | `internal/legal` (framework-free), `legal/` (requests, config, the banner, `RequireTerms`) |
| The operator's data | `LEGAL_*` in `.env`, read by `services/legal.go` |
| Retention periods | `internal/domain/retention.go`, listed under [Retention periods](#retention-periods) |
| Pages | `/impressum`, `/privacy`, `/terms` (`handlers/legalpages`, `Legal/Show.tsx`); the contact form `/contact` (`handlers/contacts`, `Contact/Show.tsx`) |
| Tests | `tests/feature/legal_test.go`, `terms_test.go` |

The pages are linked from the footer of every page (`Footer.tsx`), from the sign-up forms (`TermsConsent.tsx`) and from the footer of every email (the mail layout).

## The operator's data (`LEGAL_*`)

The app never makes up who runs it. Every fact about the operator comes from config:

| Variable | |
| --- | --- |
| `LEGAL_NAME` | Required in production. The person or company. |
| `LEGAL_ADDRESS` | Required in production. A postal address; write line breaks as `\n`. |
| `LEGAL_EMAIL` | Required in production. Also the DSA point of contact (Art. 11 and 12), and where the contact form's messages go. Must be one plain address, in every environment. |
| `LEGAL_PHONE` | Optional. |
| `LEGAL_VAT_ID` | Optional (none for a Kleinunternehmer). |
| `LEGAL_FORM` | Optional, for a company: the legal form (GmbH, UG (haftungsbeschränkt), e. K.), shown after the name. |
| `LEGAL_REPRESENTATIVE` | Optional, for a company: who represents it (the managing directors). |
| `LEGAL_REGISTER` | Optional, for a company: the register court and number (Amtsgericht Berlin-Charlottenburg, HRB 12345). |
| `LEGAL_EDITORIAL_RESPONSIBLE` | Optional: the person responsible under § 18 (2) MStV. |
| `LEGAL_EDITORIAL_ADDRESS` | Optional: that person's address, if it isn't `LEGAL_ADDRESS`. |
| `LEGAL_SUPERVISORY_AUTHORITY` | Optional: the data protection authority of the operator's federal state, named in the privacy policy. |
| `LEGAL_HOSTING_PROVIDER`, `LEGAL_MAIL_PROVIDER` | Optional: the processors named in the privacy policy. |

- Every value is trimmed, line by line; a value that is empty after that (only spaces, or a literal `\n`) counts as unset.
- **Production refuses to start** (web, worker, every binary) without `LEGAL_NAME`, `LEGAL_ADDRESS` and `LEGAL_EMAIL`, and the error says which are missing. Any environment refuses a `LEGAL_EMAIL` that isn't one plain address. A value that isn't set is left out of the pages.
- The values are **plain text**: the pages escape them, so a `*`, `_`, `[` or `#` shows as typed and never becomes Markdown; the lines of an address stay separate lines.
- **Everywhere else** an unset value shows as a visible placeholder, `[LEGAL_NAME is not set]`, so nobody mistakes a local page for the real one.
- `APP_NAME` names the app in the texts, the emails and the session cookie. Unset, it is NewsGeister (`services.ConfigureApp`), never the framework's "Laravel".
- CI's "Binaries start" job runs the binaries as production and sets CI-only placeholder values (`.github/workflows/ci.yml`).

## Writing the real texts

1. Write each page in `resources/legal/en/` and `resources/legal/de/` (`impressum.md`, `privacy.md`, `terms.md`). You may start from `docs/legal/drafts/`, or not.
2. Remove the stub marker, the three lines at the top of the file:
   ```
   ---
   stub: true
   ---
   ```
   No other front matter is allowed: a file that starts with `---` but isn't the marker fails to render. The first `# ` heading is the page's title.
3. When all six files are written, production starts without `LEGAL_ALLOW_STUBS`; remove that variable from the production environment (CI's steps can keep it, and its "Production refuses stub legal pages" step passes once no stub is left). `legal.Stubs` lists what is still a stub, and the startup error names them.
4. For the terms, also give them a new version (below), so everyone who accepted the stub's version is asked to accept the real terms.

## Changing a text

Edit the Markdown in both languages. The templates get: `.AppName`, `.Operator.*`, `.BillingOn` and `.AIOn` (sections that only apply while billing or the model provider is on), `.Terms.Version`, `.Retain.*` with the `period` and `years` functions (`{{period .Retain.Invites}}` renders "30 days" or "30 Tage"), `.ExcerptLength` and `.SessionCookie`. Raw HTML is not passed through. A missing key fails the render, and `TestEveryLegalPageRendersInBothLanguages` catches it.

**Retention periods** are never typed into the policy: write `{{period .Retain.Exports}}` and so on, which come from `internal/domain/retention.go`, the constants the purge (`privacy:prune`) reads. `TestThePrivacyPolicyQuotesTheRetentionPeriods` checks the draft quotes them; point it at `resources/legal` once the real privacy policy is written.

## Retention periods

The one list of how long NewsGeister keeps what. The purge (`privacy:prune`) reads the constants in `internal/domain/retention.go`; `TestTheRetentionTableMatchesTheCode` fails when this table and the code disagree, so change both together. The privacy policy must quote these periods (the draft does, through `.Retain.*`).

| Constant | Period | What |
| --- | --- | --- |
| `RetainAgentConversations` | 30 days | Agent conversations, after the last message |
| `RetainInvites` | 30 days | Unused invites (token and address hash) |
| `RetainLimitUses` | 1 day | Uses of the daily limits |
| `RetainExports` | 7 days | A data export, after it is ready |
| `RetainPasswordResets` | 1 hour | Password reset links |
| `RetainDigestSends` | 90 days | Records of morning digests |
| `RetainDigestLinkHits` | 1 day | Hits on the digest's story links |
| `RetainRawHTML` | 30 days | Fetched raw HTML (the default of `RAW_HTML_RETENTION_DAYS`) |
| `RetainItemImages` | 30 days | The small copies of articles' pictures the stream shows, and the record of a picture that couldn't be used (ADR 0009) |
| `RetainBillingEvents` | 30 days | Mollie's notices of payments |
| `RetainFailedJobs` | 30 days | Failed jobs |
| `RetainScheduleRuns` | 30 days | Records of scheduled runs |
| `RetainEvalFlagReaders` | 30 days | Who flagged a score as wrong |
| `RetainGoneAddresses` | 30 days | The keyed hash of a deleted account's address, which stops mail to it |
| `RetainClosedBillingCustomers` | 60 days | A deleted account's Mollie customer, without the account |
| `RetainDeletedHandles` | 90 days | A deleted account's handle, reserved for everyone |
| `RetainReports` | 365 days | Reports and decisions after the last decision; a reporter's name and address at most this long |
| `RetainLogs` | 14 days | Server logs |
| `RetainBackups` | 217 days | Database backups: 7 daily, 4 weekly and 6 monthly are kept, so the oldest is at most 7 months old (docs/how-to/backups.md) |
| `RetainMailWebhooks` | 7 days | The ids of the mail provider's bounce and complaint calls (to refuse one that comes twice) |
| `RetainReceiptYears` | 8 years | Receipts, from the end of the year they were issued in |

Sessions end after `SESSION_LIFETIME` minutes without activity (config, not a constant).

An address that hard-bounced or complained is kept as a keyed hash (`email_bounces`), like the opt-outs from invites, for as long as the app runs: it keeps the app from mailing an address that doesn't exist or asked not to be mailed. The person clears a bounce in Settings ("Try my address again"), an admin on `/admin/people` ("Clear bounce"); the daily counts of sent, bounced and complained emails (`mail_stats_daily`) hold no address.

## Publishing new terms

1. Change `resources/legal/{en,de}/terms.md`.
2. Bump the version: in `internal/legal/legal.go`, give `CurrentTerms` a new `Version` (the date it takes effect, `YYYY-MM-DD`) and `Changes` in both languages: one or two sentences on what changed. Sign-up stores this version; everyone with an older one sees the banner.
3. Leave `Blocking` false unless the change is to the paid plan's terms and a lawyer says people must accept before going on. With `Blocking: true`, signed-in people who accepted an older version are sent to `/terms` until they accept; the legal pages, Settings and signing out stay reachable (`legal.RequireTerms`).
4. Deploy. Everyone who accepted an older version sees a banner at the top of every signed-in screen with the change, a link to the terms and **Accept** (`POST /terms/acceptance`). The banner doesn't stop anything.

A change applies to a person only once they accept it: silence is never acceptance (§ 307 BGB and the BGH's ruling of 27 April 2021, XI ZR 26/20; § 308 no. 5 BGB). The code never sets `users.terms_version` except at sign-up with the box ticked and on **Accept**; `TestSilenceNeverAcceptsNewTerms` checks that time passing and using the app don't. Someone who never accepts stays on the version they accepted.

## Consent at sign-up

Every way to make an account has the required "I accept the terms" checkbox (`terms`): sign-up by email (`/register`, also through an invite link) and the handle step of a social sign-up (`/signup/handle`). The privacy policy is linked below the box as information, not as something to agree to. Each account stores `users.terms_version` and `terms_accepted_at`.

## The contact form

`/contact`, linked from the Impressum in both languages, lets anyone write to the operator: signed in or out, protected against CSRF, limited to 5 a minute per address on the route and 3 a minute and 10 a day per person or IP address in the handler. The message goes by email to `LEGAL_EMAIL` through the configured mailer, with the sender's address as Reply-To (a signed-in person's account address; a guest types one). The sender gets no copy: a form that mails any address it is given would send mail for strangers. The app keeps nothing of it once the queued email is sent. Locally, without `LEGAL_EMAIL`, the form says it isn't set up.

## Question for the tax adviser

- **Receipts without the email address.** A receipt is kept for 8 years (§ 147 AO, § 14b UStG). When its buyer deletes their account, the app keeps the receipt's number, date, amounts, VAT and plan, and removes the email address it was sent to (`billing_receipts.email` becomes null). Our reading: the address isn't part of what § 14 (4) UStG or § 33 UStDV require on an invoice (a Kleinbetragsrechnung up to 250 euros needs no buyer at all), and it was only the delivery address of the email; keeping it would be data the duty doesn't need (Art. 5 (1)(c), Art. 17 (3)(b) GDPR). Please confirm, or say which data must stay.

## Language

Guest pages (the landing page, sign-in, sign-up, password reset, the legal pages, invites, opt-outs, unsubscribes, the notice form, the error pages) are in English or German: the language switch in the footer if it was used (the `locale` cookie, a year), else the browser's `Accept-Language`, else English. Signed-in screens are English apart from the footer. `<html lang>` is the language the page is written in: the request's language on the bilingual pages (`legal.Bilingual`, and `bilingualPages` in `resources/js/lib/i18n.ts` for client-side visits), `en` on every other page; the footer and the terms banner carry their own `lang`. Emails to guests follow the page they came from; account emails follow the person's summary language.
