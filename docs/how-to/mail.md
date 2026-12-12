# Mail

NewsGeister sends four kinds of email: account mail (verification, reset and email-change links), invites, billing receipts and the morning digest. All of them go through one mailer, which `MAIL_MAILER` names. The sender is `MAIL_FROM_ADDRESS` and `MAIL_FROM_NAME`.

## The mailers

| `MAIL_MAILER` | What it does | Settings |
| --- | --- | --- |
| `log` | Writes each email to the log of the process that sends it (the queue worker for queued mail). The default when `MAIL_MAILER` isn't set, so CI and a checkout without `.env` need nothing. | none |
| `smtp` | Sends over SMTP: Mailpit locally, or any provider's SMTP submission server. Ours (`mailers/smtp.go`). | `MAIL_HOST`, `MAIL_PORT`, `MAIL_USERNAME`, `MAIL_PASSWORD`, `MAIL_ENCRYPTION` |
| `eusend` | eusend's HTTP API. Ours (`mailers/eusend.go`). | `MAIL_EUSEND_KEY` |
| `resend` | Resend's HTTP API (Laravel Go). | `RESEND_API_KEY` |
| `ses` | Amazon SES (Laravel Go). | `AWS_DEFAULT_REGION`, the AWS keys, optional `SES_CONFIGURATION_SET` |
| `failover` | Tries mailers in order until one takes the email (Laravel Go). | `MAIL_FAILOVER`, e.g. `eusend,smtp` (default: `resend,ses`) |

The settings of the mailer in use (and of every mailer `failover` tries) are checked at start: wrong ones stop the app with a `config: …` message that gives the reason. A mailer that isn't in use may have no settings at all; sending through it by name (`mail.Use("smtp")`) then fails and says what is missing.

### Timeouts and the failover mailer

One delivery through `smtp` or `eusend` gives up after 25 seconds (`mailers.SendTimeout`); Laravel Go's `resend` and `ses` after 30. The jobs that send email may run for a minute (Laravel Go's queued mail, the invite) or two (the digest). So the failover mailer can try a second mailer after the first timed out and still finish inside the job: two of ours take at most 50 s, one of ours and `resend` or `ses` 55 s. `resend,ses` (60 s) and three mailers don't fit in a minute: list at most two in `MAIL_FAILOVER`, at least one of them ours.

### SMTP

- `MAIL_ENCRYPTION`: `tls` (TLS from the first byte, usually port 465), `starttls` (usually 587; the default) or `none` (Mailpit only). With `starttls`, a server that doesn't offer STARTTLS gets nothing. The server's certificate is always checked.
- `MAIL_PORT` defaults to 465, 587 or 25 for the three.
- `MAIL_USERNAME` and `MAIL_PASSWORD`: AUTH PLAIN, or LOGIN when the server offers only that. The password never goes out over a plain connection, except to this machine.
- Production refuses `none`, Mailpit's ports (1025, 1125) and a host on this machine: `localhost` and its aliases (`localhost.localdomain`, `ip6-localhost`, …), any loopback address, also written short (`127.1`) or as a number (`2130706433`, `0x7f000001`), and a name that resolves to one (looked up at start; if the lookup fails, the app logs a warning and starts).
- The message is Laravel Go's MIME form of the email: text and HTML parts, `Reply-To`, our headers (`List-Unsubscribe`, `List-Unsubscribe-Post`), and a `Message-ID` made from the email's ID. The digest outbox stores its email with a fixed ID, so every delivery of one digest has the same `Message-ID`. Header lines longer than 78 characters are folded at white space (RFC 5322), so a long subject or name stays far below the 998-byte limit. The digest and invite subjects carry at most 80 characters of a story's title.
- A 5xx answer (unknown mailbox, refused sender, wrong password) fails a queued email at once; anything else is tried again. Errors never contain addresses: a server's answer that quotes one has it replaced with `[address]` (`internal/redact`, which also cuts URL query strings and replaces API keys and tokens).
- The greeting (EHLO) uses the host of `APP_URL`.

### eusend

eusend (https://eusend.dev/docs) is an EU-hosted provider with an HTTP API and SMTP. The `eusend` driver follows its documentation for `POST https://api.eusend.dev/emails`: `Authorization: Bearer <key>`, the email's ID as `Idempotency-Key`, `track_opens` and `track_clicks` off on every email (the digest has no tracking pixel, and rewritten links would break its story links). A `sending_access` key is enough. Keys are `eu_live_…` or `eu_test_…`; a test key is accepted and never delivered, so production refuses it.

eusend takes a display name (`"NewsGeister" <hello@…>`) only on `from`; `to`, `cc`, `bcc` and `reply_to` go as bare addresses, their domains in ASCII (punycode) form.

Whether a refusal is final depends on eusend's `code` (https://eusend.dev/docs/errors), not on its HTTP status:

| Codes | What the queue does |
| --- | --- |
| `RATE_LIMITED`, `INTERNAL_ERROR`, `ATTACHMENT_STORAGE_ERROR` | Tries again. A `Retry-After` is waited out first. |
| `SERVICE_PAUSED`, `SENDING_SUSPENDED`, `ACCOUNT_RESTRICTED`, `WORKSPACE_INACTIVE`, `DAILY_LIMIT_EXCEEDED`, `MONTHLY_LIMIT_EXCEEDED` | Tries again, and logs a warning (`eusend refused an email for now`) with the code and why: the account needs someone (support, billing) or the ceiling a new day. |
| `CONFLICT` (409) | Fails the email: the idempotency key matched an earlier request eusend can't tell apart, and the same key can't change that. |
| `VALIDATION_ERROR`, `BAD_REQUEST`, `UNAUTHORIZED`, `FORBIDDEN`, `NOT_FOUND`, `PAYLOAD_TOO_LARGE`, `PLAN_LIMIT_EXCEEDED`, `DOMAIN_NOT_VERIFIED`, `ALL_SUPPRESSED`, `RECIPIENT_DOMAIN_UNDELIVERABLE`, `SENDER_NOT_PERMITTED`, `LIST_SEND_HELD`, `BROADCAST_HELD` | Fails the email. |
| Any other code | By status: 408, 429 and 5xx try again, the rest fail. |

Laravel Go's queued mail tries three times (10 s, then 1 min apart); the digest outbox has its own retries (`docs/how-to/digest.md`).

Its SMTP works through the `smtp` driver as well: `MAIL_HOST=smtp.eusend.dev`, `MAIL_PORT=465`, `MAIL_ENCRYPTION=tls`, `MAIL_USERNAME=eusend` (the literal word), `MAIL_PASSWORD=<the API key>`.

The driver was written from the documentation and tested against a local stand-in (`tests/feature/mail_test.go`); it hasn't sent through eusend itself yet.

## Choosing a provider

- **SMTP or API.** Nearly every provider offers SMTP, EU ones included (eusend, Brevo, Mailjet, Scaleway TEM and others), so the `smtp` driver covers them without code. An API driver is worth writing when the idempotency key matters (below) or the provider has features SMTP can't carry.
- **Idempotency.** The digest outbox delivers the same stored email again after a failure, possibly after the provider already took it (`docs/how-to/digest.md`). Only a provider that honours the email's ID as an idempotency key sends it once:

  | Provider | Honours the email ID |
  | --- | --- |
  | `resend` (API) | Yes: `Idempotency-Key`, kept for 24 hours (a digest's retries end within 3). Over SMTP, Resend reads a `Resend-Idempotency-Key` header, which we don't set. |
  | `eusend` (API) | Yes: `Idempotency-Key`, per its documentation; how long keys are kept isn't documented. |
  | `ses` | No. |
  | `smtp` (any provider) | No. The `Message-ID` is the same on every delivery, and some mailbox providers show a second copy with the same `Message-ID` only once, but don't count on it. |

  With a provider that doesn't honour it, a rare second delivery of a digest or receipt can arrive twice.
- **Bounces and complaints** come back through the provider's webhooks (below). Only `resend` and `eusend` have them in the app; with another provider, bounces aren't seen and mail keeps going to dead addresses.
- **Amazon SES** reports bounces and complaints only through SNS (an SNS topic subscribed to an HTTPS endpoint, with SNS's own signature scheme and a subscription handshake). That isn't built: with `ses`, set up SES's account-level suppression list instead, and add an SNS endpoint before relying on SES alone.

## Bounces and complaints

The provider calls `https://APP_DOMAIN/webhooks/mail/<provider>` (`resend` or `eusend`) for every hard bounce and spam complaint. The route exists only when that provider's secret is set:

- `MAIL_RESEND_WEBHOOK_SECRET`: Resend's `whsec_…` signing secret;
- `MAIL_EUSEND_WEBHOOK_SECRET`: eusend's webhook secret.

`app:doctor` reports the active mailer's secret if it's missing.

**Checking a call** (`internal/mailhooks`):

- **The signature.** Resend signs with Svix (`svix-id`, `svix-timestamp`, `svix-signature`); eusend uses the same Standard Webhooks scheme under `webhook-*` headers, with the secret used as it is. Both are checked with the Standard Webhooks library (HMAC-SHA256 over id, timestamp and body, compared in constant time).
- **The timestamp** must be within 5 minutes of now.
- **Replays.** A call whose id was seen before does nothing (`mail_webhook_deliveries`, kept 7 days, `domain.RetainMailWebhooks`). Providers retry with the same id.

A failed check answers 401 and is logged without the body. A good call answers 200 at once; the work goes onto the `mail` queue, so it's done before the next email goes out.

**What a call does** (`bounces/bounces.go`). Only the keyed hash of the address is stored (`email_bounces`), never the address:

| Event | Digest | Invites | Account mail |
| --- | --- | --- | --- |
| **Hard bounce** (Resend: `email.bounced` with `bounce.type` `Permanent`, or `email.suppressed`; eusend: `email.bounced` unless `counts_toward_reputation` is false, or `email.suppressed`) | Stops (`digest.SuppressFor`, reason `bounce`) | Stop (opt-out list) | Stops, except what lets the person back in: **password resets, address verification and email-change links always go out**, and so do the admins' `monitor:check` alerts. Settings shows "Your email bounces". |
| **Complaint** (`email.complained`) | Stops (reason `complaint`) until the person turns it back on in Settings | Stop | Keeps going: every account email is one the person asked for at that moment, or a security or legal notice |
| **Failed** (`email.failed`: the provider didn't send, a quota say) | Nothing; logged by `web` as "The mail provider couldn't send an email." with its reason | Nothing | Nothing |
| Soft bounce, delivery, open, click | Nothing | Nothing | Nothing |

- **An eusend bounce with `counts_toward_reputation: false`** is about the sender (a blocklist, our reputation), not the address, so the address stays.
- **Which address.** Resend's `data.to` is documented as "the impacted recipient email addresses", with no per-recipient detail. Our emails each go to one person, so it is that person's address.
- **Retries.** The provider's retry of a call does nothing (above). The queued job is one transaction that also notes the report as done (`mail_webhook_deliveries` with provider `<provider>#applied`), so a job that runs again counts nothing twice.
- **The digest after a complaint.** Turning the digest on in Settings is the person's own opt-in: it overrides their complaint for the digest (`email_bounces.digest_opt_in_at`, logged as "A person turned the digest back on after a complaint"). Invites stay stopped. A new complaint stops the digest again.
- **A digest the person had turned off** stays theirs: a bounce or complaint doesn't mark it, and nothing below turns it on.

### Recovering an address that bounced

A hard bounce can be a mailbox's bad day. Nobody is locked out by it: the password reset and the verification link still reach the address, and the answer on the page is the same whether or not it bounced. To send everything to it again:

- **The person:** Settings → "Your email bounces" → "Try my address again". A new address starts clean.
- **An admin:** `/admin/people` marks the person with "Address bounces"; "Clear bounce" clears it. The log line "An admin cleared an address's hard bounce." names the admin and the person.
- **An operator:** `docker compose run --rm --no-deps scheduler web bounces:forget <handle>` (logged with `by=bounces:forget`).

Each of them also turns the digest back on, on the schedule the person had, if the bounce had turned it off. If the address bounces again, the provider reports it and it all stops again.

- **Statistics.** Each day's sends, bounces and complaints are counted in `mail_stats_daily`, without addresses. The `/admin` overview warns above a 2 % bounce rate or a 0.1 % complaint rate over 7 days (with at least 100 emails sent); `monitor:check` emails it (`docs/how-to/monitoring.md`).

### Setting up the webhook

- **Resend:** Dashboard → Webhooks → Add endpoint.
  - URL: `https://APP_DOMAIN/webhooks/mail/resend`.
  - Events: `email.bounced`, `email.complained`, `email.suppressed` and `email.failed` (others are ignored).
  - Copy the signing secret into `MAIL_RESEND_WEBHOOK_SECRET`.
- **eusend:** Dashboard → Webhooks (or `POST /webhooks` in its API, https://eusend.dev/docs).
  - URL: `https://APP_DOMAIN/webhooks/mail/eusend`.
  - Events: `email.bounced`, `email.complained`, `email.suppressed` and `email.failed`.
  - Copy the secret it shows once into `MAIL_EUSEND_WEBHOOK_SECRET`.

Then deploy, and send a test event from the provider's dashboard:

- The provider should show the call answered with 200.
- `worker-mail`'s log shows "A provider reported an address; mail to it is held back." for a bounce or complaint.
- A refused call is logged by web as "A mail webhook call was refused." with the reason, usually a wrong secret or a clock more than 5 minutes off.

A real test bounce (Resend's `bounced@resend.dev`) also counts in `mail_stats_daily`.

## DNS for the sending domain

The provider shows the exact records when the domain is added; set all of them before the first real email. In short:

| Record | What | Example |
| --- | --- | --- |
| SPF | TXT on the domain (or the provider's return-path subdomain) naming the provider's senders | `v=spf1 include:<provider's SPF host> ~all` |
| DKIM | One or more TXT or CNAME records with the provider's public keys | `resend._domainkey`, `eusend._domainkey`, … as shown |
| Return path | A subdomain (often `bounces.` or `send.`) pointing at the provider, so bounces go to it | MX or CNAME as shown |
| DMARC | TXT on `_dmarc`, saying what receivers do with mail that fails SPF and DKIM, and where reports go | `v=DMARC1; p=none; rua=mailto:dmarc@APP_DOMAIN` at first; `p=quarantine` once the reports are clean |

- **Send from a subdomain** (`mail.example.org` or the app's own domain). Then a bad reputation of the app's mail can't touch the company's own mailboxes.
- **Gmail and Yahoo require** SPF, DKIM, DMARC, and a one-click `List-Unsubscribe` on bulk mail. The digest and invites have it.
- **Check** with the provider's domain page (all green) and one email to a Gmail and an Outlook address: "Show original" must say `SPF: PASS`, `DKIM: PASS`, `DMARC: PASS`. This is a launch checklist item (`docs/how-to/launch.md`).

## Adding a driver

1. Write the transport in its own file under `mailers/`, with a constructor that reads its `MAIL_<DRIVER>_*` settings and refuses wrong ones. Model it on `mailers/eusend.go`:

   ```go
   // mailers/postmark.go
   type Postmark struct{ Token, Endpoint string }

   func newPostmark(env *config.Env, cfg *config.Config) (mail.Transport, error) {
       t := &Postmark{Token: env.String("MAIL_POSTMARK_TOKEN", "")}
       if t.Token == "" {
           return t, errors.New("config: MAIL_POSTMARK_TOKEN is empty")
       }
       return t, nil
   }

   func (t *Postmark) Send(ctx context.Context, email *mail.Email) error {
       res, err := httpclient.Header("X-Postmark-Server-Token", t.Token).
           JSON(map[string]any{"From": email.From.String(), "To": …, "Subject": email.Subject,
               "HtmlBody": email.HTML, "TextBody": email.Text, "Headers": …}).
           Post(ctx, cmp.Or(t.Endpoint, "https://api.postmarkapp.com")+"/email")
       if err != nil {
           return err
       }
       if !res.Successful() {
           return &mail.RejectedError{Provider: "Postmark", Status: res.Status, Err: …}
       }
       return nil
   }
   ```

2. Add it to `drivers` in `mailers/mailers.go`: `{Name: "postmark", New: newPostmark}`.
3. Pass the email's ID as the idempotency key if the provider has one, send our headers (`email.Headers`), turn tracking off, give the request `mailers.SendTimeout`, and keep addresses and keys out of errors (`redact.Text`). A `mail.RejectedError` makes a 4xx other than 408, 409 and 429 permanent; if the provider's error codes say more, decide by them, as `eusendTemporary` does.
4. Test it against an `httptest` server with `Endpoint` pointing at it, as `tests/feature/mail_test.go` does for eusend. Tests never reach the provider.
5. Add its settings to `.env.example` (commented out) and this page.

## Locally: Mailpit

`make start` runs Mailpit. `.env.example` sends everything there:

```ini
MAIL_MAILER=smtp
MAIL_HOST=127.0.0.1
MAIL_PORT=1125
MAIL_ENCRYPTION=none
```

Open http://127.0.0.1:8125 to read every email the app sends (sign-up, reset, invites, receipts, digests) with its headers and both parts. The HTTP API at http://127.0.0.1:8125/api/v1/messages lists them for scripts. Mailpit delivers nothing onward. An `.env` from before this change still has `MAIL_MAILER=log`: copy the four lines over.

`make digest-preview handle=…` sends to Mailpit when the app sends there (`MAIL_HOST` on this machine and `MAIL_PORT` Mailpit's: `FORWARD_MAILPIT_PORT`, or its own 1025), and to the log otherwise, never to a real inbox.

Without `.env` (CI, a clean checkout) `MAIL_MAILER` is unset, which means `log`.

## Tests

- `mailers/smtp_test.go`: an in-process SMTP server (`internal/smtpfake`, with a CA of its own) checks the envelope (Bcc only there), the MIME parts, the headers and their folding, `Message-ID`, STARTTLS and TLS, AUTH PLAIN and LOGIN, a certificate it can't verify, refusals, a silent server, the names of this machine, and the production rules.
- `tests/feature/mail_test.go`: sign-up, an invite and a digest (refused once, then delivered with the outbox's ID) through the SMTP mailer; the production checks at start (DNS answered by a stub); eusend against `httptest`: bare recipient addresses, and every refusal code.
- `internal/mailhooks`: both providers' signature schemes, with payloads in the shapes of their documentation; a changed body, a wrong secret, an old or future timestamp.
- `tests/feature/mail_webhooks_test.go`, per provider:
  - a valid signature;
  - an invalid one (changed body, forged signature);
  - a replay;
  - that a hard bounce stops all mail to the address and a complaint the digest and invites only;
  - that the route doesn't exist without a secret;
  - the Settings notice until "Try my address again".

Feature tests otherwise run with `MAIL_MAILER=log` and the mail fake (`mailtest`).
