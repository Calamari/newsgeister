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

The settings of the mailer in use (and of every mailer `failover` tries) are checked at start: wrong ones stop the app with a `config: …` message. A mailer that isn't in use may have no settings at all; sending through it by name (`mail.Use("smtp")`) then fails and says what is missing.

### SMTP

- `MAIL_ENCRYPTION`: `tls` (TLS from the first byte, usually port 465), `starttls` (usually 587; the default) or `none` (Mailpit only). With `starttls`, a server that doesn't offer STARTTLS gets nothing. The server's certificate is always checked.
- `MAIL_PORT` defaults to 465, 587 or 25 for the three.
- `MAIL_USERNAME` and `MAIL_PASSWORD`: AUTH PLAIN, or LOGIN when the server offers only that. The password never goes out over a plain connection, except to this machine.
- Production refuses `none`, a host on this machine (`localhost`, `127.0.0.1`, `::1`) and Mailpit's ports (1025, 1125).
- The message is Laravel Go's MIME form of the email: text and HTML parts, `Reply-To`, our headers (`List-Unsubscribe`, `List-Unsubscribe-Post`), and a `Message-ID` made from the email's ID. The digest outbox stores its email with a fixed ID, so every delivery of one digest has the same `Message-ID`.
- A 5xx answer (unknown mailbox, refused sender, wrong password) fails a queued email at once; anything else is tried again. Errors never contain addresses: a server's answer that quotes one has it replaced with `[address]`.
- The greeting (EHLO) uses the host of `APP_URL`.

### eusend

eusend (https://eusend.dev/docs) is an EU-hosted provider with an HTTP API and SMTP. The `eusend` driver follows its documentation for `POST https://api.eusend.dev/emails`: `Authorization: Bearer <key>`, the email's ID as `Idempotency-Key`, `track_opens` and `track_clicks` off on every email (the digest has no tracking pixel, and rewritten links would break its story links). A `sending_access` key is enough. Keys are `eu_live_…` or `eu_test_…`; a test key is accepted and never delivered, so production refuses it.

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
- **Bounces and complaints** come back through each provider's webhooks, which phase 8 sets up.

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
3. Pass the email's ID as the idempotency key if the provider has one, send our headers (`email.Headers`), turn tracking off, and keep addresses out of errors (`digest.RedactAddresses`). A `mail.RejectedError` makes a 4xx other than 408, 409 and 429 permanent.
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

`make digest-preview handle=…` sends to Mailpit when the app sends there, and to the log otherwise, never to a real inbox.

Without `.env` (CI, a clean checkout) `MAIL_MAILER` is unset, which means `log`.

## Tests

- `mailers/smtp_test.go`: an in-process SMTP server (`internal/smtpfake`, with a CA of its own) checks the envelope (Bcc only there), the MIME parts, the headers, `Message-ID`, STARTTLS and TLS, AUTH PLAIN and LOGIN, a certificate it can't verify, refusals, a silent server, and the production rules.
- `tests/feature/mail_test.go`: sign-up, an invite and a digest (refused once, then delivered with the outbox's ID) through the SMTP mailer; the production checks at start; eusend against `httptest`.

Feature tests otherwise run with `MAIL_MAILER=log` and the mail fake (`mailtest`).
