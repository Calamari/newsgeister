# Launch checklist

Everything the product owner does by hand before NewsGeister opens to the public, in order. Each step links to the page with the details. Tick the boxes in a copy of this page, not here.

Billing stays **off** at launch. It goes on later, with its own checklist (`docs/how-to/billing.md`, "Turn on billing").

## 1. Decide and sign up

- [ ] **The operator.** Decide who runs the site (a person or a company). The `LEGAL_*` values follow from that (`docs/how-to/legal.md`).
- [ ] **The VM.** A Linux VM in the EU: 4 vCPUs, 16 GB of memory, 160 GB of SSD, Docker with the Compose plugin (`docs/how-to/deploy.md`, "What it needs"). Sign the provider's data processing agreement (DPA).
- [ ] **Object storage.** Two buckets in the EU (files and backups), the backups in another location than the VM, each with credentials of its own. Sign the DPA.
- [ ] **The mail provider.** eusend or Resend, with an EU region and a DPA (`docs/how-to/mail.md`). Add the sending domain there.
- [ ] **The domain** and its DNS: A/AAAA records for `APP_DOMAIN` pointing at the VM, TTL 300 s.
- [ ] **Models.** An Anthropic API key and a Voyage API key with spending limits set at the providers, or Laya alone (`docs/how-to/scoring.md`). `AI_DAILY_BUDGET_USD` caps the app's own spend.

## 2. Legal texts

- [ ] **Write the real texts.** Impressum, privacy policy and terms, in English and German: `resources/legal/{en,de}/*.md`, six files. A lawyer reads them; ADR 0009's open questions go along.
- [ ] **Remove the stub markers** (the three lines at the top of each file) and give the terms a new version (`docs/how-to/legal.md`, "Writing the real texts").
- [ ] **Fill in the `LEGAL_*` values:**
  - `LEGAL_NAME`, `LEGAL_ADDRESS`, `LEGAL_EMAIL`;
  - for a company: `LEGAL_FORM`, `LEGAL_REPRESENTATIVE`, `LEGAL_REGISTER`, `LEGAL_VAT_ID`;
  - `LEGAL_SUPERVISORY_AUTHORITY`;
  - `LEGAL_HOSTING_PROVIDER` and `LEGAL_MAIL_PROVIDER`: the processors the privacy policy names. They must match the VM, storage and mail providers chosen above.
- [ ] **Production starts without `LEGAL_ALLOW_STUBS`.** It must not be in `deploy/.env`; `app:doctor` notes it if it is.

## 3. Mail

- [ ] **DNS records for the sending domain:** SPF, DKIM, the return path and DMARC (`p=none` first), as the provider shows them (`docs/how-to/mail.md`, "DNS for the sending domain"). The provider's domain page shows all of them verified.
- [ ] **The bounce and complaint webhook**, pointed at `https://APP_DOMAIN/webhooks/mail/<provider>`; its secret goes into `MAIL_<PROVIDER>_WEBHOOK_SECRET` (`docs/how-to/mail.md`, "Setting up the webhook").
- [ ] **With eusend: one real send through eusend.** The driver was written from its documentation and has never sent through eusend itself. After the deploy, sign up with a test inbox and check that the verification email arrives, then check eusend's dashboard.
- [ ] **Test inboxes:** a Gmail, an Outlook.com and a GMX or web.de address.
  - Sign up with each and request a password reset.
  - Turn the morning digest on for one of them.
  - In each email, "Show original" (or the headers) must say SPF, DKIM and DMARC `pass`.
  - The emails must land in the inbox, not in spam.
  - The digest's "Unsubscribe" must work from Gmail's own button (one-click `List-Unsubscribe`).
- [ ] **A test bounce and complaint** from the provider's dashboard. The provider shows a 200; `worker-mail`'s log shows the address held back (`docs/how-to/mail.md`).

## 4. Keys and configuration

- [ ] **`deploy/.env`** from `deploy/env.production.example` and **`deploy/backup.env`** from `deploy/backup.env.example`, every `REPLACE` value replaced (`docs/how-to/deploy.md`, "Configure").
- [ ] **`APP_KEY`, `EMAIL_HMAC_KEY`, `POSTGRES_PASSWORD` and `METRICS_TOKEN`** made fresh, and stored in the password manager together with the whole `deploy/.env`.
- [ ] **The backup keys** (`docs/how-to/backups.md`, "Keys"):
  - the operator's age key, made on your own machine (`docker run --rm --entrypoint age-keygen newsgeister:…`, or `age-keygen`); its secret half **offline**, in the password manager and on paper in a safe place, never on the VM;
  - the restore test's key, made on the VM in `deploy/secrets/` the same way and owned by uid 10001;
  - both public keys in `BACKUP_AGE_RECIPIENTS`.
- [ ] **Error tracking.** A Sentry-compatible project for the server and one for the browser (Sentry's EU region, GlitchTip or Bugsink); their DSNs go into `SENTRY_DSN` and `SENTRY_BROWSER_DSN` (`docs/how-to/monitoring.md`). Optional, but launch without it only on purpose.
- [ ] **The disk** has room for the restore test: about 3 times the backup's size free on the database's volume (`docs/how-to/deploy.md`, "The restore test's disk").
- [ ] **`app:doctor` reports no problem.** Run `docker compose run --rm --no-deps scheduler web app:doctor` with postgres up. Before the first deploy it notes that no migration has run; that is expected. Read its other notes too.

## 5. Deploy

- [ ] **journald keeps 14 days:** `MaxRetentionSec=14day` (`docs/how-to/deploy.md`, "Logs").
- [ ] **Start the stack:** `docker compose up -d --wait`. `https://APP_DOMAIN/up` answers `OK` and `/ready` answers `Ready.`.
- [ ] **`app:doctor --require-migrated` reports no problem:** `docker compose run --rm --no-deps scheduler web app:doctor --require-migrated`.
- [ ] **The first admin:** sign up, verify, then `docker compose exec web web users:make-admin <handle>`. The `/admin` overview shows no warning but "No backup has been taken yet".
- [ ] **Error tracking works,** if set up: provoke one server and one browser error (`docs/how-to/monitoring.md`, "Testing it"). Check that they arrived without an address, cookie or query string.

## 6. Backups

- [ ] **The first backup:** `docker compose exec scheduler web backup:run` (only the scheduler holds the backup credentials). It prints the object and its size.
- [ ] **One restore test:** `docker compose exec scheduler web backup:restore-test`. It prints the counts it found. The `/admin` backup warning clears and the admins get a "Cleared" email.
- [ ] **A real restore, once, with the operator's offline key:** on a scratch VM or your own machine with Docker, `backup:restore --key-file operator.key` into an empty database (`docs/how-to/backups.md`, "Restoring for real"). This proves the offline key works; the restore test only proves the VM's key does.

## 7. Monitoring

- [ ] **The uptime check** on `https://APP_DOMAIN/up` every minute, alerting after 2 failures, plus `/ready` every 5 minutes (`docs/how-to/monitoring.md`, "Uptime check"). Stop web for two minutes and check that the alert arrives.
- [ ] **The admins' alert emails arrive.** The first backup's "Cleared" email (step 6) proved it.
- [ ] **Optionally, a Prometheus** scraping the metrics (`docs/how-to/monitoring.md`, "Metrics").

## 8. Open

- [ ] **Seed the catalogue:** add the first sources and check they fetch (`/admin/sources`).
- [ ] **Billing stays off:** `MOLLIE_API_KEY` is empty and `app:doctor` notes "billing is off". It goes on later with `docs/how-to/billing.md`, "Turn on billing".
- [ ] **Registration:** `REGISTRATION_OPEN=true` opens sign-up to everyone; keep it `false` for an invite-only start.
- [ ] **A week after launch:** check `/admin` for bounce and complaint rates and failed jobs, and the Sunday restore test.
