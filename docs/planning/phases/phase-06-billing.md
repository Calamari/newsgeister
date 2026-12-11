# Phase 6 – Plans and billing (spec)

**Goal:** the paid plan exists, people can subscribe, use the paid features, cancel and drop back to free cleanly. Plan contents live in one place.

**Read first:**
- `AGENTS.md`, `docs/architecture.md` §2 (Plans), §8.2 and §9; ADR 0006.
- `docs/planning/design-changes.md` (Settings: plan box, Recommendations, "Go ad-free"), the mock-up `docs/designs/settings.png`.
- The design system README and the READMEs of `OptionCard`, `StatusBadge`, `Card`, `Button`, `Mosaic`, `StoryTile`, `DataTable`.
- The phase 3, 4 and 5 result files, including the coordinator decisions. Phase 5 has the plan gates (`domain.Plan`, `User.CurrentPlan()`, `users:plan`) and the downgrade rule (earlier recommendations keep their audience).
- Stripe docs for Checkout (subscriptions), the customer portal, webhooks (signature verification, retries, ordering) and Stripe Tax. Use the official `stripe-go` library; check whether Laravel Go has an official billing package first, and use it if it fits.

## Scope

### 1. Entitlements in one place (`internal/domain`)
- `domain.Plan` becomes the only place that says what a plan includes: `Entitlements()` with recipients-only recommendations, combined friends' feed, presentation styles, agent messages per day, and ads (always off for now). Features ask for an entitlement, not for `IsPaid()`.
- The agent's daily cap comes from the plan: free 20 (as now), paid 100. Both configurable (`AGENT_DAILY_MESSAGES_FREE`, `AGENT_DAILY_MESSAGES_PAID`; keep `AGENT_DAILY_MESSAGES` as an alias for free).
- A table test that lists every entitlement for every plan, so a change to plan contents is one visible diff.

### 2. Billing with Stripe
- **Data:** `billing_customers(user_id, stripe_customer_id)`, `billing_subscriptions(id, user_id, stripe_subscription_id, status, price_id, interval, current_period_end, cancel_at_period_end, updated_at)`, `stripe_events(id, type, received_at, processed_at)` for idempotency. `users.plan` is derived from the subscription state, never set by the browser.
- **Prices:** monthly and yearly, as Stripe Price IDs in config (`STRIPE_PRICE_MONTHLY`, `STRIPE_PRICE_YEARLY`). The amounts shown in the app come from the Stripe Price objects (cached, e.g. 1 h), so changing the price needs no deploy. The product owner sets the real amounts.
- **Checkout:** "Upgrade" in Settings and the upgrade teasers start a Stripe Checkout session in `subscription` mode for the signed-in person (`client_reference_id` = user id, one Stripe customer per user, reused). Automatic tax (Stripe Tax), billing address collection, and tax ID collection for businesses. Success and cancel URLs return to Settings with a calm message; the plan switches only when the webhook arrives (show "Finishing your upgrade…" until then, polling briefly).
- **Webhooks** (`/stripe/webhook`, CSRF-exempt, that route only):
  - verify the signature with `STRIPE_WEBHOOK_SECRET`; reject anything else;
  - idempotent by event id; safe against out-of-order delivery (on each relevant event, fetch the current subscription from Stripe and store that, rather than trusting the event's order);
  - events: `checkout.session.completed`, `customer.subscription.created|updated|deleted`, `invoice.paid`, `invoice.payment_failed`;
  - process in a job on its own queue (`billing`), answer 200 fast.
- **Plan from status:** `active` and `trialing` → paid; `past_due` → paid while Stripe retries (Smart Retries), with a notice in Settings to update the payment method; `unpaid`, `canceled`, `incomplete_expired` → free. `cancel_at_period_end` keeps paid until the period ends, and Settings says until when.
- **Customer portal:** "Manage billing" opens the Stripe customer portal (payment method, invoices, switch monthly/yearly, cancel).
- **Cancel button on our own site:** besides the portal, Settings has "Cancel subscription", leading to a confirmation page of ours with one clear "Cancel at the end of the period" button (German law asks for an easy cancel path; phase 8 checks the exact wording). It calls Stripe and shows the end date.
- **Withdrawal right and terms:** Checkout collects consent to the terms (`consent_collection`) and shows a line that the service starts at once. Phase 8 writes the legal texts; here the hooks and placeholders exist.
- **Without Stripe keys:** billing is off, the Upgrade buttons say "Coming soon" (as now), and `users:plan` stays the way to test paid features. Never fake a payment.
- **Admin:** in the admin area, show each person's plan, subscription status and a link to the customer in the Stripe dashboard; a count of paid people. `users:plan` refuses to override a person who has a Stripe subscription (it says so) unless `--force`.

### 3. Dropping back to free
- Recipients-only recommendations already sent keep their audience (phase 5 decision). New ones are public, and the dialog says so again.
- The combined friends' feed turns into the teaser.
- Presentation falls back to Mosaic; the chosen style is remembered for a later upgrade.
- The recommendation default visibility setting is kept but not used.
- The agent cap drops to the free number from the next message.
- A test walks a person through subscribe → use paid features → cancel → period end → free, with webhook fixtures, and checks each step.

### 4. Paid features
- **Recipients-only recommendations and the combined friends' feed:** already built in phase 5; switch them to entitlements.
- **Presentation styles** (`settings.png`, Settings → Presentation): "Mosaic tiles" (free and paid), "Even grid" and "Compact list" (paid). Build both from the design system, in the same style as the stream tiles (signals, "Why?", actions including Recommend, unscored state). Locked options say what the paid plan adds and link to Upgrade. Same ranking and pagination as Mosaic; only the layout changes. Phone layouts for both.
- **Settings plan box** per design-changes: free = "ads later, recommendations always public"; paid = no ads, recipients-only recommendations, the combined friends' feed, presentation styles, more agent messages, and the Morning PDF later (mark it "later"). Shows the price from Stripe, monthly/yearly switch, the period end and status.
- **Settings → Recommendations:** free: read-only "Your recommendations are public on @handle/recommends"; paid: the default "Public / Only the people I send them to" (phase 5 built this; check it).
- Rename the sidebar "Go ad-free" per design-changes if the wording no longer fits ("Upgrade"), and hide it for paid people.

## Tests
- Entitlements table test (§1).
- Webhook signature: valid, invalid, missing, replayed (same id twice), out-of-order events.
- Each status → plan mapping; `cancel_at_period_end`; `past_due` notice.
- The full subscribe → cancel → free walk (§3), with Stripe mocked by an `httptest` server and signed webhook fixtures. Tests never call Stripe.
- Nobody can change their own plan from the browser (try every route with a forged `plan` field).
- A Checkout session is only created for the signed-in person; the webhook can't upgrade someone else (client_reference_id must match the customer stored for that user, or create the link only once).
- Presentation styles: paid can pick them, free can't (server-side check, not only the UI); the stream renders each style.
- `users:plan` refuses to override a Stripe subscription without `--force`.

## Benchmarks
- `GET /stream` in each presentation style: no slower than Mosaic (same data as phase 4: 50k in-window, ~117k in 7 days).
- Webhook endpoint: p95 < 50 ms for the HTTP answer (processing is queued).
- Settings page with the price lookup cached: p95 < 50 ms.

## Docs
- `docs/how-to/billing.md`: Stripe setup in test and live mode (products, the two prices, webhook endpoint and events, portal settings, Stripe Tax), local testing with the Stripe CLI (`stripe listen --forward-to …`), the status → plan table, and `users:plan`.
- `.env.example`: `STRIPE_KEY`, `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET`, `STRIPE_PRICE_MONTHLY`, `STRIPE_PRICE_YEARLY`, the agent caps.
- `docs/troubleshooting.md`: paid in Stripe but free in the app (webhook not arriving, wrong secret, the `billing` worker not running).
- Architecture §2 and §9 updated where the build differs.

## Done when
- With Stripe test keys: a test customer subscribes through Checkout, the plan switches by webhook, paid features work, they cancel on our page or in the portal, and at the period end (or with a test clock) they are back on free with nothing broken. Without keys: everything above is proven with the mocked Stripe and webhook fixtures, and the result file says that the live run is still to do.
- Screenshots of the plan box (free, paid, cancelling, past due), the cancel page, and the three presentation styles (desktop and phone) in `docs/planning/results/phase-06/`.
- `docs/planning/results/phase-06-billing.md` lists what was built, decisions, what to look at and what to test.

## Carried over from phase 5
- `policy` and the social features read the plan through `domain.Plan`; keep it that way and move them to entitlements.
- Account deletion (GDPR, phase 8) must cancel an active Stripe subscription; leave a clear hook for it.
- No real email or payment provider has been run in this sandbox yet.
