# Legal pages, consent and the operator's data

The Impressum, the privacy policy and the terms; the consent at sign-up; the banner for new terms; the language of the guest pages. Phase 8a, §1.

> **The texts are drafts for a lawyer.** Each source starts with a comment saying so and listing what to check. They are not legal advice and must be reviewed before the app opens to the public.

## Where things are

| What | Where |
| --- | --- |
| The texts (Markdown with Go templates) | `resources/legal/{en,de}/{impressum,privacy,terms}.md` |
| Rendering, the terms version, the language match | `internal/legal` (framework-free), `legal/` (requests, config, the banner, `RequireTerms`) |
| The operator's data | `LEGAL_*` in `.env`, read by `services/legal.go` |
| Retention periods quoted by the privacy policy | `internal/domain/retention.go` |
| Pages | `/impressum`, `/privacy`, `/terms` (`handlers/legalpages`, `Legal/Show.tsx`) |
| Tests | `tests/feature/legal_test.go`, `terms_test.go` |

The pages are linked from the footer of every page (`Footer.tsx`), from the sign-up forms (`TermsConsent.tsx`) and from the footer of every email (the mail layout).

## The operator's data (`LEGAL_*`)

The app never makes up who runs it. Every fact about the operator comes from config:

| Variable | |
| --- | --- |
| `LEGAL_NAME` | Required in production. The person or company. |
| `LEGAL_ADDRESS` | Required in production. A postal address; write line breaks as `\n`. |
| `LEGAL_EMAIL` | Required in production. Also the DSA point of contact (Art. 11 and 12). |
| `LEGAL_PHONE` | Optional. |
| `LEGAL_VAT_ID` | Optional (none for a Kleinunternehmer). |
| `LEGAL_EDITORIAL_RESPONSIBLE` | Optional: the person responsible under § 18 (2) MStV. |
| `LEGAL_SUPERVISORY_AUTHORITY` | Optional: the data protection authority of the operator's federal state, named in the privacy policy. |
| `LEGAL_HOSTING_PROVIDER`, `LEGAL_MAIL_PROVIDER` | Optional: the processors named in the privacy policy. |

- **Production refuses to start** (web, worker, every binary) without `LEGAL_NAME`, `LEGAL_ADDRESS` and `LEGAL_EMAIL`, and the error says which are missing. A value that isn't set is left out of the pages.
- **Everywhere else** an unset value shows as a visible placeholder, `[LEGAL_NAME is not set]`, so nobody mistakes a local page for the real one.
- CI's "Binaries start" job runs the binaries as production and sets CI-only placeholder values (`.github/workflows/ci.yml`).

## Changing a text

Edit the Markdown in both languages. The templates get: `.AppName`, `.Operator.*`, `.BillingOn` and `.AIOn` (sections that only apply while billing or the model provider is on), `.Terms.Version`, `.Retain.*` with the `period` and `years` functions (`{{period .Retain.Invites}}` renders "30 days" or "30 Tage"), `.ExcerptLength` and `.SessionCookie`. Raw HTML is not passed through. A missing key fails the render, and `TestEveryLegalPageRendersInBothLanguages` catches it.

**Retention periods** are never typed into the policy: change the constant in `internal/domain/retention.go`, which the purge (`privacy:prune`) and the policy both read. `TestThePrivacyPolicyQuotesTheRetentionPeriods` checks they agree.

## Publishing new terms

1. Change `resources/legal/{en,de}/terms.md`.
2. In `internal/legal/legal.go`, give `CurrentTerms` a new `Version` (the date it takes effect) and `Changes` in both languages: one or two sentences on what changed.
3. Leave `Blocking` false unless the change is to the paid plan's terms and a lawyer says people must accept before going on. With `Blocking: true`, signed-in people who accepted an older version are sent to `/terms` until they accept; the legal pages, Settings and signing out stay reachable (`legal.RequireTerms`).
4. Deploy. Everyone who accepted an older version sees a banner at the top of every signed-in screen with the change, a link to the terms and **Accept** (`POST /terms/acceptance`). The banner doesn't stop anything.

Announce a change in advance where the terms say so (a lawyer should check the notice period, § 308 no. 5 BGB).

## Consent at sign-up

Every way to make an account has the required "I accept the terms" checkbox (`terms`): sign-up by email (`/register`, also through an invite link) and the handle step of a social sign-up (`/signup/handle`). The privacy policy is linked below the box as information, not as something to agree to. Each account stores `users.terms_version` and `terms_accepted_at`.

## Language

Guest pages (the landing page, sign-in, sign-up, password reset, the legal pages, invites, opt-outs, unsubscribes, the notice form, the error pages) are in English or German: the language switch in the footer if it was used (the `locale` cookie, a year), else the browser's `Accept-Language`, else English. Signed-in screens are English apart from the footer. Emails to guests follow the page they came from; account emails follow the person's summary language.
