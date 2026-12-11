# Plans and billing

NewsGeister has two plans, Free and Paid (`docs/architecture.md` §2). One place decides what each plan includes: `internal/domain.Plan.Entitlements`. The app asks `User.Entitlements(ctx)` and never reads `users.plan` anywhere else.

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

   The upgrade is refused while a subscription is live or a first payment is being processed. An open first payment for the same plan is reused; any other open one is cancelled first.

2. **Back from the checkout**, paid or not (the redirect doesn't say), Settings queues a sync. While it waits, it says "Finishing your upgrade…" and reloads the plan box every two seconds.
   - If the checkout was cancelled, failed or expired, Settings says "Nothing was charged" and offers Upgrade again.
   - After two minutes without news it stops asking and says "This takes longer than usual. Refresh in a moment, or contact us."
3. **Mollie posts `id=tr_…` to `/billing/webhook`** on every status change of a payment, a refund or a chargeback.
   - The route checks the id's shape, queues `billing.SyncPayment` on the `billing` queue and answers 200, also for ids it doesn't know (Mollie expects that).
   - The route is outside CSRF and the session, and is throttled to 600 calls a minute.
   - A repeated call while its job is still waiting adds no second job.
4. **The job fetches the payment from Mollie with our key.** It then finds the person through `billing_customers` (the payment's customer), and only through it. The payment's `metadata.user_id` is cross-checked; a mismatch is logged.
   - **There is no signature on Mollie's webhooks. The fetch is the security:** a forged id finds nothing, and someone else's payment id only syncs that other customer's own person, from Mollie's own data.
5. **The sync** reads the customer's subscriptions, payments and mandates from Mollie, outside any transaction and lock. It writes them under an optimistic version (`sync_version`); if someone else wrote in between, it reads again. Then it makes at most one change at Mollie per round and reads again:
   - **A paid upgrade first payment without a subscription:** create the subscription on its mandate, for the same amount, starting one interval after the payment, with a webhook URL. The idempotency key is `subscription:<payment id>`, so repeated or concurrent calls make exactly one.
   - **A paid first payment while a subscription is live** (two checkouts paid at once): refund it in full, log an error and record it for `/admin/people`. A second live subscription is cancelled at once.
   - **A paid payment-method check (0.01 EUR):** refund it in full.
   - **A new valid mandate from the newest first payment:** it replaces the subscription's mandate.
   - **Past due beyond the grace:** cancel the subscription at Mollie.
6. **The plan follows the payments** (`internal/billing.StandingOf`):
   - The paid payments chain into periods. The first starts when it was paid; a renewal or make-up payment continues the period before it.
   - `paid_until` is the end of the last paid period.
   - The plan is Paid while `paid_until` is in the future. With a live subscription, it also stays Paid while the renewal is on its way, or for the grace after a failed payment or a chargeback.
   - The result is stored in `billing_customers` (`paid_until`, `past_due_since`, `grace_ends`, `plan_paid_through`) and `users.plan`.
7. **Every hour** (`billing.CheckSubscriptions`, `make scheduler`) the app:
   - syncs the people whose paid-through date or grace has passed;
   - processes webhook calls whose job was lost;
   - re-reads 1/24 of all customers, so each is read once a day;
   - expires hand-set plans whose `--until` day has passed;
   - deletes processed webhook rows after 30 days.

   A person whose sync keeps failing backs off, and the others go on.

### What each action does

| Action                           | Where                                                   | What happens at Mollie                                                                                                            | Plan                                                      |
| -------------------------------- | ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| Upgrade                          | Settings, Friends                                       | First payment, then a subscription on its mandate, starting one interval later                                                    | Paid once the first payment is paid                       |
| Cancel                           | Settings → "Cancel subscription" (our page, one button) | The subscription is deleted at once; nothing more is charged                                                                      | Paid until `paid_until`, then Free                        |
| Keep my subscription             | Settings, after cancelling, until `paid_until`          | A new subscription on the same mandate, starting at `paid_until`, at the old amount; nothing is charged now                       | Stays Paid                                                |
| Switch to yearly / monthly       | Settings                                                | The subscription is cancelled; a new one on the same mandate starts at `paid_until`, at the current configured price              | Stays Paid; the new interval is charged from `paid_until` |
| Change payment method            | Settings                                                | A first payment of 0.01 EUR at the checkout, refunded in full as soon as it is paid; its mandate then replaces the subscription's | Unchanged                                                 |
| Update payment method (past due) | The notice in Settings                                  | A first payment for the open period at the subscription's amount: it pays the period and gives the new mandate                    | Paid again, no gap                                        |

**Settings shows:**

- the price and the interval;
- the status;
- "Paid until …" and the next payment date;
- the payment method ("Visa ••4242", "SEPA DE…1234");
- the actions above;
- the past-due or paused notice;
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
  - Refunds the app issues for duplicates and for the 0.01 EUR check don't touch the paid period.
  - A refund of the only payment of a period, made in the Mollie dashboard, removes that period: Free at once, unless a live subscription's grace runs.
  - Receipts of refunded or charged-back payments stay as they were. Credit notes are a follow-up.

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

- `/admin/people` shows "Paid in <year>" and "To other EU countries in <year>", against the €10,000.
- The totals count paid payments of the current calendar year, minus refunds and chargebacks, without the 0.01 EUR payment-method checks.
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

- Each paid payment that counts (not the 0.01 EUR check) gets the next number from a single counter row, so the numbers have no gaps, even when payments are processed at once. The number is `BILLING_RECEIPT_PREFIX` + 6 digits, e.g. `NG-000042`.
- The receipt is stored in `billing_receipts`. It stays when the account is closed; the user id is then set to null.
- It is emailed in German and English on the `mail` queue, with:
  - the amount and, under the small business rule, the § 19 UStG note; in `vat` mode, the net, the VAT rate and the VAT instead;
  - the country;
  - the period;
  - the seller's details (`BILLING_BUSINESS_*`: name, address, tax number, and the VAT ID and email if set).
- Settings lists the receipts under "Receipts".
- **The legal wording of the receipt mail is a placeholder** until the tax adviser confirms it (questions above) and phase 8 brings the legal texts.

## Environment

| Variable                                                 | What                                                                                                                                                                   |
| -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `MOLLIE_API_KEY`                                         | The website profile's API key: `test_…` or `live_…`. Outside production only `test_` keys are accepted.                                                                |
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
| `MOLLIE_INTERACTIVE_TIMEOUT`                             | Timeout of each Mollie call while a person waits (`10s`, two tries).                                                                                                   |
| `MOLLIE_API_BASE`                                        | Another API address, **only for the local fake** with a `test_` key. Refused in production, and with a live key everywhere.                                            |
| `AGENT_DAILY_MESSAGES_FREE`, `AGENT_DAILY_MESSAGES_PAID` | The agent's daily caps per plan (20, 100).                                                                                                                             |

Billing is on when `MOLLIE_API_KEY` is set; the prices have defaults.

- In production, a key without the seller's name, address and tax number (or VAT ID) is billing set up halfway: the app refuses to start and names the missing variables.
- Production also refuses any `MOLLIE_API_BASE`. Everywhere, an unknown `BILLING_TAX_MODE` or a price that isn't one is refused.

Without a key, billing is off, and none of the other variables matter. This is how the app runs until the business exists, and how the CI "Binaries start" step runs.

## Trying it locally

Locally, the fake Mollie (`internal/billing/molliefake`, the one the tests use) stands in for Mollie:

```shell
make mollie-fake    # prints the lines for .env; APP_ENV=local
```

Put the printed lines into `.env` and restart the web server and the worker.

- **Upgrade** goes to the fake's checkout page, which says nothing is charged. Its buttons pay with a German card, an Austrian card or a Dutch iDEAL/SEPA account, fail the payment, or cancel it.
- The fake calls the app's webhook with only the payment's id, as Mollie does.
- `/admin/people` links each customer to the fake's dashboard page. There you can renew the subscription (paid), fail the renewal, or charge back a payment.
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
   - Mollie can't call `localhost`. Use a tunnel (for example `cloudflared tunnel --url http://localhost:8000`) and set `BILLING_WEBHOOK_BASE_URL` to its HTTPS address.
   - Run a worker for the `billing` and `mail` queues (`make worker` does) and the scheduler.
3. **Test payments with card and SEPA,** in Mollie's test mode (its test checkout lets you pick each outcome):
   - **Card:** upgrade monthly. The plan is Paid; Settings shows "Paid until" a month ahead, "Visa ••…" and the receipt; the receipt mail arrives; the Mollie dashboard shows the customer, the mandate and one subscription starting in a month.
   - **SEPA:** upgrade a second account with a bank method that gives a SEPA mandate. The same checks, with "SEPA …".
   - **Failed:** pick "failed" at the checkout: Settings says "Nothing was charged".
   - On one account: **Change payment method** (0.01 EUR charged and refunded at once; the subscription gets the new mandate), **Switch** to yearly (the monthly subscription cancelled, a yearly one starting at the old paid-until date), **Cancel** and **Keep** (the subscription deleted, then a new one starting on that date).
   - **Refund** both test payments in the dashboard: both accounts drop to Free at once, and `/admin/people` shows it.
4. **Live key.** Put the **live** key (`live_…`) into production's `MOLLIE_API_KEY`. No `MOLLIE_API_BASE`; `APP_URL` is the public HTTPS address; the worker and the scheduler run. Then upgrade one real account with a real card at the monthly price, check the same points, and refund it in the dashboard.
5. **Tax mode.** With the tax adviser (questions above): keep `BILLING_TAX_MODE=small_business` if the small business rule applies, else set `vat` and check the rate table. Have the receipt wording checked (`billing/receipts.go`); it is a placeholder until then.
6. **Business details.** Set `BILLING_BUSINESS_NAME`, `BILLING_BUSINESS_ADDRESS` and `BILLING_BUSINESS_TAX_NUMBER` (and `BILLING_BUSINESS_VAT_ID`, `BILLING_BUSINESS_EMAIL` if there are any) in production. The app refuses to start in production with a key but without them, so set them before or together with the live key.

Prices only need setting if they differ from €4.00 and €40.00.

## `users:plan`

```shell
go run . users:plan lea paid                  # until taken back
go run . users:plan lea paid --until 2027-03-31
go run . users:plan lea free                  # takes a hand-set plan back
```

- Sets a plan by hand (`users.plan_override`), for testing and for gifts. While it is set, it wins over Mollie.
- `free` takes it back; the plan is then whatever the Mollie payments give.
- An account with a live Mollie subscription needs `--force` for a hand-set paid plan, since it pays already.
- To end a paid subscription, cancel it in Settings or in the Mollie dashboard.

## Admin

`/admin/people` lists every account with:

- its plan (and whether it was set by hand, until when);
- the subscription's status and interval;
- "Paid until";
- a failed payment;
- refunded duplicates;
- a link to the customer in the Mollie dashboard.

It also shows the number of paid people, and this calendar year's payments in total and to other EU countries (see "The country of each payment, and the EU total"). You can filter by handle prefix or paid only. The list pages by id, with no page cap.

## Closing an account

`billing.CloseAccount`:

- reads the live state from Mollie;
- cancels every live subscription and every open first payment there;
- then deletes the billing rows.

`billing_customers`, `billing_subscriptions` and `billing_payments` keep a user from being deleted until it has run (`on delete restrict`). Account deletion (a later phase) must call it first. Receipts stay (their user id becomes null), and Mollie keeps its own records.

## An email change

When a person confirms a new email address, a job on the `billing` queue updates the email of their Mollie customer.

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
- `/admin/people` with 10,000 people, everyone and paid only.

The webhook and Settings have a p95 target below 50 ms, `/admin/people` below 100 ms. `TestPresentationStreamBenchmark` measures `GET /stream` in each presentation style on the stream benchmark's database (`docs/how-to/stream.md`).
