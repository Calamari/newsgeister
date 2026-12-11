# Phase 6 – Plans and billing: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-06-billing.md` (with the "Change: Mollie instead of Stripe" section). How it works and how to turn it on: `docs/how-to/billing.md`. Design: ADR 0008 ("Billing with Mollie").

**No real payment provider was used in this phase.** There is no Mollie account yet: the business has to exist first, and the product owner decided that no live or test-mode Mollie run happens in this phase or in phase 8. Every flow was built and proven against a fake Mollie (`internal/billing/molliefake`, an in-memory Mollie API), in the tests and in the smoke run. The app launches with billing off: Upgrade says "Coming soon", and `users:plan` (`plan_override`) is how anyone gets the paid features. Turning billing on is one checklist in the how-to, for the day the business exists.

Phase 6 was first built on Stripe and reviewed once. The product owner then chose Mollie; the provider part was rebuilt and everything else from the Stripe build and its fix round was kept (see "What changed from the Stripe build").

## What was built

- **Entitlements in one place** (`internal/domain/plan.go`), unchanged from the Stripe build: `Plan.Entitlements(caps)` for recipients-only recommendations, the friends' feed, the presentation styles, agent messages a day (20 free, 100 paid), ads and the Morning PDF ("later"). Features ask `User.Entitlements(ctx)`.
- **The Mollie client** (`internal/billing/mollie.go`, framework-free, `net/http`) behind the provider-neutral `billing.Provider` interface: customers, first payments, mandates, subscriptions (create, delete, list), payments, refunds and chargebacks.
  - Every POST carries an `Idempotency-Key`: an HMAC of the operation under a per-install key.
  - It retries network errors, 5xx, 409 and 429. Background calls time out after 20 s with three tries; calls a person waits for after 10 s with two.
  - ADR 0008 says why the community client wasn't used.
- **`internal/billing.StandingOf`**: the plan from the payments. Paid payments chain into periods (a renewal or make-up continues the one before); `paid_until` is the end of the last. Past due and the grace (7 days, `BILLING_GRACE`) come from the latest payment of the live subscription; after the grace, the subscription is cancelled at Mollie and the plan is Free.
- **Tables** (provider-neutral, `provider` and `provider_*_id` columns): `billing_customers` (with `paid_until`, `past_due_since`, `grace_ends`, `sync_version`, `checkout_payment_id`), `billing_subscriptions`, `billing_payments` (with `tax_mode`, the country and its evidence), `billing_receipts` and the gap-free counter `billing_receipt_numbers`, `billing_duplicates`, `billing_events`. Migrations `2026_12_21_000002` to `000004` move the Stripe tables over.
- **Upgrade** (`POST /billing/checkout`, from Settings and the Friends teaser):
  - the Mollie customer is made or reused outside any transaction, under an idempotency key;
  - a first payment (`sequenceType=first`) for the first period, with `metadata.user_id`, the purpose and the interval, a redirect to `Settings?payment=return#plan` and the webhook `/billing/webhook`;
  - refused while a subscription is live or a first payment is being processed; an open first payment for the same plan is reused, any other one cancelled.
- **Back from the checkout**, Settings says "Finishing your upgrade…" and reloads the plan box every 2 s, for 2 minutes at most, then says "This takes longer than usual". A cancelled, failed or expired checkout says "Nothing was charged" and offers Upgrade again.
- **Webhook** `POST /billing/webhook`: a form `id`, its shape checked, a job queued on the `billing` queue, 200 also for unknown ids. Outside CSRF and the session, throttled to 600 a minute. The job fetches the payment from Mollie and finds the person only through `billing_customers`. **There is no signature; the fetch is the security** (documented in the ADR and the how-to).
- **The sync** reads subscriptions, payments and mandates outside any transaction and writes under an optimistic `sync_version` (6 tries with jitter). Then it makes at most one change at Mollie per round:
  - a paid upgrade first payment → the subscription on its mandate, starting one interval later (`subscription:<payment id>` as the idempotency key);
  - a second paid first payment while a subscription lives → refunded in full; a second live subscription → cancelled at once; both recorded for `/admin/people`;
  - a paid 0.01 EUR method check → refunded; its mandate replaces the subscription's;
  - past due beyond the grace → the subscription cancelled.

  A failure on one object is skipped and the others go on.
- **Our own pages and actions**, all from Settings: Cancel (`/billing/cancel`, one button; deletes the subscription at Mollie at once), Keep (a new subscription at `paid_until`), Switch interval (cancel, then a new one at `paid_until`), Change payment method (a 0.01 EUR first payment, refunded), and Update payment method while past due (a make-up first payment for the open period).
- **Prices**: €4.00 a month and €40.00 a year, the defaults of `BILLING_PRICE_MONTHLY` and `BILLING_PRICE_YEARLY`.
- **Tax** (`BILLING_TAX_MODE`):
  - `small_business` (default): no VAT charged or shown as an amount. Settings says "no VAT (§ 19 UStG)", and every receipt carries "Gemäß § 19 UStG wird keine Umsatzsteuer berechnet." / "No VAT is charged under the small business rule, § 19 UStG.".
  - `vat`: VAT of the buyer's country inside the price, from `internal/billing/vat_rates.json` (DE 19% default), rounded half up. Kept small; one feature test runs in it.
  - Both modes store each payment's country and evidence (billing address, card country, IBAN country, Mollie's detected country, else DE) and its tax mode.
  - `/admin/people` shows "Paid in <year>" and "To other EU countries in <year>" against the €10,000 threshold (current calendar year, after refunds and chargebacks).
- **Receipts** (`billing/receipts.go`): one per paid period, numbered without gaps (`NG-000001`), stored in `billing_receipts` (kept when the account is closed), emailed in German and English on the `mail` queue, listed in Settings. Seller name, address and tax number come from `BILLING_BUSINESS_*`; the legal wording is marked as a placeholder in the mail itself.
- **Settings plan box** (`PlanBox`): price, interval, status, "Paid until", the next payment, the payment method ("Visa ••4242", "SEPA NL…"), the actions, the past-due and paused notices, and the receipts table.
- **`/admin/people`**: paid count, people, this year's totals, filter everyone / paid only, handle prefix, keyset pages of 50; per person the plan ("set on the server" for `plan_override`), the subscription, paid until, past due, refunded duplicates, a failed refund, and the customer id linked to the Mollie dashboard.
- **Hourly `billing.CheckSubscriptions`**: overdue people, lost webhook jobs, 1/24 of all customers (each read once a day), expired hand-set plans, old webhook rows. Ordered, with a back-off per person; one failure doesn't stop the rest.
- **`billing.CloseAccount`** reads the live state from Mollie, cancels every live subscription and open first payment, then deletes the billing rows (for phase 8's account deletion).
- **Email change sync**: a confirmed new address updates the Mollie customer (a `billing` job).
- **Config rules** (`services.CheckBilling`, at startup): billing is on only with `MOLLIE_API_KEY`. Production refuses a key without the seller's name, address and tax number (or VAT ID), and any `MOLLIE_API_BASE`. Everywhere: a key that isn't `test_`/`live_`, a live key with a custom base, an unknown tax mode, a bad price. Outside production a live key is refused. The CI "Binaries start" step needs nothing new (billing off).
- **`cmd/molliefake`** (`make mollie-fake`): the fake on 127.0.0.1:12112, with a checkout page (card DE, card AT, iDEAL/SEPA NL, fail, cancel; "nothing is charged") and a dashboard per customer (charge the next payment now, paid or failed; charge back the last payment). Never built into `bin/`.
- **Stream styles** from the Stripe build, kept: Even grid and Compact list for Paid, Mosaic on Free with the choice kept. The fix round's Compact list change stays: the Why line on each block's lead, design-system widths only.
- **Docs**: ADR 0008 rewritten as "Billing with Mollie"; `docs/how-to/billing.md` (how it works, prices and tax in plain words, the EU total, receipts, environment, the fake, the "Turn on billing" checklist, `users:plan`, admin, benchmarks); architecture §2, §4, §9, §10; troubleshooting; `.env.example`; local setup; the phase spec's change section.

### Components

From the design system: `Card`, `Button`, `SegmentedControl`, `OptionCard`, `StatusBadge`, `Chip`, `DataTable`, `StatTile`, `TextField`, `PageHeader`. Our own, on `/dev/components` with sample amounts at the real prices: `UpgradeChoice`, `PlanBox` (free, finishing, paid, cancelled, past due, paused, receipts), `NoticeBox` (new: a notice with a title and actions), `StreamGrid`, `StreamList`.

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
4. **The payment-method check is 0.01 EUR**, refunded as soon as it is paid.
5. **A make-up payment and a later successful Mollie retry both count**: the second extends the period instead of being refunded. Refunding would need a judgement per case; extending is never wrong for the person.
6. **A renewal that never comes** (no payment by `paid_until` + the grace) is treated like a failure.
7. **A chargeback of the very first payment** with nothing beyond it means Free at once.
8. **The country evidence order** (billing address, card, IBAN, detected, else DE) and **VAT rounded half up**.
9. **`checkout_payment_id`**: Settings asks about the checkout just started, not the newest stored payment; "pending" counts only unsettled statuses (open, pending, authorized). Both came from the smoke run.
10. **Settings polls for 2 minutes at most**, then says it takes longer and stops.
11. **A repeated webhook call while its job is still waiting adds no job.**
12. **A tax number or a VAT ID** satisfies the production check (one of them must be on a German receipt).
13. **The EU total counts by `paid_at` in UTC, after refunds and chargebacks, without the 0.01 EUR checks.** A payment without any evidence counts as DE, so it never adds to the EU total (see "What the product owner should look at").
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

## Benchmarks

This sandbox: 4 cores, Postgres 17 + pgvector in Docker (`shared_buffers` 128 MB). Each benchmark used a database of its own, dropped afterwards.

**Webhook, Settings and `/admin/people`** (`TestBillingBenchmark`, database queue and cache as in production, the fake Mollie on loopback):
- Data: 10,000 people, 2,999 Mollie customers with a subscription (2,400 paid), 35,988 payments, 300,000 processed webhook rows.
- 300 runs for the webhook, 200 for Settings, 100 for the admin page, after warm-ups. Signed in through the test client, so the session read isn't in the numbers.

| | p50 | p95 | max | target |
| --- | --- | --- | --- | --- |
| **Webhook, new payment id** (noted, job queued) | 1.5 ms | **2.3 ms** | 3.2 ms | p95 < 50 ms |
| Webhook, repeated call (job waiting) | 1.2 ms | 1.9 ms | 4.1 ms | |
| **`GET /settings`, payer** | 1.8 ms | **3.2 ms** | 7.0 ms | p95 < 50 ms |
| `GET /settings`, free | 1.8 ms | 3.9 ms | 9.7 ms | |
| **`GET /admin/people`** (counts, year totals, first page) | 25.1 ms | **32.0 ms** | 36.8 ms | p95 < 100 ms |
| `GET /admin/people?paid=true` | 26.4 ms | 32.4 ms | 55.3 ms | |

The webhook's answer and Settings never ask Mollie (the test checks that the fake saw no request).

**The delay test (M1)**: `TestMollieIsNeverAskedInsideATransaction` puts a proxy in front of the fake that counts, at every Mollie request, the app's connections that are idle in a transaction. Upgrade, the subscription, switch, cancel, keep and a full sync asked Mollie at least 10 times, **with 0 transactions open each time**. It passes with `-race`.

**`GET /stream` in each style** (`TestPresentationStreamBenchmark`, one round):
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
3. **Payments without any country evidence count as DE** and so never add to the EU total. With cards and SEPA, Mollie normally gives a country; if many show `vat_evidence = default`, ask the tax adviser whether to ask people for their country.
4. **The receipt wording** (`billing/receipts.go`): the mail says the legal wording is a placeholder. That line must go once the tax adviser has confirmed it; until then billing is off anyway.
5. **The payment-method change flow**: a 0.01 EUR payment at Mollie's checkout, refunded at once. Mollie needs a first payment for a new mandate; people may wonder about the cent. The wording is in the plan box.
6. **The "Turn on billing" checklist** in the how-to: Mollie account and verification, test key, test payments with card and SEPA, live key, tax mode, business details.
7. **The plan box copy** and notices (screenshots), and the Compact list and Even grid designs.
8. **The locked style options say "Private plan"**: that chip text is built into the design system's `OptionCard`; elsewhere the app says "Paid".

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
   go test ./tests/feature -run 'Billing|Checkout|Upgrade|Webhook|Subscri|Receipt|Payment|Charge|Cancel|Switch|Mollie|Plan|Admin|Closing|Hourly|Nobody|UsersPlan|AgentCap'
   go test -race ./internal/billing/... ./billing/...
   ```
   They cover the walk (subscribe → paid features → cancel → Free), one subscription under concurrent webhooks, two checkouts paid at once, cancel, keep, switch and method change, failure and chargeback with the grace, forged and foreign ids, repeated calls, receipts in both tax modes, the EU total, the browser never changing the plan, `users:plan`, the hourly check, `CloseAccount`, the startup config rules, and no Mollie call inside a transaction.
4. **Benchmarks**: `docs/how-to/billing.md` ("Tests and benchmarks") and `docs/how-to/stream.md`.

Checks run before this report:
- `make lint`, `make test`, `npm run check` and `npm run build` pass. `go test -race` passes on `internal/billing`, `billing` and the billing feature tests.
- **CI "Binaries start"** from a clean clone with only the workflow's environment (no `APP_ENV`, so production; a fresh database): gofmt, `go vet`, the internal-imports check, the four binaries built, migrate (34 migrations), `fetcher --once`, `eval`, `queue:ping`, and `worker --stop-when-empty` received the ping. Billing is off there. In the same environment, a key without the seller's details and an unknown tax mode were refused at start, and a complete setup started.
- **Clean checkout**: `npm ci`, types check, `npm run check`, build and `go test -count=1 ./...` pass on a fresh database.

## Known limitations and follow-ups

- **Never run against Mollie, test or live.** The client follows Mollie's documentation and the fake mirrors it. The first test-mode run (checklist step 3) may still find differences, for example in mandate details, SEPA timing, or how Mollie cancels a subscription after repeated failures.
- **The receipt's legal wording is a placeholder**, as are the seller details until they are set.
- **No credit notes** after a refund or chargeback; the receipt stays as it was.
- **No B2B reverse charge** and no VAT ID collection.
- **Rates show as "20 %"** in `vat` mode (a space before the sign): right in German, unusual in English.
- **Account deletion** only has the hook (`billing.CloseAccount`); phase 8 must call it.
- **The `OptionCard` lock chip says "Private plan"** (design system).
- **Saved stays in Mosaic** for every plan.
- **The stream style benchmark measures the server only**; browser rendering was looked at in screenshots, not timed.

## Review findings and fixes
