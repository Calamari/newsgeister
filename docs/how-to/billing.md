# Plans and billing

NewsGeister has two plans, Free and Paid (`docs/architecture.md` §2). One place decides what each plan includes: `internal/domain.Plan.Entitlements`. The app asks `User.Entitlements(ctx)` and never reads `users.plan` anywhere else.

Paid is a **Mollie** subscription, monthly or yearly. The plan only changes when a payment fetched from Mollie says so. Nothing the browser sends can change it. The design and its reasons are in ADR 0008.

Without a Mollie key, billing is off:
- the Upgrade buttons say "Coming soon";
- nobody can subscribe;
- `users:plan` (below) is the way to try the paid features.

**Mollie test mode only, until the product owner runs the live checklist below. Never put a `live_` key into a development or test environment; the app refuses one there.**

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

| Action | Where | What happens at Mollie | Plan |
| --- | --- | --- | --- |
| Upgrade | Settings, Friends | First payment, then a subscription on its mandate, starting one interval later | Paid once the first payment is paid |
| Cancel | Settings → "Cancel subscription" (our page, one button) | The subscription is deleted at once; nothing more is charged | Paid until `paid_until`, then Free |
| Keep my subscription | Settings, after cancelling, until `paid_until` | A new subscription on the same mandate, starting at `paid_until`, at the old amount; nothing is charged now | Stays Paid |
| Switch to yearly / monthly | Settings | The subscription is cancelled; a new one on the same mandate starts at `paid_until`, at the current configured price | Stays Paid; the new interval is charged from `paid_until` |
| Change payment method | Settings | A first payment of 0.01 EUR at the checkout, refunded in full as soon as it is paid; its mandate then replaces the subscription's | Unchanged |
| Update payment method (past due) | The notice in Settings | A first payment for the open period at the subscription's amount: it pays the period and gives the new mandate | Paid again, no gap |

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

## Prices and VAT

- **Prices** come from `BILLING_PRICE_MONTHLY` and `BILLING_PRICE_YEARLY`. They are decimal EUR amounts such as `4.90`, gross (VAT included), the same in every country, and at least 1.00. **A change applies to new subscriptions only:** a running subscription keeps the amount it was made with, and so does Keep. Switch interval uses the current price. Raising the price for existing subscribers would need a notice to them and new subscriptions; that isn't built.
- **VAT** is worked out per payment from the gross price and stored in `billing_payments`:
  - **The country**, with the first evidence available: the billing address Mollie has, the card's country, the IBAN's country, Mollie's detected country, else DE. Which one was used is stored as `vat_evidence`.
  - **The rate**, from `internal/billing/vat_rates.json`: EU standard rates, DE 19% the default. `BILLING_VAT_RATES_FILE` replaces the table. A country outside the table is charged the default rate.
  - **The tax:** gross × rate / (100% + rate), rounded half up. The net is gross minus tax.
  - **Examples:** for 1.11 EUR, DE gives 0.18 tax and 0.93 net; AT gives 0.19 tax and 0.92 net.
- **Questions for the tax adviser** (before going live):
  1. Small-business status (§ 19 UStG) or regular VAT? If small business, the receipts must not show VAT, and the table needs a 0% setting.
  2. OSS registration for sales to consumers in other EU countries, and from when. The 10,000 EUR threshold applies.
  3. Is the evidence order above (billing address, card country, IBAN country, detected country) enough as the two pieces of non-contradictory evidence? Do we need to ask the person for their country?
  4. Non-EU buyers are charged DE VAT today. Is that right, or should they be charged none?
  5. B2B: no reverse charge and no VAT ID collection today. This is a follow-up if businesses buy.
  6. Whether our receipts suffice as invoices (§ 14 UStG; small amounts up to 250 EUR under § 33 UStDV), and what credit notes need after a refund.

## Receipts

Mollie's Sales Invoices API isn't tied to payments or subscriptions, so the app writes its own receipts.

- Each paid payment that counts (not the 0.01 EUR check) gets the next number from a single counter row, so the numbers have no gaps, even when payments are processed at once. The number is `BILLING_RECEIPT_PREFIX` + 6 digits, e.g. `NG-000042`.
- The receipt is stored in `billing_receipts`. It stays when the account is closed; the user id is then set to null.
- It is emailed in German and English on the `mail` queue, with:
  - the amount, net, VAT rate and VAT;
  - the country;
  - the period;
  - the seller's details (`BILLING_BUSINESS_*`).
- Settings lists the receipts under "Receipts".
- **The legal wording of the receipt mail is a placeholder** until the tax adviser confirms it (questions above) and phase 8 brings the legal texts.

## Environment

| Variable | What |
| --- | --- |
| `MOLLIE_API_KEY` | The website profile's API key: `test_…` or `live_…`. Outside production only `test_` keys are accepted. |
| `BILLING_PRICE_MONTHLY`, `BILLING_PRICE_YEARLY` | Gross EUR prices like `4.90`, at least 1.00. Placeholders in development (`1.11`, `11.11`). |
| `BILLING_WEBHOOK_BASE_URL` | Where Mollie sends its webhook calls (`<base>/billing/webhook`). Empty: `APP_URL`. Mollie can't reach localhost (below). |
| `BILLING_GRACE` | How long Paid lasts after a failed payment or a chargeback: `7d` (or a Go duration). |
| `BILLING_BUSINESS_NAME`, `BILLING_BUSINESS_ADDRESS` | The seller on the receipts; required in production. The defaults are placeholders. |
| `BILLING_BUSINESS_VAT_ID`, `BILLING_BUSINESS_EMAIL` | Optional lines on the receipts. |
| `BILLING_RECEIPT_PREFIX` | The receipt numbers' prefix (`NG-`). |
| `BILLING_VAT_RATES_FILE` | Another VAT table (JSON like `internal/billing/vat_rates.json`). |
| `MOLLIE_TIMEOUT` | Timeout of each Mollie call in the background (`20s`, three tries). |
| `MOLLIE_INTERACTIVE_TIMEOUT` | Timeout of each Mollie call while a person waits (`10s`, two tries). |
| `MOLLIE_API_BASE` | Another API address, **only for the local fake** with a `test_` key. Refused in production, and with a live key everywhere. |
| `AGENT_DAILY_MESSAGES_FREE`, `AGENT_DAILY_MESSAGES_PAID` | The agent's daily caps per plan (20, 100). |

Billing is on when `MOLLIE_API_KEY` and both prices are set.
- Setting only some of them is a mistake. The app logs a warning and keeps billing off; in production it refuses to start.
- Production also refuses a missing seller name or address, and any `MOLLIE_API_BASE`.

The CI "Binaries start" step runs without any of these, so billing is off there.

## Mollie dashboard setup (test mode first)

1. **Account and website profile.** Sign up at mollie.com and finish the onboarding: company details, bank account and identity. Add a website profile for the app's domain. Test mode works before the onboarding is done; live payments need it finished.
2. **Payment methods.** In the profile, turn on the methods people should use.
   - Recurring payments work with **cards** and **SEPA Direct Debit**.
   - The first payment can also be iDEAL, Bancontact, EPS, giropay successors and the like; these give a SEPA mandate for the renewals.
   - Turn on SEPA Direct Debit too, or renewals after a non-card first payment can't be charged.
   - Credit cards need Mollie's approval for recurring use; check the profile's status.
3. **API key.** Developers → API keys: copy the **test** key (`test_…`) into `MOLLIE_API_KEY`. Keep the live key for the live checklist.
4. **Webhooks.** There is nothing to register: the app sends the webhook URL with each payment and subscription. Make sure `APP_URL` (or `BILLING_WEBHOOK_BASE_URL`) is the public HTTPS address.
5. **Emails.** Mollie can email the customer on some events. Our own receipts are the ones that count; leave Mollie's off or on, as the product owner prefers.
6. Run a worker for the `billing` and `mail` queues (`make worker` does) and the scheduler.

## Trying it locally

**With a Mollie test key** (the real API in test mode):
- Mollie can't call `localhost`, so expose the app through a tunnel, for example `cloudflared tunnel --url http://localhost:8000` or `ngrok http 8000`. Set `BILLING_WEBHOOK_BASE_URL` to the tunnel's HTTPS address.
- Without a tunnel, the return to Settings still syncs the payment, so the upgrade works. Later changes (renewals, failures, chargebacks) then only show after the hourly check or the next return.
- Mollie's test checkout lets you pick each outcome (paid, failed, canceled, expired, and for cards also chargeback later in the dashboard).
- Subscriptions in test mode don't renew by themselves before their start date. Use the dashboard's test tools where they exist, or the fake.

**Without a key, with the fake Mollie** (`internal/billing/molliefake`, the one the tests use):

```shell
make mollie-fake    # prints the lines for .env; APP_ENV=local
```

Put the printed lines into `.env` and restart the web server and the worker.
- **Upgrade** goes to the fake's checkout page, which says nothing is charged. Its buttons pay with a German card, an Austrian card or a Dutch iDEAL/SEPA account, fail the payment, or cancel it.
- The fake calls the app's webhook with only the payment's id, as Mollie does.
- `/admin/people` links each customer to the fake's dashboard page. There you can renew the subscription (paid), fail the renewal, or charge back a payment.
- The prices are made up (1.11 EUR a month, 11.11 EUR a year).
- The fake keeps everything in memory. After a restart, the app's rows point at customers the fake doesn't know: run `make migrate-fresh` or delete the `billing_*` rows.

## Live-run checklist (product owner, before charging anyone)

1. **Prices:** the final gross prices are decided and set in production's `BILLING_PRICE_MONTHLY` and `BILLING_PRICE_YEARLY`.
2. **Tax adviser:** the questions in "Prices and VAT" are answered. The VAT table and the receipt wording are adjusted (receipt mail: `billing/receipts.go`).
3. **Seller details:** `BILLING_BUSINESS_NAME`, `_ADDRESS`, `_VAT_ID` and `_EMAIL` are set to the real details.
4. **Mollie:** onboarding is finished; cards (with recurring approval) and SEPA Direct Debit are active on the profile.
5. **Production config:** `MOLLIE_API_KEY=live_…`, no `MOLLIE_API_BASE`, `APP_URL` is the public HTTPS address, and the worker (`billing`, `mail`) and the scheduler run.
6. **A real card test payment:** upgrade with a real card at the monthly price. Then check:
   - the plan is Paid;
   - Settings shows "Paid until" one month ahead and "Visa ••1234" (or similar);
   - the receipt mail arrives with the right VAT;
   - the Mollie dashboard shows the customer, the mandate and one subscription starting in a month.
7. **A real SEPA test payment:** upgrade a second account with a bank method (iDEAL, or a first payment that gives a SEPA mandate). Then check the same points, with "SEPA DE…1234".
8. **Change payment method** on one of them: 0.01 EUR is charged and refunded at once, and the subscription shows the new mandate in the dashboard.
9. **Switch** one to yearly: the dashboard shows the monthly subscription cancelled and a yearly one starting at the old paid-until date.
10. **Cancel and Keep** one: cancelling deletes the subscription in the dashboard and Settings says "You keep Paid until …"; Keep makes a new subscription starting on that date.
11. **Refund** both test payments in the dashboard. Both accounts drop to Free at once (only payment of its period), and `/admin/people` shows it.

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

It also shows the number of paid people. You can filter by handle prefix or paid only. The list pages by id, with no page cap.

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
- Settings for a payer and for a free person.

Both have a p95 target below 50 ms. `TestPresentationStreamBenchmark` measures `GET /stream` in each presentation style on the stream benchmark's database (`docs/how-to/stream.md`).
