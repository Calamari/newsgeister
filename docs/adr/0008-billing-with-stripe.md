# ADR 0008: Billing with Stripe, the plan read back from Stripe

Status: accepted · 2026-12-11 (phase 6)

## Context
Paid is a subscription, monthly or yearly, sold to consumers in Germany and the EU: VAT on the customer's address, invoices, failed payments and retries, an easy way to cancel. The price isn't decided yet. Laravel Go v0.3 has no billing package (no Cashier). Stripe delivers webhooks at least once, in any order, and sometimes late.

## Decision
- **Stripe Checkout, the customer portal and Stripe Tax, through the official `stripe-go`.** No card form of our own, no tax tables. The amounts are read from the two Price objects (`STRIPE_PRICE_MONTHLY`, `STRIPE_PRICE_YEARLY`), cached for an hour, so the price is set in Stripe only and the app never shows one Stripe doesn't have.
- **One Stripe customer per person, made only when the signed-in person starts Checkout** (`billing_customers`). Webhooks find the person through that table and nothing else: an event can't upgrade anyone but the customer's own person, and a `client_reference_id` that disagrees is ignored.
- **The plan is read back from Stripe.** A verified webhook event is noted by id (`stripe_events`) and answered at once; a job on the `billing` queue lists all of the customer's subscriptions from Stripe and derives the plan from them. The event's own copy of the object is never trusted, so duplicates, late and out-of-order events end in Stripe's latest state. Each person's Stripe reads and writes hold a Postgres advisory lock, so the last write is always from the last read. An hourly check reads Stripe again for paid subscriptions past their period end and processes events whose job was lost.
- **Status → plan:** `active`, `trialing` and `past_due` are Paid (past due with a notice); everything else is Free. A cancelled subscription is Paid until its period end, since Stripe keeps it `active` until then.
- **Cancelling is our own page with one button**, ending at the period end, so it is easy to find (German law asks for a cancel button) and never ends a paid period early. The portal is for payment methods, invoices and switching between monthly and yearly.
- **Entitlements live in `internal/domain.Plan.Entitlements`**, read through `User.Entitlements(ctx)`; `users.plan` is written only by the billing sync and `users:plan`.
- **Without keys billing is off**, the Upgrade buttons say "Coming soon", and `users:plan` sets plans for testing. It refuses to override a live Stripe subscription without `--force`.
- **Tests never reach Stripe**: `internal/billing/stripefake` is an in-memory Stripe behind `httptest` that signs its events like Stripe; `cmd/stripefake` serves it for trying the flow locally.

## Consequences
+ Webhook handling is simple and safe against every delivery order: there is one code path, "read Stripe, store it", for all six events.
+ VAT, invoices, receipts, dunning and card updates are Stripe's.
+ The price can change in Stripe without a deploy.
− Every event costs a Stripe API read (list subscriptions); at our volume far below Stripe's rate limits.
− The plan follows Stripe with a delay of a webhook and a queued job; Settings polls after Checkout until it has changed.
− An outage of the `billing` queue delays plan changes until it works again (the hourly check catches up).
− Stripe customer ids are kept while the person exists; account deletion must call `billing.CloseAccount` first (the tables restrict deletes).
