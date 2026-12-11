# ADR 0008: Billing with Mollie, the plan derived from the payments

Status: accepted · 2026-12-11 (phase 6). Replaces the first version of this ADR, "Billing with Stripe", from the same phase.

## Context

Paid is a subscription, monthly or yearly, sold to consumers in Germany and the EU: tax, receipts, failed payments, chargebacks, an easy way to cancel. Laravel Go v0.3 has no billing package. Phase 6 was first built on Stripe (Checkout, customer portal, Stripe Tax); the product owner then chose **Mollie** instead (2026-12-11). That is the product owner's decision; this ADR records how billing is built on it.

The product owner decided three more things the same day: the prices are €4.00 a month and €40.00 a year; the business will probably be a Kleinunternehmer (§ 19 UStG), to be set up later; and **Mollie comes later**, once the business exists. So this phase builds and tests everything against a fake Mollie, and the app launches with billing off.

Mollie is a payments API, not a billing system. It has no hosted checkout for subscriptions, no customer portal, no tax engine, and no subscription webhooks. A subscription is made by the merchant on a **mandate**, and the mandate comes from a paid **first payment** (`sequenceType=first`). Webhooks carry only an object id, without a signature. Mollie calls the webhook again on every status change, refund and chargeback, retries a failed call 10 times over about 26 hours, and can't reach localhost.

## Decision

**What Mollie does:** the hosted payment page, the payment methods, mandates, recurring charges on the subscription's dates, retries of failed SEPA debits, refunds, and its dashboard.

**What we build ourselves:**

- **Checkout flow:** first payment, then the subscription on its mandate.
- **Our own pages** for Cancel, Keep, Switch interval and Change payment method.
- **The rules** that turn payments into a paid-through date and a plan.
- **The grace period** after a failed payment or a chargeback.
- **The tax mode, the country per payment** and **receipts**.

**The pieces:**

- **A thin Mollie client of our own** (`internal/billing/mollie.go`, `net/http`) behind the provider-neutral `billing.Provider` interface. We didn't use the community client `github.com/VictorAvelar/mollie-api-go`, for three reasons:
  - It sets idempotency keys through one generator per client, so a key of the request's own can't be given safely under concurrency. Our customer, subscription and refund calls need exactly that.
  - It reads its key from the environment by itself.
  - It doesn't retry.

  Our client retries network errors, 5xx, 409 and 429, and follows `_links.next` through paged lists. An action a person waits for has one deadline (`MOLLIE_ACTION_TIMEOUT`, 20 s): a call is tried again only if the deadline leaves room, and when Mollie doesn't answer in time the person is told to try again in a moment and a sync is queued. Every POST carries an `Idempotency-Key`, which is an HMAC of the operation under a per-install key, so two installs on one Mollie account never share keys.

- **Upgrade = a first payment.**
  - The signed-in person's Mollie customer is made (or reused) outside any transaction, under an idempotency key, and stored at once.
  - The first payment is for the first period's price, with `sequenceType=first`, `metadata.user_id`, the purpose and the interval, and a redirect back to Settings.
  - We refuse a second upgrade while a subscription is live or a first payment is being processed. An open first payment is reused if it matches; otherwise it is cancelled where Mollie lets it.
- **The subscription is made by the app** once the first payment is paid:
  - on its mandate;
  - for the same amount;
  - starting one interval later;
  - with the subscription id idempotency key `subscription:<first payment id>`.

  If two checkouts are paid anyway, the second payment is refunded in full, and a second live subscription is cancelled at once. Both are recorded for `/admin/people`.

- **The webhook is only a hint.**
  - `POST /billing/webhook` takes a form `id`, checks its shape, queues a job and answers 200, also for ids we don't know. It sits outside CSRF and the session, and is throttled to 600 calls a minute.
  - The job fetches the payment from Mollie with our key, then finds the person only through `billing_customers` (the payment's customer). The metadata is only cross-checked.
  - A forged id or someone else's payment changes nothing beyond a fetch. The answer comes from Mollie itself, so **the fetch is the security**; there is no signature to check.
- **The plan is derived from the payments, and worked out when it is read.** The sync reads the customer's subscriptions, payments and mandates from Mollie outside any transaction. It then writes them under an optimistic version, so no Mollie call ever runs inside a transaction or under a lock. `internal/billing.StandingOf` chains the paid payments into periods:
  - The first payment starts at the time it was paid.
  - A renewal or make-up payment continues the period before it.
  - `paid_until` is the end of the last paid period.
  - The sync stores `plan_paid_through`: `paid_until`, plus the grace while a subscription is live (a renewal on its way, or the grace after a failure).
  - The plan is worked out from the stored dates **whenever it is read** (`domain.PlanAt`): Paid while a hand-set paid plan hasn't ended or `plan_paid_through` is ahead, else Free. Nothing in it waits for Mollie or a sync, so a paid period ends on time while Mollie is down, a person's sync fails, or billing is switched off. `users.plan` is a cache, refreshed by each sync and by the hourly check, with billing on or off.
- **Failed payments and chargebacks:**
  - The subscription is past due.
  - Settings shows a notice with "Update payment method".
  - The plan stays Paid for the grace (`BILLING_GRACE`, 7 days).
  - After the grace, the app cancels the subscription at Mollie and the plan drops to Free.
  - "Change payment method" while past due (also on Free, while the subscription still runs) is a first payment for the open period: it pays it and gives the new mandate.
  - A subscription Mollie ends itself (repeated failed debits, a revoked mandate) is noted as ended by Mollie, and Settings says the bank ended it; a suspended subscription is cancelled and never counts as live.
- **Refunds:**
  - A refund we issue for a duplicate doesn't touch the period the kept payment paid for.
  - A refund or chargeback of the only payment of a period removes that period: Free at once, unless the grace of a live subscription runs.
- **Cancel** first moves the person's **intent version**, then deletes every live subscription at Mollie at once, storing each the moment Mollie confirms it. Nothing more is charged; Paid runs until `paid_until`.
- **Keep** makes a new subscription on the same mandate, starting at `paid_until`. Nothing is charged now, and it keeps the old price. It never continues a subscription the app ended as a duplicate.
- **The intent version guards every subscription the app makes** (Keep, or the sync after a first payment): right after making it, the app reads the version again, and if a Cancel moved it in between, it ends what it made. Whichever comes first, nothing is left charging.
- **Switch interval** changes the live subscription in place (Mollie's update, a PATCH): the other interval, its configured price, the next payment at `paid_until`. A Cancel at the same moment wins: Mollie refuses to update a cancelled subscription.
- **Change payment method** is a first payment of **0.00 EUR**, by card or PayPal only (Mollie takes a zero amount for those methods alone). Nothing is charged or refunded; its mandate then replaces the subscription's (a PATCH).
- **Prices** come from the configuration (`BILLING_PRICE_MONTHLY`, `BILLING_PRICE_YEARLY`, default 4.00 and 40.00). They are final EUR amounts, the same everywhere. A change applies to new subscriptions only, because a running subscription keeps its amount. Changing what existing subscribers pay would need a notice to them and a new subscription each.
- **Tax** (`BILLING_TAX_MODE`):
  - `small_business` is the default: no VAT is charged or shown as an amount, and every receipt carries the § 19 UStG note.
  - `vat` is kept small: the price includes VAT at the buyer's country's rate (`internal/billing/vat_rates.json`, standard EU rates, DE 19% default), worked out from the price, rounded half up.
  - In both modes each payment stores its country and the evidence for it (billing address, card country, IBAN country, Mollie's detected country, else DE) and its tax mode. `/admin/people` shows, for this calendar year and the last (Europe/Berlin), the total to other EU countries from the **receipts** (kept when an account is closed) after refunds and chargebacks, because the €10,000 EU threshold decides how long the small business rule covers them. Payments without evidence of a country are shown apart and counted into an "at most" figure.
  - No B2B reverse charge yet.
- **Receipts are our own.** Mollie's Sales Invoices API isn't tied to payments or subscriptions, so we don't use it.
  - Each counted payment gets a receipt number from one counter row, so the numbers have no gaps.
  - Each receipt is a `billing_receipts` row and an email in German and English, sent on the `mail` queue from an outbox (`mail_queued_at`), which the hourly check sweeps, so no mail is lost.
  - Settings lists the receipts.
  - The legal wording is a placeholder.
- **Reconciliation:** the job `CheckSubscriptions` runs every hour and:
  - expires plan overrides and refreshes the cached plans from their dates (also with billing off);
  - syncs the people whose paid-through date or grace has passed, or with a refund Mollie refused, with a back-off per person;
  - processes webhook calls whose job was lost;
  - syncs a 1/24 batch of all customers, so everyone is read in full once a day;
  - goes through closed customers, email changes and receipt mails still to send.

  A failure is logged and counted per person; the job fails only when a list can't be read, and isn't retried.
- **Closing an account** (`CloseAccount`) makes the customer a tombstone (`closed_at`, no person) and keeps the payments and receipts for the books. Live subscriptions are ended, open payments cancelled where Mollie lets it, and any paid payment without a receipt refunded in full, also one that arrives later through its webhook: a tombstone's payments never make a subscription.
- **Entitlements** stay in `internal/domain.Plan.Entitlements`, fed by `domain.PlanAt`. `plan_override` (set by `users:plan`) wins over the payments while it is set.
- **Configuration:**
  - Without a key, billing is off, the Upgrade buttons say "Coming soon", and `users:plan` sets plans.
  - Billing off is the launch state, until the business exists (the "Turn on billing" checklist in `docs/how-to/billing.md`).
  - Production takes only `live_` keys, and refuses a halfway setup (a key without the seller's name, address and tax number or VAT ID), an unknown tax mode, and `MOLLIE_API_BASE`.
  - Outside production, only `test_` keys are accepted.
  - A `live_` key with a custom API base is refused everywhere.
- **Tests never reach Mollie.** `internal/billing/molliefake` is an in-memory Mollie behind `httptest`:
  - id-only webhooks;
  - first payment, then mandate, then subscription;
  - deleting a subscription cancels it at once, and a PATCH changes it;
  - the statuses failed, expired, canceled and charged back, SEPA's open, pending, paid or failed, and Mollie's own cancelling and mandate revoking;
  - idempotency keys kept for an hour (409 while one is in flight), refunds going queued, pending, refunded, paged lists, and the minimum amount of each method (zero for a first payment by card or PayPal only).

  `cmd/molliefake` (`make mollie-fake`) serves it for trying the flow locally.

## Consequences

**Gains**

- One code path for every webhook call: "fetch from Mollie, store it". It is safe against repeated, late, forged and out-of-order calls.
- Paying people choose among the methods Mollie offers on the profile (cards, and for the first payment iDEAL, Bancontact and others; renewals then run as card charges or SEPA Direct Debit).
- The prices, the tax mode and the VAT table are ours and visible in the repository.

**Costs**

- We own what Stripe did for us:
  - the tax mode, VAT rates and the country evidence;
  - receipts and their numbering;
  - the grace and dunning rules;
  - switching intervals;
  - payment method changes.

  The tax adviser has to confirm the tax handling (see `docs/how-to/billing.md`).

- There is no customer portal. Every change is a page of ours, with tests.
- Every webhook call costs a few Mollie API reads (the payment, then the customer's subscriptions, payments and mandates). At our volume this is far below Mollie's limits.
- The plan follows Mollie with the delay of a webhook and a queued job. After the checkout, Settings polls for two minutes at most.
- Mollie retries a failed SEPA debit itself and may cancel the subscription after repeated failures or on some bank codes. Our grace runs alongside. A make-up payment can overlap a later successful Mollie retry; the second payment then extends the period instead of being refunded.
- **Nothing has run against the real Mollie API yet**, test or live. The client follows Mollie's documentation and the fake mirrors it; the first test-mode run is step 3 of the "Turn on billing" checklist, and may still find differences.
- Mollie customer ids are kept, also after the account is closed (as tombstones without the person), so a late payment can still be refunded. Account deletion must call `billing.CloseAccount` first, because the tables restrict deletes. Receipts and payments are kept, as bookkeeping requires.
