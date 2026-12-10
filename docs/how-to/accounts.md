# Accounts: sign-up, handles, mail and admins

Accounts use the framework's own auth: registration, email verification, login, logout, password reset and social login. Architecture: `docs/architecture.md` §8.1.

## Sign up locally

```shell
make start && make migrate
make web       # or make dev
make worker    # sends account mail (mail queue), so it must run
```

1. Open http://127.0.0.1:8000/register and pick a handle, an email and a password.
2. Account mail goes through the queue, so the **worker** writes it to its log (`MAIL_MAILER=log`). Copy the verification link from the worker's output (`/email/verify/…`) and open it in the same browser.
3. You land on Sources. Subscribe to a few sources; the stream fills from their recent stories.

Password reset works the same way: http://127.0.0.1:8000/forgot-password, then the link in the worker's log.

## Handles

- 3–30 letters, digits or `_`, unique without regard to case, stored and shown in lowercase. A leading `@` and spaces are dropped as typed.
- Reserved words (`admin`, `support`, route names, …) are in `internal/domain/reserved_handles.txt`, one per line; `#` starts a comment. A handle that starts with a reserved word and `_` (`admin_team`) is reserved too.
- The forms check availability as you type (`GET /handles/{handle}`, 60 a minute per client).
- After a rename the old handle stays reserved for its former owner for 90 days (`handle_reservations`); they can take it back, nobody else can.
- Others only ever see the handle. The email appears only in the owner's Settings.

## Mail

Laravel Go v0.3 has no SMTP mailer, so Mailpit stays empty.

- Dev and tests: `MAIL_MAILER=log`. The worker that sends the mail logs it.
- Production: Resend.
  ```dotenv
  MAIL_MAILER=resend
  RESEND_API_KEY=…                     # from the Resend dashboard
  MAIL_FROM_ADDRESS=hello@your-domain  # a domain verified at Resend
  ```
- Account mail (verification, password reset) is queued on its own `mail` queue. `make worker` works it before discovery and ingest (`--queue=mail,discovery,default`), so a backlog of articles doesn't hold up a sign-up.

## Social login

Each provider's button appears only when both of its keys are set: `GOOGLE_CLIENT_ID`/`GOOGLE_CLIENT_SECRET`, `GITHUB_…`, `MICROSOFT_…`. Register the callback `APP_URL/auth/{provider}/callback` with the provider (`google`, `github`, `microsoft`).

- A profile is linked to an existing account by its verified email. An unverified account with that email loses its password on linking, since someone else may have opened it.
- A new person picks a handle at `/signup/handle` before the account exists. The provider's verified email counts as verified.

## Closing sign-up

`REGISTRATION_OPEN=false` closes registration with an email and with a social login (existing accounts still sign in). The register page then says sign-up is closed.

## Admins

`/admin/*` is for signed-in admins (`users.is_admin`); everyone else gets a 404, and guests are sent to sign in first.

```shell
laravel users:make-admin <handle>            # or: go run . users:make-admin <handle>
laravel users:make-admin <handle> --revoke
```

## Rate limits

A minute, per IP for guests and per account once signed in: login 20, registration 5, password-reset links 5, resets 10, social callbacks 20, social sign-ups 10, resending the verification mail 6. Source discovery is limited per user: 5 a minute and 30 an hour.
