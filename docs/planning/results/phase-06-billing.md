# Phase 6 – Plans and billing: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-06-billing.md`. How it works and how to set it up: `docs/how-to/billing.md`. Design: ADR 0008.

**No Stripe keys exist in this sandbox, so nothing here ran against Stripe, not even in test mode.** Every flow was proven against a fake Stripe (`internal/billing/stripefake`, an in-memory Stripe API that signs its webhook events the way Stripe does). The amounts in the screenshots (€1.11 a month, €11.11 a year) are **placeholders from that fake**, not a price. A live run with Stripe test keys and `stripe listen` is still to do (How to test it, step 2).

## What was built

- **Entitlements in one place** (`internal/domain/plan.go`): `Plan.Entitlements(caps)` returns, for each plan, recipients-only recommendations, the friends' feed, the presentation styles, agent messages a day, ads (off on both plans for now) and the Morning PDF (paid, "later"). `IsPaid()` is gone. Features ask `User.Entitlements(ctx)`: the agent cap (`agent/reply.go`), the recommend dialog and `social/recommend.go` (through `policy.RecommendationPublic`), the friends' feed (`policy.SeeCombinedFeed`), Settings and the stream. `TestEntitlements` is a table test of every entitlement on every plan. The agent cap is 20 on free (`AGENT_DAILY_MESSAGES_FREE`, with the old `AGENT_DAILY_MESSAGES` still accepted) and 100 on paid (`AGENT_DAILY_MESSAGES_PAID`).
- **Stripe client** (`internal/billing`, framework-free, uses the official `stripe-go` v87 because Laravel Go v0.3 has no billing package). It reads prices (inactive, one-off and custom-amount prices are refused), creates customers, creates Checkout sessions in subscription mode (`client_reference_id`, one customer per person, `automatic_tax`, required billing address, tax ID collection, terms consent when `STRIPE_TERMS_CONSENT=true`, and a placeholder line above the pay button saying the service starts at once), creates portal sessions, lists a customer's subscriptions, cancels at or undoes cancellation at period end, and cancels at once (to close an account). `ParseEvent` checks the signature with a 5-minute tolerance and reads only the event id, its type, the customer and `client_reference_id`.
- **Tables** (migration `2026_12_21_000000_create_billing_tables`):
  - `billing_customers` (person → Stripe customer);
  - `billing_subscriptions` (Stripe's state as last read back);
  - `stripe_events` (event ids, for idempotency and to catch lost jobs; kept for 30 days).
  Both billing tables block deleting a user until `billing.CloseAccount` has run.
- **Checkout**:
  - `POST /billing/checkout` takes `monthly` or `yearly` and works only for the signed-in, verified person. It is throttled to 10 a minute.
  - It is refused while the person has a subscription that hasn't ended.
  - It makes the Stripe customer under a per-person Postgres lock, so a double click makes one customer.
  - It sends the browser to Stripe (`inertia.Location`).
  - On return, `Settings?checkout=done#plan` shows "Finishing your upgrade…" and polls the plan box every 2 s. After 30 s it says Stripe is slow and polls every 10 s. `?checkout=cancelled` says nothing was charged.
- **Webhook** at `POST /stripe/webhook`, a bare route with no session or CSRF:
  - The signature is checked. A bad or missing one gets 400; billing off gets 404.
  - The event id is recorded and the answer is 200.
  - The six events in the spec queue `billing.sync` on the new `billing` queue; any other event is answered and ignored.
  - The job lists **all of the customer's subscriptions from Stripe**, stores them and sets `users.plan`. Every event, whatever its kind or order, ends in Stripe's current state.
  - The person is found only through `billing_customers`, which only the person's own Checkout start writes. A `client_reference_id` that doesn't match is logged and ignored.
  - A delivery that repeats an event already processed does nothing. A repeat within a minute of the first delivery doesn't queue a second job. After a minute it queues one again (the first job may be lost).
- **Status → plan**:
  - `active`, `trialing` and `past_due` give Paid; past due also shows a notice.
  - `unpaid`, `incomplete`, `incomplete_expired`, `canceled` and `paused` give Free; unpaid and incomplete each show a notice.
  - A subscription with `cancel_at_period_end` (or `cancel_at`) stays Paid, and Settings says until when.
  - A person with no subscription keeps the plan `users:plan` gave them.
- **Hourly `billing.check`** (scheduler, one runner):
  - It reads Stripe again for paid subscriptions more than 1 h past their period end.
  - It processes events that were never processed, received more than 15 min ago, up to 3 days back.
  - It prunes processed events after 30 days.
- **Portal**: "Manage billing" (`POST /billing/portal`) returns to `/settings#plan`. A free person who still has a Stripe customer gets an "Invoices" button.
- **Our own cancel page** `/billing/cancel`:
  - It says what happens and has one primary button, "Cancel at the end of the period".
  - Settings then says "Cancelled. You keep Paid until 11 January 2027" and offers "Keep my subscription" (`DELETE /billing/cancel`).
  - Each change reads Stripe's answer back under the lock.
- **Back on Free**:
  - Earlier recipients-only recommendations keep their audience.
  - New recommendations are public, and the dialog says so again to someone whose default was recipients-only (`wasPrivate`).
  - The friends' feed becomes the teaser, which now has an Upgrade button with the monthly price.
  - The stream goes back to Mosaic. The chosen style is kept, and Settings says it comes back with Paid.
  - The recommend default is kept but not used.
  - The agent cap drops from the next message.
- **Paid styles**:
  - **Even grid** (`StreamGrid`): the tall `StreamTile`, 3 columns, 2 below 1080 px and 1 at 720 px.
  - **Compact list** (`StreamList`): one card with a row per story holding a small cover, source and time, the title, "Why?" (when shown everywhere), the signal bars and the actions. On phones the cover is square and the signals and actions go below.
  - Both reuse the tile's meta line and actions, which are now `StoryMeta` and `StoryActions`, extracted from `StreamTile`.
  - The server checks the style: a style the plan doesn't include is refused unless it is the kept choice sent back unchanged.
  - The stream gets the effective style as a prop (`presentation`).
  - Shuffle layout exists only in Mosaic.
- **Settings**:
  - The plan box (`PlanBox`) shows what Free has and what Paid adds, including "100 agent messages a day instead of 20" and "The Morning PDF · later".
  - The price comes from Stripe through `Intl` ("€1.11 a month, VAT included", or "plus VAT" for exclusive prices).
  - It has a Monthly/Yearly switch and Upgrade. It shows the status, the billing interval, the start of the next period and the cancelling, past due, unpaid and incomplete notices, plus Manage billing and Cancel subscription.
  - The Presentation card offers the three `OptionCard`s, locked on free.
  - Recommendations is read-only on free and the default choice on paid; this card was already built in phase 5.
- **"Coming soon"**: shown when billing is off, and also while the monthly price can't be read from Stripe. No made-up price is ever shown.
- **Sidebar**: "Go ad-free" is now "Upgrade" and is hidden for paid people (`auth.user.paid`).
- **Admin** `/admin/people`: the paid count and the number of people, a filter for everyone or paid only, a handle prefix search, and per person the plan, the newest subscription (status, monthly or yearly, period end, cancelled) and the customer id linked to the Stripe dashboard (the test dashboard with a test key). It has 50 people a page.
- **`users:plan`**: refuses an account with a live Stripe subscription. It does so only when the account has one; with `--force` it warns and the forced plan lasts until Stripe next reports on the subscription.
- **Billing off without keys**:
  - Billing is on only when `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET` and both prices are set.
  - If only some are set, it logs a warning and stays off outside production. Production refuses to start.
  - Production also refuses `STRIPE_API_BASE`. Outside production a live key is refused. Anywhere, a key that isn't `sk_` or `rk_` is refused.
  - CI needs nothing new.
- **Price cache**: the amounts are read from the two Price objects and cached (`cache.Flexible`): fresh for `STRIPE_PRICE_TTL` (1 h), then served for up to a day while being read again. The read is bounded at 5 s. After a failed read, Stripe isn't asked again for a minute.
- **Account deletion hook**: `billing.CloseAccount(ctx, userID)` cancels live subscriptions at once and deletes the billing rows. It is for the account deletion in phase 8.
- **`cmd/stripefake`** (`make stripe-fake`): runs the fake Stripe on 127.0.0.1:12111 to try the whole flow locally without keys. It has a pretend Checkout page ("Nothing is charged") and a pretend portal where you can cancel at period end, fail the next payment, give up retrying, or jump to the period end. It is not in `bin/`, and production refuses its address.
- **Docs**:
  - `docs/how-to/billing.md`: test and live setup, the two prices, the webhook endpoint and its six events, portal settings, Stripe Tax, the Stripe CLI and test cards, the fake, the status → plan table, `users:plan`, admin and the benchmarks.
  - `.env.example`: STRIPE_KEY, STRIPE_SECRET, STRIPE_WEBHOOK_SECRET, both prices, TTL, terms consent, timeout, the API base and the two agent caps.
  - `docs/troubleshooting.md`: "Plans and billing", including paid in Stripe but free in the app.
  - Architecture §2 (plans, agent caps, billing summary), §4.1, §9 (the three tables) and §10.
  - ADR 0008 (billing design).
  - The `billing` queue in local-setup, plus the agent and social how-tos.

### Components

From the design system: `Card`, `Button`, `SegmentedControl`, `OptionCard`, `StatusBadge`, `Chip`, `DataTable`, `StatTile`, `TextField`, `CoverArt`, `PageHeader`.

New ones of our own are on `/dev/components`; their CSS is in `resources/css/components.css` and uses tokens only:
- **UpgradeChoice** (with the price helpers `formatAmount`, `priceLine` and `formatDay`), shown on Settings and the friends teaser;
- **PlanBox**, shown on `/dev/components` in six states with sample amounts labelled as such;
- **StreamGrid** and **StreamList**, built with `StoryMeta` and `StoryActions`.

Pages: `Billing/Cancel` and `Admin/People/Index`. A People link was added to the admin nav.

## Decisions taken without the product owner

1. **The plan is always read back from Stripe; the event's own copy is never used.** One code path ("list the customer's subscriptions, store them, set the plan") serves all six events and makes duplicates, late events and out-of-order events harmless without comparing timestamps. Each event costs one Stripe API call, far below Stripe's limits at our size.
2. **The person is found only through `billing_customers`**, made by the signed-in person's own Checkout start. Metadata and `client_reference_id` are never used to find someone, so a webhook can't upgrade anyone else, even if it is crafted with a leaked webhook secret but no API key.
3. **No idempotency key when creating the Stripe customer.** A key derived from the user id would collide between databases sharing one Stripe test account (two developers, a CI and a laptop). A per-person Postgres advisory lock around "look up or create" covers double clicks instead.
4. **Checkout is refused while a subscription hasn't ended**, including `unpaid`, `incomplete` and `past_due`. Those people get Manage billing instead, so nobody ends up paying twice.
5. **`past_due` is Paid with a notice; `unpaid` and `incomplete` are Free with a notice; `paused` is Free.** This follows the spec for the first two. `paused` only exists with trials without a payment method, which we don't offer.
6. **The cancel page cancels only at the period end, never at once**, and the portal should not offer cancelling (how-to, portal settings). Cancelling at once would end a paid period early and raises refund questions. "Keep my subscription" undoes the cancellation until the end date.
7. **`STRIPE_TERMS_CONSENT` defaults to false.** Stripe refuses Checkout with terms consent until a terms of service URL is set in the dashboard, so true by default would break the first test run. The hook exists and is tested with the setting on.
8. **The line about the service starting at once** (`billing.SubmitMessage`, shown above Stripe's pay button) is placeholder wording. The legally required text, the consent to the immediate start and losing the right of withdrawal, needs a lawyer.
9. **"Coming soon" also while the price can't be read**, rather than an Upgrade button with no price. After a failed read the app doesn't ask Stripe again for a minute, and each read is bounded at 5 s, so a slow Stripe can't hold Settings up.
10. **A webhook delivery repeating an event that is still being processed queues another job only after a minute.** A dispatch that failed after the event was recorded is retried by Stripe's own retry (minutes later) or the hourly check, while a replay within the signature tolerance can't flood the queue.
11. **The friends teaser has an Upgrade button for the monthly price**, starting Checkout at once; the yearly choice is in Settings.
12. **A free person may send back the style kept from Paid** (the Settings form always sends the stored choice). Any other paid style is refused with "This presentation style comes with the paid plan."
13. **Saved stays in Mosaic** for every plan; the spec names only the stream.
14. **The admin page lists everyone, 50 a page, newest first**, with the newest subscription. The Stripe dashboard link goes to the test dashboard when the key is a test key.
15. **The fake Stripe is in the repository** (`internal/billing/stripefake` and `cmd/stripefake`). The tests need it, and it lets anyone try the paid flow without an account. It is never built into `bin/`, and production refuses `STRIPE_API_BASE`.
16. **`STRIPE_KEY` is accepted but unused.** Checkout is a redirect; the publishable key would only be needed for an embedded form.

## Smoke run results

The real app (`bin/web`, `bin/worker --queue=mail,billing`) ran on a copy of the development database. It used **the fake Stripe as a separate process** (`cmd/stripefake`), with the webhook posted over HTTP to the running app and signed with `whsec_local_fake`, and Playwright at deviceScaleFactor 2. @mara was subscribed to the 27 sources of the earlier phases' smoke reader, about 870 stories in the window. Afterwards the database was dropped and all processes stopped.

1. **Free**: the plan box showed "€1.11 a month, VAT included"; Yearly switched it to "€11.11 a year, VAT included". The friends teaser showed Upgrade with the monthly price.
2. **Upgrade → Checkout**: the browser went to the fake's Checkout (`/checkout/cs_test_fake0002`). I paused the worker (`SIGSTOP`) and paid. The app came back to `/settings?checkout=done` showing **"Finishing your upgrade…"**. After the worker resumed, the box turned **Paid in about 1.3 s without a reload** (polling). The fake recorded the session parameters: `client_reference_id`, `customer`, `automatic_tax`, address and tax ID collection, terms consent and the submit text.
3. **Paid features**: the three styles were chosen in Settings and the stream rendered each one (screenshots). The friends' combined feed showed.
4. **Cancel page**: "Cancel at the end of the period" led to the toast "You keep the paid plan until 11 January 2027". The plan box said cancelled until then, and "Keep my subscription" brought it back ("Your subscription goes on.").
5. **Past due**: in the fake portal, "Fail the next payment" led to the past-due notice while still Paid. "Jump to the period end" renewed the subscription: active, next period 11 February 2027.
6. **Admin** `/admin/people` (as @jonas, made admin): paid count 2 (@mara by Stripe, @lea by `users:plan`, shown as "none (set on the server)"), @mara active, monthly, with the customer id.
7. **Cancel → period end → Free**: after "Jump to the period end" the box showed **Free** with "Invoices", the Presentation card said "Your stream shows Mosaic tiles on Free; Even grid comes back when you upgrade again", and the stream rendered Mosaic.
8. **Bad signatures against the running app**: a wrong signature got 400, no signature got 400, and an unauthenticated POST to `/billing/checkout` with `{"plan":"paid"}` got 403 (CSRF). 11 events were delivered and all 11 processed. Each `billing.sync` took 3–13 ms; each webhook answer took 0.8–2.3 ms.

The browser console showed only `409 (Conflict)` for each Checkout and portal start. That is Inertia's external redirect (`X-Inertia-Location`), as designed.

| Screen | 1440 px | 390 px |
| --- | --- | --- |
| Plan box, free (placeholder price) | [plan-free-1440](phase-06/plan-free-1440.png) | |
| Plan box, finishing the upgrade | [plan-finishing-1440](phase-06/plan-finishing-1440.png) | |
| Plan box, paid | [plan-paid-1440](phase-06/plan-paid-1440.png) | |
| Plan box, cancelling | [plan-cancelling-1440](phase-06/plan-cancelling-1440.png) | |
| Plan box, past due | [plan-past-due-1440](phase-06/plan-past-due-1440.png) | |
| Plan box, back on free (with Invoices) | [plan-free-after-1440](phase-06/plan-free-after-1440.png) | |
| Presentation card, style kept on free | [presentation-kept-1440](phase-06/presentation-kept-1440.png) | |
| Settings, whole page (free) | [settings-free-1440](phase-06/settings-free-1440.png) | |
| Cancel page | [cancel-1440](phase-06/cancel-1440.png) | [cancel-390](phase-06/cancel-390.png) |
| Stream, Mosaic | [stream-mosaic-1440](phase-06/stream-mosaic-1440.png) | [stream-mosaic-390](phase-06/stream-mosaic-390.png) |
| Stream, Even grid | [stream-grid-1440](phase-06/stream-grid-1440.png) | [stream-grid-390](phase-06/stream-grid-390.png) |
| Stream, Compact list | [stream-list-1440](phase-06/stream-list-1440.png) | [stream-list-390](phase-06/stream-list-390.png) |
| Friends teaser with Upgrade | [friends-teaser-1440](phase-06/friends-teaser-1440.png) | |
| Admin people | [admin-people-1440](phase-06/admin-people-1440.png) | |
| The fake's Checkout page (not Stripe) | [fake-checkout-1440](phase-06/fake-checkout-1440.png) | |

## Benchmarks

This sandbox: 4 cores, Postgres 17 + pgvector in Docker (`shared_buffers` 128 MB), Go's default `GOGC` unless noted. Each benchmark used a database of its own, dropped afterwards.

**Webhook and Settings** (`TestBillingBenchmark`, database queue and database cache as in production, fake Stripe on loopback):
- Data: 10,000 people, 2,999 with a Stripe customer and subscription (2,400 paid) and 300,000 processed events.
- Method: 300 runs for the webhook and 200 for Settings, after 2 warm-ups.
- Settings is requested signed in through the test client (`ActingAs`), so the production session read isn't in the number.

| | p50 | p95 | max | target |
| --- | --- | --- | --- | --- |
| **Webhook, new event** (signature, insert, job queued) | **0.8 ms** | **1.2 ms** | 1.7 ms | p95 < 50 ms |
| Webhook, replayed event | 0.4 ms | 0.6 ms | 1.7 ms | |
| **`GET /settings`, price cached**, paid person with a subscription | **1.6 ms** | **2.2 ms** | 4.3 ms | p95 < 50 ms |
| `GET /settings`, price cached, free person | 1.6 ms | 2.2 ms | 3.2 ms | |
| `GET /settings`, price not cached (two reads from the fake on loopback) | 3.1 ms | 4.2 ms | 5.8 ms | – |

Both targets are met by a wide margin. The uncached row includes no real network: a read from Stripe itself costs a round trip, roughly 100–300 ms from Europe, once an hour.

**`GET /stream` in each style** (`TestPresentationStreamBenchmark`):
- Setup: a fresh phase 4 seed (`TestStreamBenchmark`, 50k in the window, about 117k over 7 days, seeded in 41 s), then `CHECKPOINT`; @bench put on Paid; 0 rules.
- Method: cache miss on every request; the styles interleaved (mosaic, grid, list, then again) so drift hits each alike; 100 requests per style per round; p50 / p95 / max in ms.

| Round | Mosaic | Even grid | Compact list |
| --- | --- | --- | --- |
| 1 | 104.7 / 136.6 / 165.9 | 103.7 / **155.4** / 183.5 | 105.9 / 130.3 / 154.0 |
| 2 | 109.9 / **157.4** / 205.7 | 108.7 / 132.9 / 162.9 | 111.4 / 138.1 / 193.9 |
| 3 | 107.0 / 149.5 / 203.8 | 108.9 / 148.7 / 216.4 | 106.7 / **166.1** / 213.3 |
| `GOGC=400` | 104.1 / 135.0 / 189.5 | 103.9 / 142.3 / 193.6 | 103.8 / **156.4** / 189.9 |

The server does the same work for every style: the same ranking, the same blocks, and one extra string prop. The p50s are within 1.5 ms of each other in every round, so **no style is slower than Mosaic** (the test checks p50 within 5 % of Mosaic and passed all four rounds). The p95s swing by ±15 ms between rounds and styles, and **Mosaic itself missed phase 4's 150 ms once (157.4 ms)**; grid missed it once (155.4) and list twice (166.1, 156.4, the second at `GOGC=400`). This is the garbage-collection tail phases 4 and 5 recorded, not a style effect, and phase 4's in-process rank ran at p50 109 / p95 137 ms on this seed. Rendering time in the browser was not measured.

## What the product owner should look at

1. **Set the price in Stripe** (two recurring Prices, EUR, inclusive tax behaviour). The app shows whatever they say; the screenshots' €1.11 and €11.11 are placeholders from the fake.
2. **Do the live run with test keys** (How to test it, step 2). It never ran against Stripe here.
3. **Legal text**: the line above the pay button and the consent to starting at once (decision 8), the terms of service URL (decision 7), the "easy cancel" page (decision 6). The cancel page's copy is in `resources/js/pages/Billing/Cancel.tsx`.
4. **The plan box copy** (screenshots): what Free has, what Paid adds, the notices for past due, unpaid and incomplete, and "Billed monthly (… VAT included). The next period starts on …".
5. **The locked style options say "Private plan"**. That chip text is built into the design system's `OptionCard` (from before ADR 0006 renamed the plans); elsewhere the app says "Paid". It needs a design system change.
6. **The Compact list and Even grid designs** (screenshots, desktop and phone) were made from the tile's parts without a mock-up.
7. **The agent caps** of 20 and 100, and that Paid has no other limits.
8. **Portal settings** in the Stripe dashboard (how-to step 4), especially turning off cancelling in the portal.

## How to test it

1. **Without keys** (as built here):
   ```sh
   make start && go run . migrate && make seed-social
   make stripe-fake              # prints the STRIPE_… lines; put them in .env (APP_ENV=local)
   make dev                      # web, worker (works the billing queue), Vite
   ```
   Sign in as @mara (`newsgeister-demo`), go to Settings → Upgrade, and pay on the fake's page. Then use Manage billing in the fake portal to try past due, unpaid and period end, and Cancel subscription to reach the cancel page. Choose the styles in Settings → Presentation. `go run . users:make-admin jonas` opens http://127.0.0.1:8000/admin/people.
2. **With Stripe test keys** (still to do): follow `docs/how-to/billing.md` (Stripe setup, test mode), then run `stripe listen --forward-to localhost:8000/stripe/webhook --events checkout.session.completed,customer.subscription.created,customer.subscription.updated,customer.subscription.deleted,invoice.paid,invoice.payment_failed`, put its `whsec_…` into `.env`, and pay with `4242 4242 4242 4242`. Use a test clock to reach the period end.
3. **Without any Stripe setting**: Upgrade says "Coming soon"; `go run . users:plan mara paid` unlocks the paid features.
4. **Tests**:
   ```sh
   go test ./internal/domain ./internal/policy ./internal/billing/...
   go test ./tests/feature -run 'Billing|Checkout|Upgrade|Webhook|Replayed|Repeated|OutOfOrder|Customers|EachStatus|Subscribe|RecommendDialog|Cancelling|Prices|NoPrice|Nobody|UsersPlan|Hourly|Closing|AgentCap|OldAgent|TheAdminSees'
   ```
   The feature tests cover:
   - the walk: subscribe → paid features → cancel → period end → free;
   - signatures: valid, invalid, missing, stale, replayed;
   - events out of order;
   - an event for another customer, and a forged `client_reference_id`;
   - every status → plan, including `cancel_at_period_end` and the past-due notice;
   - a forged `plan`/`presentation`/`status` on every route that takes input (from `route:list`);
   - Checkout only for the signed-in person, with one customer;
   - the server's style check and the stream's `presentation` prop per style;
   - `users:plan --force`;
   - the price cache and a failed price read;
   - the hourly check (lost events, overdue subscriptions);
   - `CloseAccount`;
   - the agent cap from the next message.
5. **Benchmarks**: `BILLING_BENCH_DATABASE_URL=…/newsgeister_billing_bench go test ./tests/feature -run BillingBenchmark -v` on an empty database. `TestPresentationStreamBenchmark` runs on the stream benchmark's database after `TestStreamBenchmark` (`docs/how-to/stream.md`).

Checks run before this report:
- `make lint` and `make test` pass. `npm run check` and `npm run build` pass. `go test -race` passes on `internal/billing`, `internal/domain`, `internal/policy` and the billing feature tests.
- **CI "Binaries start"** passed from a clean `git archive` with no `.env`, a fresh database and only the workflow's environment: migrate (30 migrations), `fetcher --once`, `eval`, `queue:ping`, `worker --stop-when-empty` received the ping. In the same environment a half-done Stripe setup and `STRIPE_API_BASE` were refused at start, and a complete setup started.
- **Clean checkout**: `npm ci`, build, types check, `npm run check`, `go vet ./...` and `go test -count=1 ./...` all passed on a fresh database.

## Known limitations and follow-ups

- **Never run against Stripe.** The fake implements the API calls and events the app uses, as documented for API version 2026-11-18. Real Stripe may differ in details the fake doesn't model: Checkout with delayed payment methods (SEPA), 3-D Secure, proration when switching monthly/yearly in the portal, and the exact `customer.subscription.updated` sequence of a test clock. Because every event leads to reading Stripe's state back, such differences should only change *when* the plan updates, not *what* it becomes.
- **The legal pieces are placeholders**: the submit line, terms consent (off by default), withdrawal right; the Impressum and terms belong to phase 8.
- **Account deletion** only has the hook (`billing.CloseAccount`); phase 8 must call it.
- **Settings polls for as long as it stays open** after `?checkout=done` while the plan is still free (every 10 s after the first 30 s). If the webhook never comes, the troubleshooting entry explains what to check.
- **While Stripe can't be read, Upgrade says "Coming soon"**, which is misleading during an outage ("Upgrade is unavailable right now" would be more honest). It is a one-line change if the product owner prefers it.
- **The `OptionCard` lock chip says "Private plan"** (design system); see above.
- **Saved stays in Mosaic** (decision 13).
- **The stream style benchmark measures the server only**; browser rendering of the three styles was looked at in screenshots, not timed.
- **Settings benchmark without the session read**: the test client signs in in memory; production adds one session query (database sessions).
- **`users:plan --force` over a live subscription lasts until Stripe next reports** (an event or the hourly check of overdue subscriptions); that is documented, not prevented.

## Review findings and fixes
