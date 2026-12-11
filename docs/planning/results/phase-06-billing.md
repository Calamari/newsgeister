# Phase 6 – Plans and billing: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-06-billing.md` (with the "Change: Mollie instead of Stripe" section). How it works and how to turn it on: `docs/how-to/billing.md`. Design: ADR 0008 ("Billing with Mollie").

**No real payment provider was used in this phase.** There is no Mollie account yet: the business has to exist first, and the product owner decided that no live or test-mode Mollie run happens in this phase or in phase 8. Every flow was built and proven against a fake Mollie (`internal/billing/molliefake`, an in-memory Mollie API), in the tests and in the smoke run. The app launches with billing off: Upgrade says "Coming soon", and `users:plan` (`plan_override`) is how anyone gets the paid features. Turning billing on is one checklist in the how-to, for the day the business exists.

Phase 6 was first built on Stripe and reviewed once. The product owner then chose Mollie; the provider part was rebuilt and everything else from the Stripe build and its fix round was kept (see "What changed from the Stripe build"). The Mollie build was then reviewed independently (5 majors, 12 minors, no blockers); everything was fixed, and this file describes the state after that fix round (see "Review findings and fixes").

## What was built

- **Entitlements in one place** (`internal/domain/plan.go`), unchanged from the Stripe build: `Plan.Entitlements(caps)` for recipients-only recommendations, the friends' feed, the presentation styles, agent messages a day (20 free, 100 paid), ads and the Morning PDF ("later"). Features ask `User.Entitlements(ctx)`.
- **The Mollie client** (`internal/billing/mollie.go`, framework-free, `net/http`) behind the provider-neutral `billing.Provider` interface: customers, first payments, mandates, subscriptions (create, delete, list), payments, refunds and chargebacks.
  - Every POST carries an `Idempotency-Key`: an HMAC of the operation under a per-install key.
  - It retries network errors, 5xx, 409 and 429, and follows `_links.next` through paged lists. Background calls time out after 20 s with three tries. An action a person waits for has one deadline of 20 s (`MOLLIE_ACTION_TIMEOUT`): each call waits 10 s at most, and a second try happens only if the deadline leaves room.
  - ADR 0008 says why the community client wasn't used.
- **`internal/billing.StandingOf`**: the plan from the payments. Paid payments chain into periods (a renewal or make-up continues the one before); `paid_until` is the end of the last. Past due and the grace (7 days, `BILLING_GRACE`) come from the latest payment of the live subscription; after the grace, the subscription is cancelled at Mollie and the plan is Free.
- **Tables** (provider-neutral, `provider` and `provider_*_id` columns): `billing_customers` (with `paid_until`, `past_due_since`, `grace_ends`, `plan_paid_through`, `sync_version`, `intent_version`, `checkout_payment_id`, `closed_at`, `mandate_invalid`, `email_sync_needed`), `billing_subscriptions` (with `ended_by`), `billing_payments` (with `tax_mode`, the country and its evidence), `billing_receipts` (with `mail_queued_at`) and the gap-free counter `billing_receipt_numbers`, `billing_duplicates`, `billing_events` (with `queued_at`, `unknown_until`); `users.plan_paid_through`. Migrations `2026_12_21_000002` to `000006` move the Stripe tables over and add the review fixes.
- **Upgrade** (`POST /billing/checkout`, from Settings and the Friends teaser):
  - the Mollie customer is made or reused outside any transaction, under an idempotency key;
  - a first payment (`sequenceType=first`) for the first period, with `metadata.user_id`, the purpose and the interval, a redirect to `Settings?payment=return#plan` and the webhook `/billing/webhook`;
  - refused while a subscription is live or a first payment is being processed; an open first payment for the same plan is reused, any other one cancelled.
- **Back from the checkout**, Settings queues one sync for that checkout (deduped by `checkout_payment_id`), drops `?payment=return`, says "Finishing your upgrade…" and reloads the plan box from the stored state every 2 s, for 2 minutes at most, then says "This takes longer than usual". A cancelled, failed or expired checkout says "Nothing was charged" and offers Upgrade again.
- **Webhook** `POST /billing/webhook`: a form `id`, its shape checked, a job queued on the `billing` queue, 200 also for unknown ids. Outside CSRF and the session, throttled to 600 a minute. A repeated call while a job waits adds none (`billing_events.queued_at`, one row by its key); an id Mollie doesn't know isn't fetched again for 10 minutes. The job fetches the payment from Mollie and finds the person only through `billing_customers`. **There is no signature; the fetch is the security** (documented in the ADR and the how-to).
- **The sync** reads subscriptions, payments and mandates outside any transaction and writes under an optimistic `sync_version` (6 tries with jitter). Then it makes at most one change at Mollie per round:
  - a paid upgrade first payment → the subscription on its mandate, starting one interval later (`subscription:<payment id>` as the idempotency key);
  - a second paid first payment while a subscription lives → refunded in full; a second live subscription → cancelled at once; both recorded for `/admin/people`;
  - a method-change payment's mandate → replaces the subscription's (PATCH);
  - past due beyond the grace, or suspended → the subscription cancelled.

  A failure on one object is skipped and the others go on. Every subscription the app makes is checked against the person's intent version right after, and ended again if a Cancel came in between. A subscription Mollie ended itself is noted (`ended_by` empty), and so is a mandate gone bad.
- **Our own pages and actions**, all from Settings: Cancel (`/billing/cancel`, one button; moves the intent version, deletes the subscription at Mollie at once, stores it as soon as Mollie confirms), Keep (a new subscription at `paid_until`, never continuing a refunded duplicate), Switch interval (the subscription changed in place, a PATCH), Change payment method (a 0.00 EUR first payment by card or PayPal; nothing charged), and Change payment method while past due, also on Free (a make-up first payment for the open period). A slow Mollie gets "Mollie didn't answer … Try again in a moment" within the 20 s deadline and a queued sync, never an error page.
- **Prices**: €4.00 a month and €40.00 a year, the defaults of `BILLING_PRICE_MONTHLY` and `BILLING_PRICE_YEARLY`.
- **Tax** (`BILLING_TAX_MODE`):
  - `small_business` (default): no VAT charged or shown as an amount. Settings says "no VAT (§ 19 UStG)", and every receipt carries "Gemäß § 19 UStG wird keine Umsatzsteuer berechnet." / "No VAT is charged under the small business rule, § 19 UStG.".
  - `vat`: VAT of the buyer's country inside the price, from `internal/billing/vat_rates.json` (DE 19% default), rounded half up. Kept small; one feature test runs in it.
  - Both modes store each payment's country and evidence (billing address, card country, IBAN country, Mollie's detected country, else DE) and its tax mode.
  - `/admin/people` shows, for this calendar year and the last (Europe/Berlin), "Paid in <year>", "To other EU countries in <year>" against the €10,000 threshold, and "Country unknown" with an "at most" EU figure, all from the receipts after refunds and chargebacks.
- **Receipts** (`billing/receipts.go`): one per paid period, numbered without gaps (`NG-000001`), stored in `billing_receipts` (kept when the account is closed), emailed in German and English on the `mail` queue, listed in Settings. Seller name, address and tax number come from `BILLING_BUSINESS_*`; the legal wording is marked as a placeholder in the mail itself.
- **Settings plan box** (`PlanBox`): price, interval, status, "Paid until", the next payment, the payment method ("Visa ••4242", "SEPA NL…"), the actions, the notices (payment failed; payment needed on Free; a mandate gone bad; a subscription the bank ended), and the receipts table with charged-back and refunded periods marked.
- **`/admin/people`**: paid count, people, this year's totals, filter everyone / paid only, handle prefix, keyset pages of 50; per person the plan ("set on the server" for `plan_override`), the subscription, paid until, past due, refunded duplicates, a failed refund, a charged-back period, and the customer id linked to the Mollie dashboard; the refunds Mollie refused, with links.
- **Hourly `billing.CheckSubscriptions`**: cached plans refreshed from their dates and expired hand-set plans (also with billing off), overdue people and people with a refused refund, lost webhook jobs, 1/24 of all customers (each read once a day), closed customers, email changes and receipt mails still to send, old webhook rows and unused customers. Ordered, with a back-off per person; failures are logged and counted, and the job only fails when a list can't be read (`Tries` 1).
- **`billing.CloseAccount`** (for phase 8's account deletion) makes the customer a tombstone (`closed_at`, the person taken off), keeps payments and receipts, ends every live subscription, cancels open payments where Mollie lets it, and refunds in full every paid payment without a receipt, also one paid later in a tab left open (its webhook does it, and the hourly check looks for 30 days). A tombstone's payment never makes a subscription.
- **Email change sync**: a confirmed new address sets `email_sync_needed` and queues a `billing` job with retries; the hourly check sends what is still marked.
- **Config rules** (`services.CheckBilling`, at startup): billing is on only with `MOLLIE_API_KEY`. Production takes only a `live_` key, and refuses a key without the seller's name, address and tax number (or VAT ID), and any `MOLLIE_API_BASE`. Everywhere: a key that isn't `test_`/`live_`, a live key with a custom base, an unknown tax mode, a bad price. Outside production a live key is refused. The CI runs the binaries with billing off, and a step checks that production refuses a test key.
- **`cmd/molliefake`** (`make mollie-fake`): the fake on 127.0.0.1:12112, with a checkout page (card DE, card AT, PayPal, iDEAL/SEPA NL, SEPA pending, fail, cancel; "nothing is charged"; only the methods the payment allows) and a dashboard per customer (charge the next payment now, paid or failed; charge back the last payment; cancel the subscription on Mollie's side; revoke the mandate). `-cancelable=false` keeps open payments from being cancelled, as for cards at Mollie. Never built into `bin/`.
- **Stream styles** from the Stripe build, kept: Even grid and Compact list for Paid, Mosaic on Free with the choice kept. The fix round's Compact list change stays: the Why line on each block's lead, design-system widths only.
- **Docs**: ADR 0008 rewritten as "Billing with Mollie"; `docs/how-to/billing.md` (how it works, prices and tax in plain words, the EU total, receipts, environment, the fake, the "Turn on billing" checklist, `users:plan`, admin, benchmarks); architecture §2, §4, §9, §10; troubleshooting; `.env.example`; local setup; the phase spec's change section.

### Components

From the design system: `Card`, `Button`, `SegmentedControl`, `OptionCard`, `StatusBadge`, `Chip`, `DataTable`, `StatTile`, `TextField`, `PageHeader`. Our own, on `/dev/components` with sample amounts at the real prices: `UpgradeChoice`, `PlanBox` (free, finishing, paid, cancelled, past due, free and past due, a bad mandate, ended by the bank on Paid and on Free, receipts with a charged-back period), `NoticeBox` (new: a notice with a title and actions), `StreamGrid`, `StreamList`.

## Decisions

### The product owner's (relayed by the coordinator)

1. Mollie instead of Stripe; a thin `net/http` client behind a Provider interface; provider-neutral tables; stripe-go, `cmd/stripefake` and `STRIPE_*` removed.
2. The fake: id-only webhooks, first payment → mandate → subscription, cancel deletes at once, statuses failed, expired, canceled and chargeback.
3. Upgrade as a first payment; the customer made outside transactions, idempotently, with keys salted per install; refuse while a subscription is active; reuse or cancel an open payment.
4. The subscription made on the first payment's mandate, starting one interval later.
5. The webhook always fetches; unknown ids get 200; CSRF-exempt and throttled; no signature, documented.
6. The plan from `paid_until`; a 7-day grace, configurable.
7. Cancel deletes; Keep makes a new subscription at `paid_until`; Switch cancels and makes a new one at `paid_until`; a payment method change is a small first payment, refunded, then the mandate updated.
8. Failed payment or chargeback → past due → grace → cancel → Free; a make-up first payment pays the open period. Our own duplicate refunds don't end Paid; a refund of the only payment of a period means Free at once.
9. Our own receipts in DE and EN on the `mail` queue, numbered without gaps, listed in Settings, legal wording a placeholder.
10. **Prices €4.00 / €40.00** as the config defaults.
11. **`BILLING_TAX_MODE`, `small_business` by default**, with the § 19 notes, the country evidence and the yearly EU total; a small `vat` mode; business details as config, required in production.
12. **No Mollie run, live or test mode, in this phase or phase 8.** Billing off at launch; one "Turn on billing" checklist.
13. Everything non-Stripe from the fix round stays (never two live subscriptions, no provider I/O in transactions, atomic event insert and dispatch, ordered reconciliation with a daily sweep, `plan_override`, keyset pages, email sync, throttled webhook, the UI fixes).

### Mine

1. **Our own client instead of the community Go client** (ADR 0008): per-request idempotency keys, no environment reads, retries.
2. **Optimistic writes instead of locks around Mollie calls**: read Mollie outside, write if `sync_version` is unchanged, else read again (6 tries with jitter). No Mollie call runs inside a transaction or under a lock; a test watches `pg_stat_activity` at every Mollie request.
3. **One Mollie change per sync round**, then read again, so each decision is made on fresh state; a failing object is skipped.
4. ~~The payment-method check is 0.01 EUR~~: after the review, a 0.00 EUR first payment by card or PayPal (coordinator's decision).
5. **A make-up payment and a later successful Mollie retry both count**: the second extends the period instead of being refunded. Refunding would need a judgement per case; extending is never wrong for the person.
6. **A renewal that never comes** (no payment by `paid_until` + the grace) is treated like a failure.
7. **A chargeback of the very first payment** with nothing beyond it means Free at once.
8. **The country evidence order** (billing address, card, IBAN, detected, else DE) and **VAT rounded half up**.
9. **`checkout_payment_id`**: Settings asks about the checkout just started, not the newest stored payment; "pending" counts only unsettled statuses (open, pending, authorized). Both came from the smoke run.
10. **Settings polls for 2 minutes at most**, then says it takes longer and stops.
11. **A repeated webhook call while its job is still waiting adds no job** (after the review: one indexed row, `queued_at`, instead of a scan of the jobs).
12. **A tax number or a VAT ID** satisfies the production check (one of them must be on a German receipt).
13. ~~The EU total counts payments by `paid_at` in UTC~~: after the review, the totals come from the receipts, in Berlin calendar years, this year and the last, after refunds and chargebacks; a payment without any evidence of a country is shown apart and counted into an "at most" EU figure (coordinator's decision).
14. **The German part of the receipt uses German dates** (11.12.2026).
15. **The fake's dashboard dates a "charge now" renewal at now**, not at the subscription's future date, so a later make-up payment orders correctly (a smoke-run find).
16. **Receipts carry their own `tax_mode`**, so changing the mode later never changes an old receipt.

## What changed from the Stripe build

| Stripe build | Mollie build |
| --- | --- |
| Stripe Checkout in subscription mode | A first payment at Mollie's hosted checkout; the app makes the subscription on its mandate |
| Customer portal (Manage billing, Invoices) | Our own Change payment method, Switch interval, Cancel, Keep, and the receipts list |
| Cancel at period end (`cancel_at_period_end`) | Delete the subscription at once; Paid until `paid_until`; Keep makes a new one |
| Status → plan table | Payments → paid periods → `paid_until`, plus a grace |
| Signed events at `/stripe/webhook` | Id-only calls at `/billing/webhook`, fetched with our key |
| Prices read from Stripe and cached | Prices from the config, €4.00 / €40.00 by default |
| Stripe Tax and invoices | Tax mode (`small_business` default), country evidence, our own receipts |
| Advisory lock around customer creation | Idempotency keys salted per install; no lock around provider calls |
| `stripe_events`, `stripe_*` columns | `billing_events` and provider-neutral columns, plus payments, receipts, duplicates |
| `cmd/stripefake` on :12111 | `cmd/molliefake` on :12112 |

Kept from the Stripe fix round: B1 (never two live subscriptions, duplicates refunded in full, cancel and keep act on every live subscription), M1 (no provider I/O in transactions, short interactive timeouts), atomic event insert and dispatch, ordered reconciliation with skip-and-continue and the daily sweep, `CloseAccount` reading live state, `plan_override`, the UI nits, the compact-list Why, the polling stop, the webhook throttle, keyset pages and the email sync.

## Smoke run

This first smoke run was before the review fixes (the payment-method change was then a refunded 0.01 EUR payment, and Switch made a new subscription); the run after them follows below.

The real app (`web`, and `worker` on the `billing` and `mail` queues) ran on a copy of the development database with **the fake Mollie as a separate process** (`cmd/molliefake`, `MOLLIE_API_KEY=test_fake`, `MOLLIE_API_BASE` pointing at the fake), no price variables (so the defaults €4.00 / €40.00) and the default tax mode. Playwright at deviceScaleFactor 2. @mara was subscribed to the smoke reader's 27 sources. Afterwards the processes were stopped and the database dropped.

1. **Free**: "€4 a month"; Yearly showed "€40 a year". No VAT wording (small business). The Friends teaser had Upgrade.
2. **Upgrade**: the fake's checkout showed "EUR 4.00, the amount the app asked for. This is a local fake: nothing is charged." With the worker paused, the return showed **"Finishing your upgrade…"**; after the worker resumed, the box turned **Paid in 3.3 s without a reload** (the page polls every 2 s).
3. **Paid**: "Billed monthly (€4 a month). Paid until 11 January 2027. Payment method: Visa ••4242". The three styles rendered; the Compact list showed 7 Why lines (mara has Show Why everywhere).
4. **Switch to yearly**: toast "Switched to yearly from 11 January 2027. Nothing is charged before then."
5. **Change payment method**: a 0.01 EUR checkout paid with iDEAL; the box then said "SEPA NL…" (the tests check the refund of the cent).
6. **Past due**: "Charge the next payment now: failed" in the fake's dashboard → "Payment failed … You keep Paid until 18 December 2026" with Update payment method. Paying the open period (EUR 40.00, Austrian card) made it Paid until 11 January 2028.
7. **Receipts**: NG-000001 (EUR 4.00) and NG-000002 (EUR 40.00), each "no VAT (§ 19 UStG)".
8. **Admin**: 2 paid (@mara by Mollie, @lea by `users:plan`), "Paid in 2026: €44.00", "To other EU countries in 2026: €40.00" (the Austrian card).
9. **Cancel** → "You keep the paid plan until 11 January 2028"; **Keep** brought the subscription back.
10. **Unpaid checkout** (@smoke_reader): cancelled at the fake → "Nothing was charged" and Upgrade again. A second checkout was paid, then charged back → Free at once; the stream went back to Mosaic with the kept style noted.

The browser console showed only `409 (Conflict)` for each checkout start: Inertia's external redirect, as designed.

**Bugs the smoke runs found, each fixed with a test that fails without the fix:**
1. Cancel or Switch after a make-up payment made a second subscription, or refunded the make-up (`5f92dd3`).
2. The fake dated renewals at their future date, so they outranked a later make-up (`9969018`).
3. After a second checkout, Settings read the old cancelled payment, said "Nothing was charged" and stopped polling (`183b3f7`, `checkout_payment_id`).
4. A chargeback after the return still showed "Payment on its way" (`4507949`).

| Screen | 1440 px | 390 px |
| --- | --- | --- |
| Plan box, free | [plan-free-1440](phase-06/plan-free-1440.png) | |
| Plan box, finishing the upgrade | [plan-finishing-1440](phase-06/plan-finishing-1440.png) | |
| Plan box, paid | [plan-paid-1440](phase-06/plan-paid-1440.png) | |
| Plan box, switched to yearly | [plan-switched-1440](phase-06/plan-switched-1440.png) | |
| Plan box, new payment method (SEPA) | [plan-method-1440](phase-06/plan-method-1440.png) | |
| Plan box, past due | [plan-past-due-1440](phase-06/plan-past-due-1440.png) | |
| Plan box with receipts | [plan-receipts-1440](phase-06/plan-receipts-1440.png) | |
| Plan box, cancelled | [plan-cancelled-1440](phase-06/plan-cancelled-1440.png) | |
| Plan box, checkout left unpaid | [plan-unpaid-checkout-1440](phase-06/plan-unpaid-checkout-1440.png) | |
| Plan box, back on free | [plan-free-after-1440](phase-06/plan-free-after-1440.png) | |
| Presentation card, style kept on free | [presentation-kept-1440](phase-06/presentation-kept-1440.png) | |
| Settings, whole page (free) | [settings-free-1440](phase-06/settings-free-1440.png) | |
| Cancel page | [cancel-1440](phase-06/cancel-1440.png) | [cancel-390](phase-06/cancel-390.png) |
| Stream, Mosaic | [stream-mosaic-1440](phase-06/stream-mosaic-1440.png) | [stream-mosaic-390](phase-06/stream-mosaic-390.png) |
| Stream, Even grid | [stream-grid-1440](phase-06/stream-grid-1440.png) | [stream-grid-390](phase-06/stream-grid-390.png) |
| Stream, Compact list | [stream-list-1440](phase-06/stream-list-1440.png) | [stream-list-390](phase-06/stream-list-390.png) |
| Friends teaser with Upgrade | [friends-teaser-1440](phase-06/friends-teaser-1440.png) | |
| Admin people with the year's totals | [admin-people-1440](phase-06/admin-people-1440.png) | |
| The fake's checkout (not Mollie) | [fake-checkout-1440](phase-06/fake-checkout-1440.png) | |
| The fake's dashboard (not Mollie) | [fake-dashboard-1440](phase-06/fake-dashboard-1440.png) | |

### Smoke run after the review fixes

The `web` and `worker` binaries ran against the fake Mollie (`cmd/molliefake`, behind the reviewer's delay proxy) on the benchmark's seeded database (10,000 people), `APP_ENV=local`, the database queue. Requests went over HTTP with real sessions (`httpbench`); Mollie's side was driven from the fake's dashboard. Afterwards the processes were stopped and the database dropped.

1. **Mollie-side endings.** Person A: "Revoke the mandate" in the fake's dashboard (which also cancels its subscriptions, as Mollie does). Person B: "Charge the next payment now: failed" → Settings showed "Payment failed" with Change payment method (past due, grace to 18 December); then "Cancel the subscription on Mollie's side". After a webhook call for each (standing in for the daily sweep): both stored as cancelled with no `ended_by` (not the person, not the app), Settings showed **"Your bank declined the payments, so the subscription ended"**, and both stay Paid until 11 January, the end of the period they paid for.
2. **Switch during cancel**, both orders, every Mollie call 3 s: switch first, cancel 1.2 s later → the subscription was switched to yearly, then cancelled; cancel first, switch 1.2 s later → Mollie refused to update the cancelled subscription (422), the switch said so, and the subscription stayed cancelled. **Both ended with nothing live at the fake**, stored as cancelled by the person. (This run found that the losing switch said "Mollie didn't answer"; it now says the subscription stays cancelled, `7dd653f`.)
3. **Closing an account with an open checkout**, the fake started with `-cancelable=false` (like a card checkout): person C started an Upgrade and left the checkout open; person D was subscribed. `billing.CloseAccount` for both (from a throwaway test against the running stack: phase 8 has no route for it yet). Then C paid the open checkout on the fake's page: the webhook refunded **EUR 4.00 of 4.00, and no subscription was made**. D's subscription was cancelled at the fake; D's paid payment kept its receipt and wasn't refunded. Both customers became tombstones (`closed_at`, no person); `failed_jobs` stayed empty.

## Benchmarks

This sandbox: 4 cores, Postgres 17 + pgvector in Docker (`shared_buffers` 128 MB). Each benchmark used a database of its own, dropped afterwards.

**In-process: webhook, Settings and `/admin/people`** (`TestBillingBenchmark`, re-run after the review fixes; the test client calls the app in-process, with no HTTP server and no session read, so these are the app's own times; the HTTP numbers follow):
- Data: 10,000 people, 2,999 Mollie customers with a subscription (2,400 paid), 35,988 payments with their receipts (71 charged back), 300,000 processed webhook rows. Database queue and cache as in production, the fake Mollie on loopback.
- 300 runs for the webhook, 200 for Settings, 100 for the admin page, after warm-ups.

| | p50 | p95 | max | target |
| --- | --- | --- | --- | --- |
| **Webhook, new payment id** (noted, job queued) | 1.4 ms | **2.1 ms** | 2.9 ms | p95 < 50 ms |
| Webhook, repeated call (job waiting) | 1.0 ms | 1.8 ms | 3.7 ms | |
| **`GET /settings`, payer** | 1.8 ms | **2.9 ms** | 5.0 ms | p95 < 50 ms |
| `GET /settings`, free | 1.8 ms | 2.5 ms | 5.3 ms | |
| **`GET /admin/people`** (counts, two years' totals, failed refunds, first page) | 35.4 ms | **40.1 ms** | 41.6 ms | p95 < 100 ms |
| `GET /admin/people?paid=true` | 36.8 ms | 41.6 ms | 44.5 ms | |

The first run after the review fixes had `/admin/people` at p95 184 ms: each year's total joined all 36,000 payments. Both years are now summed in one pass over the receipts, joining only the payments that lost money (a partial index, `ae47fa2`). The webhook's answer and Settings never ask Mollie (the test checks that the fake saw no request).

**Over HTTP** (the reviewer's `httpbench` against the running `web` and `worker` binaries, `APP_ENV=local`, database queue, cache and sessions, signed in with a real session, on the same seeded data; the fake Mollie behind the reviewer's delay proxy, at 0 ms unless said):

| | n | p50 | p95 | p99 | max | target |
| --- | --- | --- | --- | --- | --- | --- |
| **`GET /settings`, payer** | 200 | 3.24 ms | **5.11 ms** | 6.94 ms | 8.47 ms | p95 < 50 ms |
| `GET /settings`, free | 200 | 2.97 ms | 4.56 ms | 7.38 ms | 8.01 ms | |
| **`GET /admin/people`** | 200 | 41.0 ms | **58.6 ms** | 72.3 ms | 103.5 ms | p95 < 100 ms |
| `GET /admin/people?paid=true` | 200 | 44.1 ms | 53.6 ms | 60.2 ms | 90.7 ms | |
| `GET /admin/people?handle=person_99` | 200 | 40.2 ms | 49.5 ms | 58.4 ms | 64.9 ms | |
| `GET /admin/people?after=200` (last page) | 200 | 40.4 ms | 47.1 ms | 52.9 ms | 54.0 ms | |
| **`POST /billing/webhook`, new id** | 200 | 1.86 ms | **3.68 ms** | 5.18 ms | 8.15 ms | p95 < 50 ms |
| `POST /billing/webhook`, repeated id | 200 | 1.33 ms | 2.15 ms | 4.68 ms | 6.53 ms | |
| `POST /billing/webhook`, malformed id | 200 | 0.99 ms | 2.50 ms | 16.99 ms | 21.05 ms | |
| **Webhook with 50,000 jobs waiting** (`backlog.sh`), new id | 150 | 3.47 ms | **5.19 ms** | 9.01 ms | 11.2 ms | p95 < 50 ms |
| Webhook with 50,000 jobs waiting, repeated id | 150 | 2.78 ms | 3.68 ms | 5.63 ms | 7.34 ms | |
| Webhook with 50,000 jobs waiting, malformed id | 150 | 2.16 ms | 4.07 ms | 5.40 ms | 6.29 ms | |

The backlog no longer matters to the webhook: the dedupe reads one `billing_events` row by its key instead of scanning the jobs' payloads.

**Duplicate storm, integrity**: 10 people upgraded through the fake's checkout (card), then 171 webhook calls for their 10 first payments (15 to 20 each, shuffled) from 8 senders at once: all 200, p50 3.3 ms, p95 38.5 ms, max 151 ms, in 0.28 s. Afterwards: each of the 10 had **exactly one live subscription at the fake and one stored**, one receipt (numbers consecutive, no gap), no duplicates, Paid through the period plus the grace; `failed_jobs` empty.

**The delay test** (the reviewer's `pool` mode: 12 people click Upgrade at once while every Mollie call takes 8 s, and one person cancels; another person loads Settings every 200 ms):
- All 12 Upgrades answered **302 to the checkout in 16.0 s** (a new customer and its payment, 8 s each, inside the 20 s deadline); the Cancel answered in 16.0 s (the list and the delete). **No 503s**, no non-200 answer to the other person.
- **The other person's `GET /settings` meanwhile: p50 5.3 ms, p95 7.8 ms**, max 11.9 ms (n = 143); with Mollie idle p95 4.4 ms.
- The database afterwards: 12 customers each with their `checkout_payment_id`, the cancelled subscription stored as cancelled by the person, matching the fake.
- At 12 s a call (longer than a call may wait): an Upgrade and a Cancel each answered in **10.0 s** with "Mollie didn't answer … Try again in a moment" and a queued sync; the subscription stayed active at the fake and in the database, and no customer row was left for the Upgrade.

**No Mollie call inside a transaction**: `TestMollieIsNeverAskedInsideATransaction` (unchanged) puts a proxy in front of the fake that counts, at every Mollie request, the app's connections idle in a transaction. Upgrade, the subscription, switch, cancel, keep and a full sync asked Mollie at least 10 times, **with 0 transactions open each time**. It passes with `-race`.

**`GET /stream` in each style** (`TestPresentationStreamBenchmark`, in-process, one round, from before the review; nothing in the stream changed since):
- Setup: a fresh phase 4 seed (`TestStreamBenchmark`: 50k in the window, about 117k over 7 days, seeded in 41 s); @bench on Paid; 0 rules.
- Cache miss on every request; the styles interleaved; 100 requests per style.

| | p50 | p95 | max |
| --- | --- | --- | --- |
| Mosaic | 112.0 ms | 134.3 ms | 185.3 ms |
| Even grid | 112.3 ms | **153.3 ms** | 205.2 ms |
| Compact list | 110.4 ms | 141.8 ms | 160.9 ms |

The p50s are within 2 ms of each other, so no style is slower than Mosaic (the test checks p50 within 5 % and passed). The grid's p95 is above phase 4's 150 ms target in this round; the server does the same work for every style, and earlier rounds had Mosaic itself above it (157 ms). In the same session, phase 4's in-process `TestStreamBenchmark` measured the ranking at p50 120 / **p95 166 ms**, failing its own 150 ms check: the same garbage-collection and cache tail phases 4 to 6 recorded on this sandbox, not a billing effect. Nothing in the ranking changed in this phase.

## What the product owner should look at

1. **Prices**: €4.00 and €40.00 in the screenshots, as decided.
2. **The tax adviser's questions** in `docs/how-to/billing.md` ("Questions for the tax adviser"), before billing goes on: the small business rule, what to do near the €10,000 EU threshold, whether the country evidence is enough, and the receipts as invoices.
3. **Payments without any country evidence** fall back to DE on the receipt; `/admin/people` shows them apart ("Country unknown") and in the "at most" EU figure. With cards and SEPA, Mollie normally gives a country; if the unknown line grows, ask the tax adviser whether to ask people for their country.
4. **The receipt wording** (`billing/receipts.go`): the mail says the legal wording is a placeholder. That line must go once the tax adviser has confirmed it; until then billing is off anyway.
5. **The payment-method change flow**: a 0.00 EUR payment at Mollie's checkout, by card or PayPal only (Mollie takes a zero amount for those alone). Someone who wants to switch to a bank account (SEPA) can't do it from Settings while nothing is owed; while a payment is owed, any method pays it. The wording is in the plan box.
6. **Closing an account refunds** every paid payment without a receipt, also one paid after closing; payments with a receipt stay. Is that the policy you want (for example, no refund of the running period)?
7. **The "Turn on billing" checklist** in the how-to: Mollie account and verification, test key, test payments with card and SEPA, live key, tax mode, business details.
8. **The plan box copy** and notices (screenshots), and the Compact list and Even grid designs.
9. **The locked style options say "Private plan"**: that chip text is built into the design system's `OptionCard`; elsewhere the app says "Paid".

## How to test it

1. **Billing off** (the launch state): no `MOLLIE_API_KEY`. Upgrade says "Coming soon"; `go run . users:plan mara paid` unlocks the paid features.
2. **With the fake Mollie**:
   ```sh
   make start && go run . migrate && make seed-social
   make mollie-fake              # prints the lines for .env (APP_ENV=local)
   make dev                      # web, worker (billing and mail queues), Vite
   ```
   Sign in as @mara, Settings → Upgrade, pay on the fake's page. `/admin/people` (after `go run . users:make-admin jonas`) links to the fake's dashboard, where you can charge the next payment (paid or failed) or charge back the last one.
3. **Tests** (all against the fake; nothing reaches the internet):
   ```sh
   go test ./internal/billing/... ./internal/domain
   go test ./tests/feature -run 'Billing|Checkout|Upgrade|Webhook|Subscri|Receipt|Payment|Charge|Cancel|Switch|Mollie|Plan|Admin|Closing|Hourly|Nobody|UsersPlan|AgentCap|Year|Refund|Keep|Email|Unknown|Customer|Coming'
   go test -race ./internal/billing/... ./billing/...
   ```
   The review's regression tests are in `tests/feature/billing_review_test.go`. They cover the walk (subscribe → paid features → cancel → Free), one subscription under concurrent webhooks, two checkouts paid at once, cancel, keep, switch and method change, failure and chargeback with the grace, forged and foreign ids, repeated calls, receipts in both tax modes, the EU total, the browser never changing the plan, `users:plan`, the hourly check, `CloseAccount`, the startup config rules, no Mollie call inside a transaction, and each review finding (above).
4. **Benchmarks**: `docs/how-to/billing.md` ("Tests and benchmarks") and `docs/how-to/stream.md`.

Checks run before this report (after the review fixes, on `8ad92fe` and this file):
- `make lint`, `make test`, `npm run check` and `npm run build` pass.
- `go test -race` passes on `billing`, `internal/billing/...`, `internal/store`, `internal/domain` and all feature tests. (The first run found a race in the test fake's delay, set without its lock; fixed in `8ad92fe`.)
- **CI "Binaries start"** from a clean clone with only the workflow's environment (no `APP_ENV`, so production; a fresh database): gofmt, `go vet`, the internal-imports check, the four binaries built, migrate (36 migrations), `fetcher --once`, `eval`, `queue:ping`, and `worker --stop-when-empty` received the ping. Billing is off there. In the same environment, **a `test_` key was refused** ("MOLLIE_API_KEY is not a live key"), without `APP_ENV` as in the CI step and with `APP_ENV=production`; a live key without the seller's details was refused; a complete live setup started and the worker took its ping.
- **Clean checkout**: `npm ci`, types check, `npm run check`, build and `go test -count=1 ./...` pass on a fresh database.
- **The smoke run and the HTTP measurements** above, against the binaries and the fake. Every database made for them was dropped by name, and every process stopped.

## Known limitations and follow-ups

- **Never run against Mollie, test or live.** The client follows Mollie's documentation and the fake mirrors it. The first test-mode run (checklist step 3) may still find differences, for example in mandate details, SEPA timing, or how Mollie cancels a subscription after repeated failures.
- **The receipt's legal wording is a placeholder**, as are the seller details until they are set.
- **No credit notes** after a refund or chargeback; the receipt stays as it was.
- **No B2B reverse charge** and no VAT ID collection.
- **Rates show as "20 %"** in `vat` mode (a space before the sign): right in German, unusual in English.
- **Account deletion** only has the hook (`billing.CloseAccount`); phase 8 must call it. What the tombstones keep (the Mollie customer id, the payments without a person, the receipts with the email they went to) should be checked against the privacy texts in phase 8.
- **The zero-amount method change has never met Mollie.** Mollie documents it for card and PayPal first payments; checklist step 3 must confirm it in test mode. Moving to a bank account (SEPA) isn't possible from Settings while nothing is owed.
- **Mollie-side endings are found by the next sync** (the daily sweep, or a payment's webhook): Mollie sends no webhook for a revoked mandate or a cancelled subscription, so Settings can be up to a day behind.
- **The `OptionCard` lock chip says "Private plan"** (design system).
- **Saved stays in Mosaic** for every plan.
- **The stream style benchmark measures the server only**; browser rendering was looked at in screenshots, not timed.

## Decided by the coordinator

After the independent review of the Mollie build:

1. **The plan is derived at read time** from `plan_paid_through` (the paid period plus the grace while a subscription runs) and `plan_override`; `users.plan` is a cache the hourly check refreshes, whatever Mollie says and whether or not billing is on.
2. **Switching the interval is a PATCH** of the live subscription, not cancel and create.
3. **A per-person intent version**: Cancel moves it; Keep and any subscription the app makes check it right after making it and end what they made if it moved.
4. **Closing an account keeps the customer as a tombstone** (`closed_at`); a tombstone's paid payments without service are refunded in full and its subscriptions cancelled, also from the webhook; receipts and tax facts stay.
5. **Production takes only `live_` keys.**
6. **The payment-method change is a €0.00 first payment** on card or PayPal (the methods Mollie allows a zero amount for).
7. **The EU totals come from the receipts**, this year and the last, in Berlin years, with unknown countries shown apart and in an "at most" figure.

My readings where the decisions left room:
- "Paid payments without service" on closing = paid payments **without a receipt** (paid after closing, or paid but not synced yet). Payments with a receipt paid for a period the person had and stay.
- The receipt mail "in the same transaction as the receipt row" is an **outbox**: the row is written with `mail_queued_at` empty in the sync's transaction, marked when the mail is queued, and the hourly check queues any left. Same guarantee, and no mail is queued for a transaction that rolls back.
- A webhook call noted as queued but whose job never ran is queued again after **15 minutes** (by the next call or the hourly check).
- A subscription Mollie ended shows the bank-ended notice for 90 days; on Paid it also says until when Paid lasts, since Upgrade only comes back after that day.

## Review findings and fixes

The independent review of the Mollie build found 5 majors, 12 minors and some nits, no blockers. Its reproductions (`zz_review_mollie_test.go`, R1 to R9) are kept as regression tests in `tests/feature/billing_review_test.go` under proper names, with more tests for each finding. Commits of this round: `c59acee`, `af40d5c`, `549fd8c`, `b9b98df`, `9bc1190`, `ae47fa2`, `7dd653f`, `5bf71bc`, `cf91ea0`, `95ff7b5`, `8ad92fe` and `2101bf3` (this file).

### Majors

| | Finding | Fix | Tests |
| --- | --- | --- | --- |
| M-A | Paid stayed Paid forever when no sync could run (Mollie down, a customer erroring, billing switched off) | The plan is worked out when it is read: `domain.PlanAt` and the same rule in SQL, from `users.plan_paid_through` and `plan_override`. `users.plan` is a cache; the hourly check refreshes it with billing on or off (`c59acee`) | `TestThePlanEndsOnTimeWhileMollieFails` (R1), `TestThePlanEndsOnTimeWithBillingSwitchedOff` (R1b, and switched off after launch with people mid-period: Paid until their date, then Free), `TestThePlanIsWorkedOutFromTheDatesWhenRead` |
| M-B | A Cancel racing a Switch left a live subscription | Switch is a PATCH (the fake implements it, validating before it changes anything; Mollie refuses to update a cancelled subscription). Cancel moves the intent version first; Keep and the sync's subscription check it after making one and end it if it moved (`b9b98df`, `7dd653f`) | `TestACancellationDuringASwitchLeavesNothingCharging` (R2, both orders), `TestACancellationDuringAKeepLeavesNothingCharging` (both orders), `TestASyncInFlightWhileClosingMakesNothingThatCharges`, `TestASubscriptionIsSwitchedInPlace`; smoke step 2 |
| M-C | A slow Mollie gave 503s; Cancel left the database stale | One deadline per action (`MOLLIE_ACTION_TIMEOUT`, 20 s); a second try only if time is left; Upgrade reads the subscriptions and the checkout payment at once and makes only what is missing; "Mollie didn't answer … Try again in a moment" and a queued sync on any failure; Cancel stores each subscription the moment the DELETE succeeds; unused customers are forgotten after a day (`b9b98df`) | `TestASlowMollieGetsAFriendlyAnswerInTime`, `TestACustomerThatNeverGotToACheckoutIsForgotten`; the delay test above (no 503s, 16 s answers, other person's Settings p95 7.8 ms) |
| M-D | CloseAccount could leave a payment charged with no service | The customer becomes a tombstone (`closed_at`); `closedSync` (from CloseAccount, the webhook job, a retry job and the hourly check) ends subscriptions, cancels open payments and refunds every paid payment without a receipt; a tombstone's payments never make a subscription; payments and receipts stay (`b9b98df`) | `TestPayingACheckoutAfterClosingTheAccountIsRefunded` (R4), `TestASyncInFlightWhileClosingMakesNothingThatCharges`, `TestTheYearlyTotalsSurviveClosingAnAccount`, `TestAFailedRefundIsShownAndTriedAgain`; smoke step 3 |
| M-E | Production accepted a `test_` key | Production takes only `live_` keys; the CI runs `bin/web queue:ping` with a test key and expects "not a live key"; `Test()` removed (`af40d5c`) | `TestBillingSettingsAreCheckedAtStartup` ("a test key in production", R7); the CI step, also run from a clean copy |

### Minors

| | Finding | Fix | Tests |
| --- | --- | --- | --- |
| 1 | `?payment=return` synced on every load | One sync per checkout (`return_synced_payment_id`), queued; the query dropped at once; the poll reloads stored state | `TestComingBackFromTheCheckoutSyncsOnce` (R3) |
| 2 | Free with a live, past-due subscription had no way to pay | "Payment needed" has Change payment method as its action; Change payment method also shows while past due on Paid; `/dev/components` sample | `TestFreeAndPastDueCanPayTheOpenPayment` (R9) |
| 3 | Subscriptions Mollie ended showed nothing | `ended_by` (person, app, or empty for Mollie), `mandate_invalid`; the calm bank-ended notice; suspended is cancelled and never live; the fake cancels, revokes mandates and plays SEPA pending | `TestASubscriptionMollieEndedIsExplained`, `TestMollieCanEndASubscriptionOrAMandateOnItsSide`; smoke step 1 |
| 4 | EU totals from payments, lost on closing, UTC years, unknown country hidden | From the receipts, this year and the last, Berlin years, unknown apart with "at most"; one pass (`ae47fa2`) | `TestTheYearlyTotalsSurviveClosingAnAccount` (R5), `TestTheYearEndsAtMidnightInBerlin`, the admin EU test in `billing_test.go` |
| 5, 10 | Webhook dedupe scanned the jobs; unknown ids cost a Mollie call each time | `billing_events.queued_at` (one row by key); unknown ids cached 10 minutes | `TestAnUnknownIdIsAskedAboutOnceInTenMinutes`, the repeated-call test; HTTP p95 5.2 ms with 50,000 jobs waiting |
| 6 | Method change was 0.01 EUR and refunded; the comment was wrong | 0.00 EUR first payment, card or PayPal; comment fixed; the fake enforces per-method minimums | `TestChangingThePaymentMethodChargesNothingAndMovesTheSubscription`, `TestAZeroFirstPaymentIsForCardsAndPayPalOnly` |
| 7 | An older charged-back period was invisible | The period stays on the payment; a marker with the period in `/admin/people`; receipts say "charged back" | `TestAChargedBackOlderPeriodStaysVisible` (R6) |
| 8 | Unsynced side effects | Failed refunds recorded and retried with back-off (also for live accounts, `cf91ea0`), shown on `/admin/people`; any method-change refund recorded; the receipt mail outbox; leftover customers at Mollie documented as fine | `TestAFailedRefundIsShownAndTriedAgain`, `TestAFailedDuplicateRefundIsTriedAgainHourly`, `TestAReceiptMailIsNeverLost` |
| 9 | The hourly check failed as a whole | Per-person failures logged and counted; `Tries` 1; only an unreadable list fails it | `TestTheHourlyCheckSucceedsWhileSomePeopleFail` (`failed_jobs` stays empty) |
| 11 | The Cancel page promised a date in the past while past due | The page and the toast mention the date only while it is ahead | `TestCancellingWhilePastDuePromisesNoDayInThePast` |
| 12 | Email change sync could be lost | `email_sync_needed` plus a job with retries; the hourly check sends what is still marked | `TestAnEmailChangeReachesMollieAfterFailures` |

### Nits

- `Test()` and `Billing.Test` removed (`af40d5c`).
- The migration chain is kept; `2026_12_21_000005` sets `billing_receipts.tax_mode` to default `small_business` (and adds the review's columns); `000006` adds the index for the totals.
- Billing copy: "Payment by Mollie: card, PayPal, iDEAL and more (later payments may go by SEPA Direct Debit)": SEPA Direct Debit is no longer offered for the first payment.
- `users:plan --until 2027-03-31` lasts through that day in Europe/Berlin (`549fd8c`): `TestAHandSetPlanUntilADayLastsThroughItInBerlin`.
- Keep never continues a refunded duplicate: `TestKeepNeverContinuesARefundedDuplicate`.
- The fake: idempotency keys kept an hour, 409 for a key in flight, refunds queued → pending → refunded, `_links.next` pages followed by the client: `TestIdempotencyKeysLastAnHourAndRefuseAConcurrentRepeat`, `TestRefundsGoQueuedPendingRefunded`, `TestListsAreReadPageByPage`.

### The Stripe-era review, carried over

The Stripe build's review (1 blocker, 2 majors, 8 minors) shaped the Mollie design rather than being ported line by line: B1 (two subscriptions) became the refusal of a second upgrade, idempotency keys per operation, the full refund of a second paid first payment and the cancelling of a second subscription; M1 (provider I/O in transactions) became the optimistic `sync_version` writes with every Mollie call outside transactions, checked by `TestMollieIsNeverAskedInsideATransaction`; the event dedupe, ordered reconciliation, `CloseAccount` reading live state, `plan_override`, keyset pages, the email sync and the UI fixes carried over as they were. This review's M-A and M-C go further than the Stripe round did: the plan no longer depends on a sync at all, and an action has one deadline instead of per-call timeouts.

### Claims in this file that were wrong, corrected

- **Troubleshooting's "Mollie didn't answer"** promised that message after two 10 s tries of a call; but an action makes several calls in a row, so a slow Mollie ran into the web server's 30 s limit and got a 503 instead. It now describes the 20 s action deadline, the second try only when time is left, and the queued sync.
- **"`CloseAccount` … then deletes the billing rows"**: it left a checkout payable with nothing to refund it. Now a tombstone with refunds (above).
- **The ADR's "Paid lasts while `paid_until` is in the future"** held only while syncs ran; the ADR now says the plan is worked out from the stored dates when read.
- **"The EU total, current calendar year"** was summed from payments (lost on closing) in UTC years; now from the receipts, in Berlin years, with unknown countries apart.
- **The `MethodChange` comment** said Mollie required a 0.01 EUR amount; Mollie takes a zero amount for card and PayPal first payments, which is what the app does now.
- **"Production refuses misconfigured billing"** missed a test key in production; it is refused now, and the CI checks it.
- **The benchmarks were in-process** (the test client, no HTTP server, no session) but read as if over HTTP. They are now labelled, and the HTTP numbers are measured separately with `httpbench` against the binaries.

### Accepted by the coordinator after the fix round

- **Closing an account refunds only payments without a receipt** (money that bought no service). A period already paid and receipted isn't refunded pro rata. This is the common practice and the default until the product owner decides otherwise; it is listed under "What the product owner should look at".
- **Mollie-side cancellations and mandate revocations reach Settings within a day** (daily sweep), because Mollie sends no webhook for them. Accepted: the plan itself is derived from the paid-through date, so nobody gets features they didn't pay for.
- **Switching to SEPA from Settings with nothing owed** isn't possible (a SEPA mandate needs a first payment). Accepted; SEPA is offered at the next payment.
- **Nothing ran against the real Mollie.** The "Turn on billing" checklist in `docs/how-to/billing.md` is the first real test, including the €0 method change.
- **Stream p95 tail at the default `GOGC`.** Same as on main; phase 8.
