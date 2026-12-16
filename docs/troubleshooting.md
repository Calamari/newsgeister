# Troubleshooting

## `go: go.mod requires go >= 1.27` or a toolchain download fails

Laravel Go needs Go 1.27+. `go.mod` pins `toolchain go1.27.5`, which an older go command downloads when `GOTOOLCHAIN` is `auto` (the default). If `go env GOTOOLCHAIN` says `local`, run `go env -w GOTOOLCHAIN=auto` or install Go 1.27 from https://go.dev/dl/. Behind a proxy, the download needs `proxy.golang.org` and `golang.org`.

## Port already in use when running `make start`

Another Postgres, MinIO, Mailpit or Laya is using the host port. Change the `FORWARD_*_PORT` value in `.env`, update the matching URL (`DATABASE_URL` for Postgres, `AWS_ENDPOINT` for MinIO), then `make start` again. Defaults: Postgres 5436, MinIO 9100/9101, Mailpit 1125/8125, Laya 8706 (`FORWARD_LAYA_PORT`; change `LAYA_URL` with it).

## Tests fail with a connection error

The tests need the Postgres container: run `make start`. They read `DATABASE_URL` from `.env` (or the environment) and create `newsgeister_test_N` copies, so the user needs permission to create databases (the compose user `postgres` has it).

## `laravel new --go` fails with `couldn't find https://github.com/laravel/go (HTTP 403)`

The CLI downloads the template as a release archive from github.com. Where only git access to GitHub is allowed (some sandboxes and proxies), clone the template instead: `git clone --depth 1 --branch v0.3.0 https://github.com/laravel/go`. This repo was created that way.

## `pull access denied for minio/minio`

The official MinIO images are no longer published on Docker Hub. `docker-compose.yml` uses `pgsty/minio`, a maintained community build of the same server.

## I don't see the email (Mailpit stays empty)

Check in this order:

1. **The mailer.** Mailpit only gets mail with `MAIL_MAILER=smtp`, `MAIL_HOST=127.0.0.1`, `MAIL_PORT=1125`, `MAIL_ENCRYPTION=none` (`.env.example`). An `.env` from before has `MAIL_MAILER=log`, and without `.env` it is `log` too: then the email is in the log of the process that sent it. Restart the web server and the workers after changing `.env`.
2. **The worker.** Account mail, invites, receipts and digests are queued, so nothing goes out until a worker takes them: `make worker` (or `make dev`); a worker with its own `--queue` list must include `mail` (and `digest` for digests). `select queue, count(*) from jobs group by queue` shows what waits; `/admin/jobs` shows the queues and failed jobs.
3. **Mailpit.** `make start` runs it; `docker compose ps mailpit` should say healthy, and http://127.0.0.1:8125 open. A worker that couldn't reach it logs `smtp: connecting to the server: … connection refused`, and the job is retried, then shows on `/admin/jobs` under failed jobs (Retry puts it back).
4. **The worker's log** has the mailer's error, with addresses replaced by `[address]`. `smtp: STARTTLS: the server doesn't offer STARTTLS` means `MAIL_ENCRYPTION` isn't `none` for Mailpit.

## The app stops at startup with `config: MAIL_…`

The mailer `MAIL_MAILER` names (or one that `MAIL_FAILOVER` lists) has settings that can't work. `MAIL_HOST is empty`: set the SMTP server. `MAIL_ENCRYPTION is none` (production) or `MAIL_HOST is 127.0.0.1` / `which resolves to 127.0.0.1` / `Mailpit's port`: production sends only over `tls` or `starttls` to the provider's server, never to Mailpit or anything else on this machine. `MAIL_HOST doesn't resolve now` is only a warning: the app starts, and the mailer tries the name when it sends. `MAIL_EUSEND_KEY is a test key`: production needs an `eu_live_…` key. See `docs/how-to/mail.md`.

## The log says `eusend refused an email for now`

eusend took no email because of the account, not the email: `SERVICE_PAUSED` (eusend paused sending for everyone; wait), `SENDING_SUSPENDED` or `ACCOUNT_RESTRICTED` (write to support@eusend.dev), `WORKSPACE_INACTIVE` (choose a plan in eusend's billing settings), `DAILY_LIMIT_EXCEEDED` (until midnight UTC) or `MONTHLY_LIMIT_EXCEEDED`. The email is tried again; once its tries are used up it shows on `/admin/jobs` under failed jobs, and Retry sends it once the account is fine. The codes are in `docs/how-to/mail.md`.

## The verification or reset link never arrives

Account mail waits on the `mail` queue until a worker takes it: run `make worker` (or `make dev`). A worker started with its own `--queue=…` list must include `mail`. In production, check `MAIL_MAILER` and its key or SMTP settings, and that `MAIL_FROM_ADDRESS` is on a domain verified at the provider (`docs/how-to/mail.md`).

## Pages answer 500 with a Vite manifest error

The web server reads `public/build/manifest.json`; after pulling new pages it may not list them yet. Run `npm run build` (the tests need it too), or use `make dev`, which serves assets from Vite.

## Ctrl+C on `make dev` hangs, or the app's address answers 404

See `docs/how-to/local-setup.md`, "Stopping `make dev`, and a 404 at the app's address". In short: a server or worker of the run outlived air; `make dev` now kills them after 4 s, and refuses to start while one from an earlier run, or another program on the port, is still there. Vite's own address (`http://localhost:5173`) always answers 404; open `APP_URL`.

## `make stop` didn't stop a process

`make stop` only knows processes started through `make dev`, `web`, `worker`, `fetcher`, `scheduler` or `scoring` (their process groups are recorded in `storage/framework/pids/`). Stop anything else with Ctrl+C.

## The app stops at startup with `config: AWS_BUCKET is required` or `RAW_HTML_DISK is set to …`

Article HTML goes to the disk `RAW_HTML_DISK` names (default `s3`), and the app refuses to start when that disk doesn't exist, rather than failing every item later. The `s3` disk exists only when `AWS_BUCKET` is set: copy the `AWS_*` lines from `.env.example` (MinIO locally), or point `RAW_HTML_DISK` at another disk such as `local`. The tests use a faked `local` disk and need neither.

## Raw HTML uploads fail with `InvalidAccessKeyId` or `SignatureDoesNotMatch`

Variables in your shell win over `.env`. Some sandboxes and CI runners export `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` (for example with the value `proxy-injected`), which then replace the MinIO keys from `.env`. Run the app without them: `env -u AWS_ACCESS_KEY_ID -u AWS_SECRET_ACCESS_KEY make worker`, or unset them in that shell.

## Every feed fails with `prohibited IP address` or a connection error behind a proxy

Feed and article requests ignore `HTTPS_PROXY` / `HTTP_PROXY`: through a proxy, the address of the target would never be checked, and a feed could point us at internal services. Where the internet is only reachable through a proxy (some sandboxes and corporate networks), set it for ingest explicitly, e.g. `INGEST_HTTP_PROXY=$HTTPS_PROXY` in that shell or in `.env`. Each target host is then resolved and checked before the request goes to the proxy, so private addresses stay refused.

## A source is `failing` with `disallowed by robots.txt`

The site's robots.txt forbids `NewsGeisterBot` (or all bots) the feed URL; we respect that. A robots.txt that answers 5xx counts as "disallow everything" for 10 minutes. Check with `curl -A NewsGeisterBot https://host/robots.txt`. If the site really disallows the feed, remove the source (see `docs/how-to/ingest.md`); don't work around it.

## A source is `failing` with `HTTP 403 Forbidden` or items fail with it

The site blocks our requests, usually bot protection that dislikes unknown user agents or data-centre addresses. robots.txt may still allow us. Nothing to fix in code: keep the source paused or remove it, or ask the publisher. Don't fake a browser user agent.

## Items stay `discovered` for a long time

The worker isn't running (`make worker`), or many items share one host: per host all workers together fetch one page at a time with a 2 s gap, and jobs for a busy host put themselves back on the queue with a random delay. After the first fetch of all seed feeds (about 1,000 items) the backlog takes a while to clear; `--concurrency=8` helps across hosts, not within one.

## `/admin` answers 404

`/admin` and every page and action under it is only there for signed-in admins; everyone else gets a 404 (guests are sent to sign in first, as on every admin page). Make your account an admin with `laravel users:make-admin <handle>`.

## `/admin` warns that a queue's oldest job has waited too long

No worker takes that queue, or too few for the backlog. Check that `make worker` (or `make dev`) runs; a worker started with its own `--queue` list must include the queue (`worker digest` takes only `digest`). `/admin/jobs` shows how many wait and whether any run. Workers take queues in order, so a long `discovery` or `reading` backlog delays the queues after it; more `--concurrency` helps. The limits are in `docs/how-to/admin.md`.

## `/admin` warns that jobs failed

Open `/admin/jobs`: the failed jobs list shows each job's name, queue and the first line of its error (addresses replaced by `[address]`, URL query strings cut to `?…`, keys and tokens replaced by `[secret]`; the full error is in `failed_jobs.error` and the worker's log). Fix the cause first (a key, a provider down, Mailpit not running), then **Retry** the job or **Retry all** on its queue; **Forget** a job that should not run again. `queue: … has run past its RetryFor` means the job kept failing for longer than it may retry: Retry gives it a new dispatch time, so it gets the full window again.

## A running job on `/admin/jobs` is marked, or says "past its timeout"

It has run for 75 % of its timeout or longer. The worker stops an attempt at its timeout and retries it (or fails it after its tries), so "past its timeout" for long means the worker died while holding it: once its lease (60 s) lapses it counts as waiting again and another worker takes it.

## The scheduler on `/admin/jobs` says "not recorded yet"

The scheduler hasn't run that task since `schedule_runs` was added, or doesn't run: start `make scheduler` (`laravel schedule:work`). Tasks with `OnOneRunner` that another scheduler ran are recorded by that one.

## `/dev/components` answers 404

The component library only exists with `APP_ENV=local`. `make components` checks this and prints the URL.

## A feed's items all fail with `parse feed` or the source fails with it

The URL no longer serves RSS or Atom (often an HTML page after a redesign). Open it in a browser, find the new feed URL, and update the seed file or the source row.

## `AI provider disabled: its tasks are skipped` at start

A key is missing. `ANTHROPIC_API_KEY` missing: no summaries, no LLM scorers or shadow scoring; Laya scores (`SIGNALS_SCORER=auto`) and items still become `ready`. `VOYAGE_API_KEY` missing: items wait in `enriched` (signals, no embedding) until you set it; the sweeper queues them again after `ITEM_ENRICH_SWEEP_AFTER` (6 h), or run `make score-backfill`. See `docs/how-to/scoring.md`.

## `The signals scorer is disabled` at start; items stay `extracted`

`SIGNALS_SCORER` names an LLM scorer (`llm-sonnet`, `llm-haiku`) but `ANTHROPIC_API_KEY` isn't set. Items wait instead of getting values from another scorer. Set the key, or set `SIGNALS_SCORER=auto` (Laya without a key), restart `make scoring` and run `make score-backfill`.

## Voyage answers `401` or the key "isn't set" in the Claude Code cloud environment

There the network proxy adds the Voyage key to requests to `api.voyageai.com`; the app only needs a non-empty placeholder: `VOYAGE_API_KEY=proxy-injected` in `.env`.

## Voyage answers `429` with "You have not yet added your payment method"

A Voyage account without a payment method has reduced limits (3 requests and 10,000 tokens per minute). The gateway waits and retries (`internal/ai/defaults.json`, provider `voyage`: 20 s doubling after a 429 without `Retry-After`), and the enrichment job retries for 6 hours, so items get through, slowly. Add a payment method in the Voyage dashboard for the normal limits.

## The Anthropic key is set, but the app says Anthropic is disabled

The app reads `NEWSGEISTER_ANTHROPIC_API_KEY` first, then `ANTHROPIC_API_KEY`. Some environments (sandboxes, IDE terminals, agent runners) set `ANTHROPIC_API_KEY` for their own tools and keep it from the processes they start, or set it empty. Put the key in `.env` as `NEWSGEISTER_ANTHROPIC_API_KEY=…` and restart the web server and every worker: the key is read at start. An empty `NEWSGEISTER_ANTHROPIC_API_KEY` counts as not set, so the other name still works.

## Summaries or LLM scorers call the wrong address

`ANTHROPIC_BASE_URL` is ignored on purpose (some hosts set it for their own tools). Set `ANTHROPIC_API_BASE` instead; empty means `https://api.anthropic.com`.

## The Laya build fails with a TLS or certificate error

Behind a TLS-inspecting proxy, `pip` inside the build doesn't trust the proxy's certificate. Build from a local copy of the upstream repository at the pinned commit with the proxy's CA added to the image (copy the CA file in and point `PIP_CERT` / `SSL_CERT_FILE` at it), passing the proxy as build args (`--build-arg HTTPS_PROXY=…`), and tag it `newsgeister-laya:0.6.0`; compose then uses that image. Never turn off certificate checks.

## Laya answers `inference failed` or tries to download weights

A request without a checkpoint name lets Laya pick one by language, which may be one that isn't loaded, and offline it fails. Our client always sends `model` (`LAYA_ENGINE`, default `multilingual`). If you call Laya by hand, send `"model": "multilingual"`. With `LAYA_HF_OFFLINE=1` the container never downloads; leave it at `0` until the first start has filled the `laya_models` volume.

## Laya isn't running after `make start`

Laya is in the compose profile `laya` and has its own target: `make laya`. `make start`, the tests and CI don't need it.

## Laya is slow or enrichment jobs time out

Laya on CPU answers one request at a time, about 20–30 s per article. The gateway sends it one request at a time per process (`internal/ai/defaults.json`, provider `laya`, concurrency 1); more worker processes against one Laya make requests wait past the 60 s timeout, so run one `make scoring` (its two workers rarely ask Laya at the same time: the shadow worker asks Laya only when the LLM scores). More `LAYA_THREADS` (up to the number of cores) helps; so does a smaller `max_len` for the scorer (see `docs/how-to/scoring.md`), at the cost of reading less of each article.

## Items stay `enriched`

They have signals but no embedding yet: the `make scoring` worker isn't running, the embedding calls are being retried (rate limits), or `VOYAGE_API_KEY` isn't set. Items from before phase 2 need `make score-backfill`.

## Items are `failed` with `enrichment: …`

Their job ran out of retries (6 hours), for example while Laya was down. Fix the cause, then `go run . scoring:backfill --failed` (items of the last 7 days; `--since=30d` for more) and `make scoring`. The items keep what was already stored.

## The stream is empty or shows nothing new

- Empty: the stream only shows `ready` stories of your active subscriptions from the last `STREAM_WINDOW_DAYS` (3). Check that the workers and the fetcher run (`docs/how-to/scoring.md`) and that the subscriptions aren't paused. A subscription set to "Only strong matches" shows nothing until it has topics or you have liked a few stories.
- Nothing new: the stream only takes stories published before the current visit started, so "Show more" doesn't jump. New stories appear when you come back after 30 minutes away from the stream (`docs/how-to/stream.md`). A change of sources or Settings applies from the next "Show more" and on reload, without new stories.
- A story you read elsewhere still counts as unread: only opens through the tile (`/items/{id}/open`) count, and not when another site links there.

## "Close to stories you liked" never shows; `Taste similarity is off` at start

The configured embedding model isn't listed in `nested_256_models` of the embedding task (`internal/ai/defaults.json`), so the first 256 dimensions can't stand in for the whole embedding. Add the model there only if its provider documents that its embeddings can be shortened that way. After a change of embedding model, only stories embedded by the new model count; there is no command yet to embed older ones again, and they leave the three-day window soon anyway.

## Likes don't change the stream

The taste is updated by the `UpdateTaste` job on the `reading` queue. A worker started with its own `--queue=…` list must include `reading` (`docs/how-to/local-setup.md`). The change shows from the next "Show more" or reload.

## Tiles show excerpts instead of summaries

Without `ANTHROPIC_API_KEY` there are no summaries: tiles show an excerpt of the feed or article. With the key, the excerpt shows until the summary job (the `summaries` queue, `make scoring`) is done. Summaries are always in the article's language, not the reader's.

## Agent, rules and labels

- **Written messages to the agent only get a notice**: no Anthropic key (`NEWSGEISTER_ANTHROPIC_API_KEY` or `ANTHROPIC_API_KEY`), so there is no language model agent. Quick answers work without it.
- **The agent's reply never comes** (the page keeps polling): nothing works the `agent` queue. `make worker` runs the agent worker and a worker for every queue; a worker with its own `--queue` list must include `agent`. A reply that takes longer than the job's timeout ends with a notice.
- **Replies take a few seconds longer than the model**: the agent queue is worked by a worker that sleeps seconds between empty checks. Run the agent worker (`worker agent --sleep=250ms`, `docs/how-to/local-setup.md`).
- **"You've sent the agent 20 messages today"**: the daily cap on messages to the language model, by plan (`AGENT_DAILY_MESSAGES_FREE`, `AGENT_DAILY_MESSAGES_PAID`; UTC days). Quick answers don't count.
- **A label rule matches nothing / "waits for labelling"**: there is no labeller without an Anthropic key (`LABELS_SCORER=auto`), so no story has trusted labels.
- **New stories have no labels yet**: labelling runs after a story is ready, in its own job on the `labels` queue (`items.label`); a worker must work `labels`. Failures are logged as "Labelling failed; it is retried." and retried for six hours.
- **A rule says "label … turned off: matches nothing"**: an admin turned the label off on /admin/labels. The stream leaves the rule out until the label is on again; turning it back on asks it of the last 7 days again.
- **"checking the last 7 days: N of M stories"** on a rule or proposal: the labeller is still asking a new label of the stored stories (the `labels` queue). Counts and the stream use the stories answered so far.
- **"Your rules can add at most 3 new labels a day"**: the per-person limit (`LABELS_PER_DAY`); `LABELS_MAX_ACTIVE` caps all active labels. Use an existing label, or turn an unused one off on /admin/labels.
- **A rule shows "would hide 0 stories since"**: counts look only at stories that arrived after the rule was made (at most 7 days back).
- **Two rules both count the same story**: each count is what the rule would do on its own, without the other rules (`docs/how-to/agent.md`, What Your rules count).
- **Stats look different the next hour**: the rollup recounts the last 8 days of people who read, voted or changed subscriptions since its last run; a story read later counts on the day it arrived. Older days are frozen.
- **Stats "Arrived" is lower than the stories of my sources**: Arrived follows the stream: paused subscriptions send nothing, and a new subscription brings only the stories of the stream window before it.
- **The first proposal of a quick answer is slow, the next ones fast**: the agent reads the stories of the last 7 days once and shares them for 2 minutes (`STREAM_SIMULATION_TTL`); opening the agent for a story reads them ahead.

## Friends, recommendations and invites

- **An invite email never arrives**: invites go out from the `social.invite` job on the `mail` queue, so a worker must work `mail` (`make worker`). In development the email is in Mailpit (http://127.0.0.1:8125), or in the worker's log with `MAIL_MAILER=log`. The sender sees "sent" whatever happened, by design, so check Mailpit and the worker's log: nothing is sent when the address opted out, already has a verified account (it gets the recommendation in its inbox instead, and a hidden request when nothing is between the two; nothing when it declined the sender), has had a delivery from this sender before (ever), or had three deliveries in the last 30 days. "Sending an invite email failed." means the provider refused; the job is tried three times and then dropped.
- **The app stops at startup with `config: EMAIL_HMAC_KEY is required` or `config: EMAIL_HMAC_KEY is APP_KEY`**: production needs an email key of its own (`openssl rand -base64 32`). Once set, never change it (`docs/how-to/social.md`).
- **The app stops at startup with `config: QUEUE_CONNECTION is sync`**: production needs a real queue (`database` or `redis`); with `sync` invite deliveries would run in the sender's request.
- **Opt-out links from before the review fixes say they're invalid**: their signature used `EMAIL_HMAC_KEY` itself; links are now signed with a key derived from it. Newer emails carry working links.
- **"An invite's address could not be decrypted (APP_KEY changed?); dropped."**: invite jobs carry the address encrypted with `APP_KEY`; jobs queued before a key change can't be read and are dropped. Ask the sender to send again.
- **Opted-out people still get invites**: `EMAIL_HMAC_KEY` changed since they opted out, or (outside production) `APP_KEY` changed while `EMAIL_HMAC_KEY` was empty. The opt-out list is kept under that key and can't be converted; restore the old key.
- **An invite link says it can't be used, or sign-up says "This invite was already used"**: it was used already (single use, also when two people sign up at once), expired (30 days), is your own, or one of you blocked the other. Expired invites are deleted daily.
- **Sign-up is closed, but an invited person can't sign up**: `INVITES_OPEN_REGISTRATION=false`, or they opened the sign-up page without the invite link first (the link keeps the invite in their session).
- **A friend request seems lost**: a declined request keeps showing "Requested" to its sender, and requests across a block never arrive; both by design. Taking back a declined request and asking again shows "Requested" again, but the other person isn't asked a second time.
- **A request appears in someone's "Requests" that the sender's "Sent" list doesn't show**: an email invite to that person's address made it (it is hidden from the sender until they ask by handle).
- **"That's the most … for 24 hours" or "You can send N more … for now"**: the daily limits count the last 24 hours, rolling (`docs/how-to/social.md` → Limits); wait until the oldest use is 24 hours old.
- **`/@handle/recommends` answers 404**: no such handle. Across a block the page opens as it does signed out (public recommendations only), by design.
- **The Friends link shows "99+"**: the unread count stops counting at 100.
- **The Friends feed says it's for the paid plan**: `go run . users:plan <handle> paid` (`docs/how-to/social.md`), or subscribe (`docs/how-to/billing.md`).

## My Digest didn't come

Look up what the app recorded: `select local_date, status, reason, due_at, attempts, error, sent_at from digest_sends where user_id = … order by local_date desc limit 5`, and `select enabled, minute, weekdays_only, timezone, next_digest_at, next_digest_day, suppressed_reason from digest_settings where user_id = …`. Then:

- **No `digest_settings` row, or `enabled` false**: the digest is opt-in. Turn it on in Settings → Morning digest. `suppressed_reason` set means the address bounced or complained (`digest.SuppressFor`); turning it on again clears it.
- **No `digest_sends` row for today, `next_digest_at` in the past**: the scheduler isn't running. `make scheduler` (in production `schedule:work`) runs `digest:queue-due` every minute.
- **`queued` and it stays so**: no worker works the `digest` queue. `make worker` does; a worker with its own `--queue` list must include `digest`. `select count(*) from jobs where queue = 'digest'` shows the backlog. A row queued for more than 15 minutes is queued again by the scheduler. The production digest worker is `worker digest` (2 job slots).
- **`skipped nothing_new`**: no new recommendation and no new ready story since the previous digest, after the rules, filters and what was already read, saved or in an earlier digest. Check that the fetcher and the scoring workers run (stories only count once they are `ready`).
- **`skipped late`**: it would have gone out more than 3 hours after its time (scheduler or workers were down). The next day's goes out as usual.
- **`skipped off`**: the digest was turned off after it was queued. **`skipped no_address`**: the account has no email address.
- **`sending` and it stays so**: the email is built and stored (`digest_sends.email`) and waits for the mailer. `attempts` counts the refused deliveries and `error` holds the last one, with `[address]` for the address. The job retries with backoff, and the scheduler queues another delivery for a row stuck 40 minutes after a failure (15 without one); each delivery uses the same email ID, so the provider sends it once.
- **`failed mailer`**: still `sending` 3 hours after its time: the mailer refused all along. `error` says why, without the address; check `MAIL_MAILER` and its key. In development the mail goes to Mailpit (or, with `MAIL_MAILER=log`, to the worker's log). **`failed error`**: the job failed for another reason before the email was stored; the worker's log has it.
- **`sent`, but nothing arrived**: the mail provider took it. Look in spam and at the provider's log. Locally, look in Mailpit (http://127.0.0.1:8125), or in the worker's log with `MAIL_MAILER=log`.
- **It came at the wrong hour**: check `timezone`. Settings fills it in from the browser only until one is saved; pick the right one in Settings. On the days the clocks change, the digest follows the local time, so its UTC time moves by an hour.
- **A story link goes to the article but no open was recorded**: links record opens for 14 days, and only for the person the digest was for (or signed out), and only on a GET: link previews (`HEAD`), a mail scanner opening 3 or more of the digest's links within 2 seconds, and a client over 120 links a minute are redirected without a record. A link someone altered, or with a line break in it, is a 404.

## Plans and billing

- **Someone paid at Mollie but is still on Free in the app**: the plan only changes once the app has fetched the payment from Mollie. Check in this order:
  1. Is a worker working the `billing` queue? The webhook only queues `billing.SyncPayment`; `make worker` works it, and a worker with its own `--queue` list must include `billing`. `select * from jobs where queue = 'billing'` shows waiting jobs, `failed_jobs` the failed ones.
  2. Did the call arrive? `select * from billing_events order by received_at desc limit 10`.
     - Nothing there: Mollie can't reach the webhook URL. It is `APP_URL` (or `BILLING_WEBHOOK_BASE_URL`) + `/billing/webhook`, and it must be public HTTPS; Mollie never calls localhost, so locally use a tunnel or the fake (`docs/how-to/billing.md`). The payment's page in the Mollie dashboard shows the webhook calls and the app's answers.
     - Coming back to Settings queues one sync for that checkout (once per checkout payment), so a person who returns from the checkout gets their plan even without webhooks.
  3. Is the customer the app's? The app only acts on customers it made itself (`billing_customers`). "A webhook call named a payment of a customer the app doesn't know" in the worker's log means the payment was made outside the app (a payment link, a customer made by hand). Upgrade through Settings, or set the plan with `users:plan`.
  4. What does the app make of it? `select status, sequence_type, purpose, paid_at, period_end from billing_payments where user_id = …` and `select paid_until, past_due_since, grace_ends, plan_paid_through from billing_customers where user_id = …`. A payment that is `open`, `pending`, `failed`, `canceled` or `expired` doesn't pay for a period; a refunded or charged-back one stops counting.

  Calls whose job was lost are processed again by the hourly `billing.CheckSubscriptions` (needs `make scheduler`), which also re-reads people whose paid period or grace ended, and every customer once a day.
- **Settings keeps saying "Finishing your upgrade…"**: the same causes as above. After two minutes it stops and says "This takes longer than usual".
- **Two subscriptions, or a first payment refunded by the app**: two checkouts were paid at once. The app keeps the first, refunds the other payment in full (or cancels the second subscription) and logs an error. `/admin/people` shows "duplicate refunded". "a refund failed" there, and the "… didn’t go through and is tried again" notice, mean Mollie refused the refund. The hourly check tries again with a growing pause (an hour, then up to a day); if it keeps failing, refund it by hand in the Mollie dashboard, and the next sync notes it.
- **A paid person dropped to Free after a failed payment**: the grace (`BILLING_GRACE`, 7 days) ran out without a successful payment, and the app cancelled the subscription at Mollie. They upgrade again in Settings.
- **A paid person dropped to Free while Mollie was down, or with billing switched off**: that is on purpose. The plan is worked out from the stored dates when it is read (`users.plan_paid_through`, and `plan_override` for a hand-set plan), so a paid period ends on time even when nothing can ask Mollie. A payment Mollie took meanwhile is picked up by the next sync and brings Paid back.
- **Settings says "Your subscription ended: your bank declined the payments"**: Mollie ended the subscription itself (after repeated failed debits, or because the bank revoked the mandate). The person keeps Paid until the end of the period paid for, then upgrades again. "Your bank revoked the permission…" means the mandate went bad while the subscription still runs: Change payment method fixes it.
- **Upgrade says "Coming soon"**: that is the launch state. Billing is off until `MOLLIE_API_KEY` is set, which waits for the business to exist (the "Turn on billing" checklist in `docs/how-to/billing.md`). Meanwhile `users:plan <handle> paid` gives the paid features. If a key is set and it still says "Coming soon", the web server was started before the key was added: restart it.
- **The app stops at startup with `config: MOLLIE_…` or `config: billing…`**:
  - "billing is set up halfway: the receipts need the seller's details": production with `MOLLIE_API_KEY` but without `BILLING_BUSINESS_NAME`, `BILLING_BUSINESS_ADDRESS`, or `BILLING_BUSINESS_TAX_NUMBER` (or `BILLING_BUSINESS_VAT_ID`). Set the named variables, or unset the key to run with billing off.
  - "MOLLIE_API_KEY is not a live key": production with a `test_…` key. Production takes only `live_…` keys; test keys belong on staging or a local setup.
  - Production also refuses any `MOLLIE_API_BASE`.
  - Everywhere, it refuses a key that isn't `test_…` or `live_…`, a live key together with `MOLLIE_API_BASE`, a `BILLING_TAX_MODE` other than `small_business` or `vat`, and a price that isn't like `4.00` (at least 1.00).
  - Outside production, a live key is refused.
- **Upgrade, Cancel, Keep, Switch or Change payment method answers "Mollie didn't answer … Try again in a moment"**: Mollie failed or was slow. Each action has one deadline, `MOLLIE_ACTION_TIMEOUT` (20 s, below the web server's 30 s); each call waits at most `MOLLIE_INTERACTIVE_TIMEOUT` (10 s), and a failed call is tried a second time only if the deadline leaves room for it. Nothing was charged by a failed Upgrade. The app queues a sync, so Settings shows whatever did happen at Mollie within a minute. A `401` in the log means the key is wrong or from another profile.
- **Mollie refuses to make the subscription** ("The mandate is invalid", or no mandate on the first payment): the first payment's method can't be used for recurring payments on this profile. Turn on SEPA Direct Debit (and recurring cards) in the Mollie profile. The worker retries, and the hourly check tries again.
- **`users:plan` says the account "has a Mollie subscription"**: the person pays already. Pass `--force` to set the plan by hand anyway (it wins until `users:plan <handle> free`), or cancel the subscription in Settings or the Mollie dashboard.
- **A paid person's stream still shows Mosaic tiles**: the style is in Settings → Presentation. On Free the stream always shows Mosaic; the chosen style comes back with Paid.

## The installed app shows old screens or the Offline page while online

A new deploy installs a new service worker on the next visit, and the worker takes over at once. If a browser still shows old assets, DevTools → Application → Service workers → Unregister (or Storage → Clear site data) and reload. The Offline page shows only when a page couldn't be loaded at all: check that the site answers (`curl -I https://<domain>/`). Locally the worker is registered only by `npm run build`, not by `make dev`; after switching from a build to `make dev`, unregister it. See [docs/how-to/pwa.md](how-to/pwa.md).
