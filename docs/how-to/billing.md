# Plans and billing

NewsGeister has two plans, Free and Paid (`docs/architecture.md` §2). What each includes is decided in one place, `internal/domain.Plan.Entitlements`; the app asks `User.Entitlements(ctx)` and never reads `users.plan` elsewhere. Paid is a Stripe subscription, monthly or yearly. The plan only changes when Stripe says so, through its webhook; nothing the browser sends can change it.

Without Stripe keys billing is off: the Upgrade buttons say "Coming soon", nobody can subscribe, and `users:plan` (below) is the way to try the paid features.

## How it works

1. **Upgrade** in Settings (or on the Friends page) posts to `/billing/checkout`. The server makes one Stripe customer per person (stored in `billing_customers`, with the person's id in the customer's metadata) and a Checkout session in subscription mode for that customer, with `client_reference_id` set to the person's id, Stripe Tax, billing address and tax ID collection. The browser goes to Stripe.
2. After paying, Stripe sends the person back to `Settings?checkout=done#plan`, which says "Finishing your upgrade…" and reloads the plan box every two seconds until the plan is paid (after 30 seconds it says Stripe is slow and keeps asking, every 10 seconds). Cancelling the Checkout returns to `?checkout=cancelled` ("nothing was charged").
3. Stripe posts events to `/stripe/webhook`. The app checks the signature (`STRIPE_WEBHOOK_SECRET`, 5 minutes' tolerance), notes the event id in `stripe_events` and answers 200 at once; the work is a job (`billing.sync`) on the `billing` queue.
4. The job reads **all of the customer's subscriptions from Stripe** (it doesn't trust the event's copy), stores them in `billing_subscriptions` and sets `users.plan`. Since every event leads to reading Stripe's current state, events that arrive twice, late or out of order end in the same, latest state. Each person's Stripe reads and writes take a lock in Postgres, so the last write is always from the last read.
5. The person is found only through `billing_customers`, which only the signed-in person's own Checkout start writes. An event can't reach anyone else; a `client_reference_id` that doesn't match the customer's person is logged and ignored.
6. Every hour (`billing.check`, `make scheduler`) the app reads Stripe again for paid subscriptions more than an hour past their period end (a lost renewal or cancellation event), processes events whose job was lost (received more than 15 minutes ago and not processed, up to 3 days back) and deletes processed events after 30 days.

**Manage billing** opens the Stripe customer portal (payment method, invoices, switching between monthly and yearly). **Cancel subscription** opens our own page with one button, "Cancel at the end of the period"; Paid stays until then, and "Keep my subscription" in Settings takes it back until that day.

## Status → plan

| Stripe status | Plan | Settings shows |
| --- | --- | --- |
| `active`, `trialing` | Paid | Billed monthly/yearly, the price, the next period's start |
| `active` with `cancel_at_period_end` (or `cancel_at`) | Paid until that day | "Cancelled. You keep Paid until …" and "Keep my subscription" |
| `past_due` | Paid | A notice: the last payment failed, update the payment method under Manage billing |
| `unpaid` | Free | A notice: payments failed, Paid comes back with the next payment |
| `incomplete` | Free | A notice: the first payment hasn't gone through |
| `canceled`, `incomplete_expired` | Free | Upgrade again |
| `paused` | Free | Upgrade (handled like an ended subscription) |

With several subscriptions (should not happen: Checkout is refused while one is live) the person is Paid if any of them gives Paid. A person with no subscription at all keeps whatever `users.plan` says (set with `users:plan`).

## Back on Free

- Recommendations sent earlier to some people only keep their audience. New ones are public, and the recommend dialog says so again to someone whose default was "only these people".
- The friends' combined feed becomes the preview card with an Upgrade button.
- The stream goes back to Mosaic tiles. The chosen style is kept and comes back with Paid.
- The default for new recommendations (Settings → Recommendations) is kept but not used.
- The agent's daily cap is the free one from the next message.

## Environment

| Variable | What |
| --- | --- |
| `STRIPE_KEY` | The publishable key. Not used by the server today (Checkout is a redirect); keep it for a later embedded form. |
| `STRIPE_SECRET` | The secret key (`sk_test_…`/`sk_live_…`) or a restricted key (`rk_…`). Outside production only test keys are accepted. |
| `STRIPE_WEBHOOK_SECRET` | The signing secret of the webhook endpoint (`whsec_…`). |
| `STRIPE_PRICE_MONTHLY`, `STRIPE_PRICE_YEARLY` | The ids of the two recurring Prices (`price_…`). |
| `STRIPE_PRICE_TTL` | How long the amounts read from Stripe are fresh (`1h`); after that they are served for up to a day while being read again in the background. |
| `STRIPE_TERMS_CONSENT` | `true` asks for the terms of service in Checkout (needs a terms URL in the Stripe dashboard, below). |
| `STRIPE_TIMEOUT` | Timeout of each Stripe API call (`20s`). |
| `STRIPE_API_BASE` | Another address for the Stripe API, for the local fake (`make stripe-fake`). Refused in production. |
| `AGENT_DAILY_MESSAGES_FREE`, `AGENT_DAILY_MESSAGES_PAID` | The agent's daily caps per plan (20, 100). `AGENT_DAILY_MESSAGES` is the old name of the free cap and still works. |

Billing is on when `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET` and both prices are set. Some but not all of them is a mistake: the app logs a warning and keeps billing off, and in production refuses to start. Production also refuses `STRIPE_API_BASE`.

## Stripe setup (test mode first, then live)

Do this once in test mode, try it, then again in live mode with the live keys. Test and live have separate products, prices, webhook endpoints and portal settings.

1. **Product and prices.** Products → Add product, "NewsGeister Paid". Add two recurring prices in EUR: monthly and yearly, with tax behaviour **inclusive** (the price shown is what people pay, as is usual for consumers in the EU). The amounts are the product owner's decision; the app shows whatever the Price says. Copy the two `price_…` ids into `STRIPE_PRICE_MONTHLY` and `STRIPE_PRICE_YEARLY`.
2. **Stripe Tax.** Settings → Tax: turn on Stripe Tax, add the origin address and the registrations (Germany, and the EU OSS registration once sales abroad pass the threshold). Set the product's tax code to "Software as a service – electronically supplied services". Checkout sets `automatic_tax`, collects the billing address and offers a VAT ID field for businesses.
3. **Webhook endpoint.** Developers → Webhooks → Add endpoint: `https://<your host>/stripe/webhook`, with these events:
   - `checkout.session.completed`
   - `customer.subscription.created`
   - `customer.subscription.updated`
   - `customer.subscription.deleted`
   - `invoice.paid`
   - `invoice.payment_failed`

   Copy its signing secret into `STRIPE_WEBHOOK_SECRET`. Other events are answered 200 and ignored.
4. **Customer portal.** Settings → Billing → Customer portal: allow updating the payment method and billing address, showing invoices, and switching between the two prices (add both to the product catalogue of the portal). Turn **off** cancellation in the portal (cancelling is on our own page, so it always ends at the period end and is easy to find), or allow it only "at the end of the billing period". Set the return link to `https://<your host>/settings`.
5. **Terms and the immediate start.** Settings → Public details: add the terms of service URL, which Checkout needs for `STRIPE_TERMS_CONSENT=true` (set it to `false` until there is one). The line above the pay button ("Your subscription starts right away …", `billing.SubmitMessage`) is a placeholder; the wording for the consent to the service starting at once, and the loss of the withdrawal right that goes with it, needs a lawyer's text.
6. **Emails.** Settings → Customer emails: turn on receipts for successful payments and the emails for failed payments, so people are told by Stripe.
7. **Keys.** Developers → API keys: copy the secret key (or make a restricted key with write access to Customers, Checkout Sessions, Customer portal and Subscriptions, and read access to Prices) into `STRIPE_SECRET`, the publishable key into `STRIPE_KEY`.
8. Run a worker that works the `billing` queue (`make worker` does) and the scheduler.

## Trying it locally

**With Stripe test keys and the Stripe CLI** (the real flow):

```shell
stripe login
stripe listen --forward-to localhost:8000/stripe/webhook \
  --events checkout.session.completed,customer.subscription.created,customer.subscription.updated,customer.subscription.deleted,invoice.paid,invoice.payment_failed
```

Put the `whsec_…` it prints into `STRIPE_WEBHOOK_SECRET`, the test secret key and the two test price ids into `.env`, restart `make dev`, and upgrade in Settings with the card `4242 4242 4242 4242` (any future date, any CVC). Other test cards: `4000 0000 0000 0341` (attaches, then fails: past due on the next invoice), `4000 0025 0000 3155` (asks for 3-D Secure). To try the end of a period, use a [test clock](https://docs.stripe.com/billing/testing/test-clocks) on a test customer, or `stripe trigger` for single events.

**Without keys, with the fake Stripe** (`internal/billing/stripefake`, the one the tests use):

```shell
make stripe-fake    # prints the lines for .env; APP_ENV=local
```

Put the printed lines into `.env`, restart the web server and the worker. Upgrade goes to a page of the fake that says "Nothing is charged"; its button "pays" and posts the signed events to the app. "Manage billing" opens the fake's portal, where you can fail the next payment, give up retrying, cancel at the period end or jump to the period end. Its prices are made up (€1.11 a month, €11.11 a year). It keeps everything in memory, so restart it and you start over (the app's rows then point at customers the fake doesn't know; `make migrate-fresh` or delete the `billing_*` rows).

## `users:plan`

```shell
go run . users:plan lea paid
go run . users:plan lea free
```

Puts an account on a plan without Stripe, for testing and for gifts. It refuses an account with a live Stripe subscription ("has a Stripe subscription, which sets their plan"), unless `--force`: then the change lasts until Stripe next reports on the subscription (an event or the hourly check). To end a paid subscription, cancel it in Stripe.

## Admin

`/admin/people` lists every account with its plan, the newest subscription (status, monthly or yearly, period end, cancelled) and a link to the customer in the Stripe dashboard (the test dashboard with a test key), with the number of paid people. Filter by handle prefix or paid only.

## Closing an account

`billing.CloseAccount` cancels live subscriptions at once and deletes the billing rows; `billing_customers` and `billing_subscriptions` keep a user from being deleted until it ran (`on delete restrict`). Account deletion (a later phase) must call it first. Invoices stay in Stripe, which keeps them for the tax retention period.

## Tests and benchmarks

`go test ./internal/billing/... ./internal/domain ./tests/feature -run 'Billing|Checkout|Webhook|Subscribe|Plan|Entitlements'` runs the billing tests against the fake Stripe (an `httptest` server and events signed with a test secret); nothing reaches the internet.

```shell
docker compose exec postgres createdb -U postgres newsgeister_billing_bench
BILLING_BENCH_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:5436/newsgeister_billing_bench \
  go test ./tests/feature -run BillingBenchmark -v
docker compose exec postgres dropdb -U postgres newsgeister_billing_bench
```

measures the webhook's answer and Settings with the price cached (p95 targets below 50 ms). `TestPresentationStreamBenchmark` measures `GET /stream` in each presentation style on the stream benchmark's database (`docs/how-to/stream.md`).
