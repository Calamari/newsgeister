# Plans and billing

NewsGeister has two plans, Free and Paid (`docs/architecture.md` §2). One place decides what each plan includes: `internal/domain.Plan.Entitlements`. The app asks `User.Entitlements(ctx)`, which works the plan out when it is read (`domain.PlanAt`, below); `users.plan` is only a cache of it.

Paid is a **Mollie** subscription, monthly or yearly. The plan only changes when a payment fetched from Mollie says so. Nothing the browser sends can change it. The design and its reasons are in ADR 0008.

**Billing is off until the business exists.** The product owner has to start the business first, so the app launches without a Mollie key and works fine that way:

- the Upgrade buttons say "Coming soon";
- nobody can subscribe, and nothing is charged;
- `users:plan` (below), which sets `users.plan_override`, is how anyone gets the paid features.

Everything here was built and tested against a local fake of Mollie (`internal/billing/molliefake`). **No real Mollie account, test or live, has been used yet.** The steps for the day billing goes on are in one checklist: "Turn on billing" below. Never put a `live_` key into a development or test environment; the app refuses one there.

## How it works

1. **Upgrade** (in Settings, or on the Friends page) posts to `/billing/checkout`. The server:
   - makes the person's Mollie customer, or reuses it, outside any transaction and under an idempotency key, and stores it at once in `billing_customers`;
   - creates a **first payment** (`sequenceType=first`) for the first period's price, with `metadata.user_id`, the purpose (`upgrade`) and the interval;
   - sets a redirect to `Settings?payment=return#plan` and the webhook `…/billing/webhook`;
   - sends the browser to Mollie's hosted checkout.

   The upgrade is refused while a subscription is live or a first payment is being processed. An open first payment for the same plan is reused; any other open one is cancelled once the new one exists, where Mollie lets it.

   It makes as few calls as it can: for a known customer, the subscriptions and the checkout payment the app started last (`checkout_payment_id`) are read at once, then the payment is made. A new person needs the customer, then the payment.

   **Every action a person waits for** (Upgrade, Cancel, Keep, Switch, Change payment method) has one deadline, `MOLLIE_ACTION_TIMEOUT` (20 s, below the web server's 30 s). A call waits at most `MOLLIE_INTERACTIVE_TIMEOUT` (10 s); a failed call is tried a second time only if the deadline leaves room. When Mollie doesn't answer in time, the person gets "Mollie didn't answer … Try again in a moment" (never an error page) and a sync is queued, so Settings soon shows whatever did happen.

   **Customers left at Mollie are fine.** A customer made for an Upgrade that then timed out, or a checkout nobody paid, stays at Mollie unused; that costs nothing and charges nobody. The app forgets its own row for a customer that never got to a checkout after a day; the next Upgrade makes a new one.

2. **Back from the checkout**, paid or not (the redirect doesn't say), Settings queues one sync for that checkout (once per checkout payment, however often the page is loaded) and drops `?payment=return` from the address. While it waits, it says "Finishing your upgrade…" and reloads the plan box from the stored state every two seconds; the reloads never ask Mollie.
   - If the checkout was cancelled, failed or expired, Settings says "Nothing was charged" and offers Upgrade again.
   - After two minutes without news it stops asking and says "This takes longer than usual. Refresh in a moment, or contact us."
3. **Mollie posts `id=tr_…` to `/billing/webhook`** on every status change of a payment, a refund or a chargeback.
   - The route checks the id's shape, queues `billing.SyncPayment` on the `billing` queue and answers 200, also for ids it doesn't know (Mollie expects that).
   - The route is outside CSRF and the session, and is throttled to 600 calls a minute.
   - A repeated call while its job is still waiting adds no second job: `billing_events.queued_at` says so, one row by its primary key. A job noted but lost is queued again after 15 minutes (by the next call or the hourly check).
   - An id Mollie doesn't know isn't asked about again for 10 minutes, so forged ids cost one Mollie call each, not one per call.
4. **The job fetches the payment from Mollie with our key.** It then finds the person through `billing_customers` (the payment's customer), and only through it. The payment's `metadata.user_id` is cross-checked; a mismatch is logged.
   - **There is no signature on Mollie's webhooks. The fetch is the security:** a forged id finds nothing, and someone else's payment id only syncs that other customer's own person, from Mollie's own data.
5. **The sync** reads the customer's subscriptions, payments and mandates from Mollie, outside any transaction and lock. It writes them under an optimistic version (`sync_version`); if someone else wrote in between, it reads again. Then it makes at most one change at Mollie per round and reads again:
   - **A paid upgrade first payment without a subscription:** create the subscription on its mandate, for the same amount, starting one interval after the payment, with a webhook URL. The idempotency key is `subscription:<payment id>`, so repeated or concurrent calls make exactly one.
   - **A paid first payment while a subscription is live** (two checkouts paid at once): refund it in full, log an error and record it for `/admin/people`. A second live subscription is cancelled at once.
   - **A new valid mandate from the newest first payment** (a payment-method change): it replaces the subscription's mandate (a PATCH of the subscription). A method-change payment with an amount (none is made today) would be refunded and recorded.
   - **Past due beyond the grace:** cancel the subscription at Mollie.
   - **A suspended subscription** (Mollie's state after failures it gave up on) is cancelled; it never counts as live.

   Each subscription the app made is checked against the person's **intent version** right after it is made: Cancel moves the version before it reads anything, so a subscription made at the same moment as a cancellation is ended again at once. A subscription Mollie ended itself (repeated failed debits, a revoked mandate) is noted as such, and Settings says "Your bank declined the payments, so the subscription ended." A live subscription whose mandate went bad shows "Your bank revoked the permission…" with Change payment method.
6. **The plan follows the payments** (`internal/billing.StandingOf`):
   - The paid payments chain into periods. The first starts when it was paid; a renewal or make-up payment continues the period before it.
   - `paid_until` is the end of the last paid period.
   - The sync stores the result in `billing_customers` (`paid_until`, `past_due_since`, `grace_ends`) and the date the payments pay through, `plan_paid_through`, in `billing_customers` and `users`: `paid_until`, plus the grace while a subscription is live (it covers a renewal on its way, or the grace after a failed payment or a chargeback).
   - **The plan is worked out when it is read** (`domain.PlanAt`, and the same rule in SQL): Paid while a hand-set paid plan (`plan_override`) hasn't reached its end, or while `plan_paid_through` is in the future; else Free. It needs nothing but those dates, so **a paid period ends on time even when Mollie can't be asked, a person's sync keeps failing, or billing is switched off**.
   - `users.plan` is a cache of it for lists and counts, brought up to date by every sync and by the hourly check, whether or not billing is on.
7. **Every hour** (`billing.CheckSubscriptions`, `make scheduler`) the app:
   - brings every cached plan up to date with its dates and expires hand-set plans whose `--until` day has passed (also with billing off);
   - syncs the people whose paid-through date or grace has passed, and those with a refund Mollie refused;
   - processes webhook calls whose job was lost;
   - re-reads 1/24 of all customers, so each is read once a day;
   - goes through closed accounts' customers (below);
   - sends email changes that haven't reached Mollie and receipt mails that weren't queued;
   - deletes processed webhook rows after 30 days, and customers that never got to a checkout after a day.

   A person, call or customer that fails is logged, counted and backed off (an hour, doubling up to a day), and the others go on. The check itself only fails when a list can't be read, and it isn't retried (`Tries` 1: the next hour runs anyway), so `failed_jobs` doesn't grow during a partial outage.

### What each action does

| Action                           | Where                                                   | What happens at Mollie                                                                                                            | Plan                                                      |
| -------------------------------- | ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| Upgrade                          | Settings, Friends                                       | First payment, then a subscription on its mandate, starting one interval later                                                    | Paid once the first payment is paid                       |
| Cancel                           | Settings → "Cancel subscription" (our page, one button) | The subscription is deleted at once; nothing more is charged                                                                      | Paid until `paid_until`, then Free                        |
| Keep my subscription             | Settings, after cancelling, until `paid_until`          | A new subscription on the same mandate, starting at `paid_until`, at the old amount; nothing is charged now                       | Stays Paid                                                |
| Switch to yearly / monthly       | Settings                                                | The subscription is changed in place (PATCH): the new interval, the current configured price, the next payment at `paid_until`   | Stays Paid; the new interval is charged from `paid_until` |
| Change payment method            | Settings                                                | A first payment of 0.00 EUR by card or PayPal (the methods Mollie allows a zero amount for); its mandate replaces the subscription's | Unchanged; nothing is charged                             |
| Change payment method (past due) | The "Payment failed" or "Payment needed" notice         | A first payment for the open period at the subscription's amount, any method: it pays the period and gives the new mandate        | Paid again, no gap                                        |

**Settings shows:**

- the price and the interval;
- the status;
- "Paid until …" and the next payment date;
- the payment method ("Visa ••4242", "SEPA DE…1234");
- the actions above;
- the past-due notice, the notice for a mandate gone bad, or for a subscription the bank ended;
- the receipts.

### Failed payments, chargebacks and refunds

- **A failed renewal** (status `failed`, or a SEPA debit returned) makes the subscription past due. Settings shows "Payment failed" with **Update payment method**, and the plan stays Paid for the grace (`BILLING_GRACE`, 7 days from the failure). If nothing is paid by then, the app cancels the subscription at Mollie and the plan drops to Free.
  - Mollie itself retries a failed SEPA debit, and may cancel the subscription after repeated failures or on some bank return codes.
  - A later successful retry ends the past due by itself.
  - If the person paid the period with Update payment method and Mollie's retry then succeeds too, the second payment extends the paid period instead of being refunded.
- **A renewal that never comes** (no payment by `paid_until` + the grace) is treated the same way.
- **A chargeback** follows the same path as a failure: past due from the chargeback, grace, then Free.
  - A chargeback of the very first payment, with no subscription running yet beyond it, means Free at once.
- **Refunds:**
  - Refunds the app issues for duplicates don't touch the paid period. A refund Mollie refuses is recorded, shown on `/admin/people` ("… refunds didn’t go through") and tried again by the hourly check with a growing pause.
  - A refund of the only payment of a period, made in the Mollie dashboard, removes that period: Free at once, unless a live subscription's grace runs.
  - Receipts of refunded or charged-back payments stay as they were, and Settings marks them ("charged back: this period wasn't paid", "refunded"). `/admin/people` marks a person whose payment was charged back, with the period. Credit notes are a follow-up.

## Prices and tax

### Prices

- **€4.00 a month and €40.00 a year** (the product owner's decision). These are the defaults of `BILLING_PRICE_MONTHLY` and `BILLING_PRICE_YEARLY`; set the variables only to change them.
- They are decimal EUR amounts, the final price a person pays, the same in every country, and at least 1.00.
- **A change applies to new subscriptions only:** a running subscription keeps the amount it was made with, and so does Keep. Switch interval uses the current price. Raising the price for existing subscribers would need a notice to them and new subscriptions; that isn't built.

### Tax mode

`BILLING_TAX_MODE` says how the receipts treat VAT.

**`small_business` (the default).** The plan is that the business starts as a Kleinunternehmer under § 19 UStG; the owner confirms this with the tax adviser when setting up the business.

- No VAT is charged, and none is shown as an amount, in Settings or on the receipts. The price is the price.
- Every receipt carries the note "Gemäß § 19 UStG wird keine Umsatzsteuer berechnet." (English: "No VAT is charged under the small business rule, § 19 UStG.").
- The receipt shows the seller's tax number (`BILLING_BUSINESS_TAX_NUMBER`).

**`vat`** is for the day the business charges VAT. It is kept small: correct, not polished.

- The price includes VAT. The rate comes from `internal/billing/vat_rates.json` (EU standard rates, DE 19% the default; `BILLING_VAT_RATES_FILE` replaces the table). A country outside the table is charged the default rate.
- The tax is gross × rate / (100% + rate), rounded half up; the net is gross minus tax. For 4.00 EUR, DE gives 0.64 tax and 3.36 net; AT gives 0.67 tax and 3.33 net.
- The receipts and Settings show the rate, the VAT and the net.

The mode is stored with each payment and each receipt, so a receipt never changes when the mode does later.

### The country of each payment, and the EU total

In both modes, the app stores each payment's country and where it came from (`billing_payments.vat_country` and `vat_evidence`). It takes the first evidence available: the billing address Mollie has, the card's country, the IBAN's country, Mollie's detected country, else DE.

**Why this matters under the small business rule, in plain words:** the rule only covers sales within Germany as long as the sales to consumers in _other_ EU countries stay below **€10,000 in a calendar year** (all EU countries together). Above that, those sales are taxed in the buyer's country, and the small business setup stops working for them. So the app keeps a running total:

- `/admin/people` shows, for this calendar year and the last: "Paid in <year>", "To other EU countries in <year>" against the €10,000, and "Country unknown" with "so at most …" to other EU countries.
- The totals come from the **receipts** (which stay when an account is closed), minus what was refunded or charged back since, in calendar years in **Europe/Berlin**. Payments that made no receipt (nothing was charged) don't count.
- A payment without any evidence of a country falls back to DE on its receipt, so it is not in the EU figure; it is counted in "Country unknown" and in the "at most" figure, which is the one to watch.
- What to do when the total gets close is a question for the tax adviser (below). This page is not legal advice.

### Questions for the tax adviser

Before billing goes on:

1. Does the business qualify for the small business rule (§ 19 UStG), and from when?
2. What happens when the sales to other EU countries near €10,000 in a year: OSS registration, and from which payment on?
3. Is the evidence order above (billing address, card country, IBAN country, detected country) good enough to tell the buyer's country? Do we need to ask the person?
4. In `vat` mode, non-EU buyers are charged DE VAT today. Is that right, or should they be charged none?
5. B2B: no reverse charge and no VAT ID collection today. This is a follow-up if businesses buy.
6. Do our receipts suffice as invoices (§ 14 UStG; small amounts up to 250 EUR under § 33 UStDV), and what does a refund need (credit notes)?

## Receipts

Mollie's Sales Invoices API isn't tied to payments or subscriptions, so the app writes its own receipts.

- Each paid payment that counts (a payment-method change charges nothing and gets none) gets the next number from a single counter row, so the numbers have no gaps, even when payments are processed at once. The number is `BILLING_RECEIPT_PREFIX` + 6 digits, e.g. `NG-000042`.
- The receipt is stored in `billing_receipts`. It stays when the account is closed; the user id is then set to null.
- It is emailed in German and English on the `mail` queue. The receipt row is written with `mail_queued_at` empty and marked once the mail is queued; the hourly check queues any that weren't (a process stopped in between), so a receipt mail can't be lost. The mail has:
  - the amount and, under the small business rule, the § 19 UStG note; in `vat` mode, the net, the VAT rate and the VAT instead;
  - the country;
  - the period;
  - the seller's details (`BILLING_BUSINESS_*`: name, address, tax number, and the VAT ID and email if set).
- Settings lists the receipts under "Receipts".
- **The legal wording of the receipt mail is a placeholder** until the tax adviser confirms it (questions above) and phase 8 brings the legal texts.

## Environment

| Variable                                                 | What                                                                                                                                                                   |
| -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `MOLLIE_API_KEY`                                         | The website profile's API key. Production takes only `live_…` keys; everywhere else only `test_…` keys.                                                                |
| `BILLING_PRICE_MONTHLY`, `BILLING_PRICE_YEARLY`          | The prices in EUR, at least 1.00. Default `4.00` and `40.00`.                                                                                                          |
| `BILLING_TAX_MODE`                                       | `small_business` (default: no VAT, the § 19 UStG note) or `vat`.                                                                                                       |
| `BILLING_WEBHOOK_BASE_URL`                               | Where Mollie sends its webhook calls (`<base>/billing/webhook`). Empty: `APP_URL`. Mollie can't reach localhost (below).                                               |
| `BILLING_GRACE`                                          | How long Paid lasts after a failed payment or a chargeback: `7d` (or a Go duration).                                                                                   |
| `BILLING_BUSINESS_NAME`, `BILLING_BUSINESS_ADDRESS`      | The seller on the receipts; required in production once billing is on. The defaults are placeholders.                                                                  |
| `BILLING_BUSINESS_TAX_NUMBER`                            | The seller's tax number (Steuernummer) on the receipts. In production, this or `BILLING_BUSINESS_VAT_ID` is required once billing is on. The default is a placeholder. |
| `BILLING_BUSINESS_VAT_ID`, `BILLING_BUSINESS_EMAIL`      | Optional lines on the receipts.                                                                                                                                        |
| `BILLING_RECEIPT_PREFIX`                                 | The receipt numbers' prefix (`NG-`).                                                                                                                                   |
| `BILLING_VAT_RATES_FILE`                                 | Another VAT table for `vat` mode (JSON like `internal/billing/vat_rates.json`).                                                                                        |
| `MOLLIE_TIMEOUT`                                         | Timeout of each Mollie call in the background (`20s`, three tries).                                                                                                    |
| `MOLLIE_INTERACTIVE_TIMEOUT`                             | Timeout of each Mollie call while a person waits (`10s`; a second try only if `MOLLIE_ACTION_TIMEOUT` leaves room).                                                    |
| `MOLLIE_ACTION_TIMEOUT`                                  | The deadline of a whole action a person waits for, all its Mollie calls together (`20s`, below the web server's 30 s).                                                 |
| `MOLLIE_API_BASE`                                        | Another API address, **only for the local fake** with a `test_` key. Refused in production, and with a live key everywhere.                                            |
| `AGENT_DAILY_MESSAGES_FREE`, `AGENT_DAILY_MESSAGES_PAID` | The agent's daily caps per plan (20, 100).                                                                                                                             |

Billing is on when `MOLLIE_API_KEY` is set; the prices have defaults.

- In production, a key without the seller's name, address and tax number (or VAT ID) is billing set up halfway: the app refuses to start and names the missing variables.
- Production also refuses a `test_` key and any `MOLLIE_API_BASE` (the CI checks the test key). Everywhere, an unknown `BILLING_TAX_MODE` or a price that isn't one is refused.

Without a key, billing is off, and none of the other variables matter. This is how the app runs until the business exists, and how the CI "Binaries start" step runs.

## Trying it locally

Locally, the fake Mollie (`internal/billing/molliefake`, the one the tests use) stands in for Mollie:

```shell
make mollie-fake    # prints the lines for .env; APP_ENV=local
```

Put the printed lines into `.env` and restart the web server and the worker. The fake listens on your machine's 127.0.0.1, which the app container of `make start` can't reach: to try billing, run the app on your machine (`docker compose stop app`, then `make dev`; see `docs/how-to/local-setup.md`).

- **Upgrade** goes to the fake's checkout page, which says nothing is charged. Its buttons pay with a German card, an Austrian card, PayPal, a Dutch iDEAL/SEPA account or a SEPA payment that stays pending, fail the payment, or cancel it. A payment-method change offers card and PayPal only, as Mollie does for a zero amount.
- `make mollie-fake` lets the app cancel open payments; `go run ./cmd/molliefake -cancelable=false` doesn't, like a card checkout at Mollie, so a checkout can still be paid after the app gave up on it.
- The fake calls the app's webhook with only the payment's id, as Mollie does.
- `/admin/people` links each customer to the fake's dashboard page. There you can renew the subscription (paid), fail the renewal, charge back a payment, cancel the subscription on Mollie's side, or revoke the mandate.
- Like Mollie, the fake keeps idempotency keys for an hour and answers 409 to a request whose key is still in flight; refunds go queued, pending, refunded; lists come in pages with `_links.next`; zero first payments are taken for card and PayPal only, and each method has its minimum.
- The prices are the configured ones (4.00 EUR a month, 40.00 EUR a year by default). Nothing is charged.
- The fake keeps everything in memory. After a restart, the app's rows point at customers the fake doesn't know: run `make migrate-fresh` or delete the `billing_*` rows.

## Turn on billing (the day the business exists)

One checklist for the product owner, in this order. Until it is done, billing stays off and `users:plan` gives the paid features.

1. **Mollie account and verification.**
   - Sign up at mollie.com with the business's details and finish the onboarding: company details, bank account, identity.
   - Add a website profile for the app's domain.
   - In the profile, turn on **cards** (Mollie must approve them for recurring payments; check the profile's status) and **SEPA Direct Debit**. Other first-payment methods such as iDEAL or Bancontact give a SEPA mandate for the renewals, so SEPA Direct Debit must be on for them.
   - There are no webhooks to register: the app sends the webhook URL with each payment and subscription. Mollie's own customer emails can stay on or off; our receipts are the ones that count.
2. **Test key.** Developers → API keys: put the **test** key (`test_…`) into `MOLLIE_API_KEY` on a staging or local setup that Mollie can reach.
   - Mollie can't call `localhost`. Use a tunnel (for example `cloudflared tunnel --url http://localhost:8004`) and set `BILLING_WEBHOOK_BASE_URL` to its HTTPS address.
   - Run a worker for the `billing` and `mail` queues (`make worker` does) and the scheduler.
3. **Test payments with card and SEPA,** in Mollie's test mode (its test checkout lets you pick each outcome):
   - **Card:** upgrade monthly. The plan is Paid; Settings shows "Paid until" a month ahead, "Visa ••…" and the receipt; the receipt mail arrives; the Mollie dashboard shows the customer, the mandate and one subscription starting in a month.
   - **SEPA:** upgrade a second account with a bank method that gives a SEPA mandate. The same checks, with "SEPA …".
   - **Failed:** pick "failed" at the checkout: Settings says "Nothing was charged".
   - On one account: **Change payment method** (a 0.00 EUR card or PayPal payment; the subscription gets the new mandate; check that Mollie's test mode takes the zero amount), **Switch** to yearly (the same subscription, now yearly, its next payment at the old paid-until date), **Cancel** and **Keep** (the subscription deleted, then a new one starting on that date).
   - **Mollie's own endings:** revoke a test mandate in the dashboard; within a day (or at the next payment) Settings says the bank ended the subscription.
   - **Refund** both test payments in the dashboard: both accounts drop to Free at once, and `/admin/people` shows it.
4. **Live key.** Put the **live** key (`live_…`) into production's `MOLLIE_API_KEY`. No `MOLLIE_API_BASE`; `APP_URL` is the public HTTPS address; the worker and the scheduler run. Then upgrade one real account with a real card at the monthly price, check the same points, and refund it in the dashboard.
5. **Tax mode.** With the tax adviser (questions above): keep `BILLING_TAX_MODE=small_business` if the small business rule applies, else set `vat` and check the rate table. Have the receipt wording checked (`billing/receipts.go`); it is a placeholder until then.
6. **Business details.** Set `BILLING_BUSINESS_NAME`, `BILLING_BUSINESS_ADDRESS` and `BILLING_BUSINESS_TAX_NUMBER` (and `BILLING_BUSINESS_VAT_ID`, `BILLING_BUSINESS_EMAIL` if there are any) in production. The app refuses to start in production with a key but without them, so set them before or together with the live key.

Prices only need setting if they differ from €4.00 and €40.00.

## `users:plan`

```shell
go run . users:plan lea paid                  # until taken back
go run . users:plan lea paid --until 2027-03-31   # through that day in Berlin
go run . users:plan lea free                  # takes a hand-set plan back
```

- Sets a plan by hand (`users.plan_override`), for testing and for gifts. While it is set, it wins over Mollie.
- `free` takes it back; the plan is then whatever the Mollie payments give.
- An account with a live Mollie subscription needs `--force` for a hand-set paid plan, since it pays already.
- To end a paid subscription, cancel it in Settings or in the Mollie dashboard.

## Admin

`/admin/people` lists every account with:

- its plan (and whether it was set by hand, until when), worked out from the dates as it is read;
- the subscription's status and interval;
- "Paid until";
- a failed payment;
- refunded duplicates, and a refund that failed;
- a charged-back payment, with the period it should have paid for;
- a link to the customer in the Mollie dashboard.

It also shows the number of paid people; this calendar year's and last year's payments in total, to other EU countries, and of unknown country (see "The country of each payment, and the EU total"); and the refunds Mollie refused, which the hourly check keeps trying. You can filter by handle prefix or paid only. The list pages by id, with no page cap.

## Closing an account

`billing.CloseAccount` (for account deletion in phase 8, which must call it first: the billing tables keep a user from being deleted until it has run):

- **The customer becomes a tombstone at once**, in one transaction: `closed_at` is set and the person is taken off it and off its payments, subscriptions and duplicates (`user_id` null), so the account can be deleted. The payments, the receipts and their tax facts (amount, country, evidence, tax mode) stay for the books; the receipts keep the email they were sent to.
- **Then Mollie is gone through**: every live subscription is ended, open payments are cancelled where Mollie lets them, and every paid payment without a receipt (one that paid for no period the person had) is refunded in full. Payments with a receipt stay: those periods were had.
- **A payment that comes later is refunded too.** A checkout left open in another tab, paid after closing, reaches the app by its webhook; for a tombstone, the job refunds it in full and never makes a subscription. The hourly check goes through closed customers daily for 30 days, and until a failed refund went through.
- If Mollie doesn't answer, a job (`billing.closed`) tries again; the account can be deleted all the same.
- With billing off, it refuses while a stored subscription is live (end it in the Mollie dashboard first).

## An email change

When a person confirms a new email address, the customer is marked (`email_sync_needed`) and a job on the `billing` queue updates the email of their Mollie customer, with retries. If the job can't be queued or keeps failing, the mark stays and the hourly check sends it.

## Tests and benchmarks

The billing tests run against the fake Mollie (an `httptest` server); nothing reaches the internet:

```shell
go test ./internal/billing/... ./internal/domain ./tests/feature -run 'Billing|Checkout|Upgrade|Webhook|Subscri|Receipt|Payment|Charge|Cancel|Switch|Mollie|Plan|Entitlements'
go test -race ./internal/billing/... ./billing/...
```

To run the benchmarks:

```shell
docker compose exec postgres createdb -U postgres newsgeister_billing_bench
BILLING_BENCH_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:5436/newsgeister_billing_bench \
  go test ./tests/feature -run BillingBenchmark -v
docker compose exec postgres dropdb -U postgres newsgeister_billing_bench
```

They measure:

- the webhook's answer;
- Settings for a payer and for a free person;
- `/admin/people` with 10,000 people and 36,000 receipts, everyone and paid only.

They run in-process (the test client, no HTTP server, no session read). The webhook and Settings have a p95 target below 50 ms, `/admin/people` below 100 ms. The HTTP numbers in the phase result were taken against the running `web` and `worker` binaries. `TestPresentationStreamBenchmark` measures `GET /stream` in each presentation style on the stream benchmark's database (`docs/how-to/stream.md`).
