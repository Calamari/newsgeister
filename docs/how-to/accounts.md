# Accounts: sign-up, handles, mail and admins

Accounts use the framework's own auth: registration, email verification, login, logout, password reset and social login. Architecture: `docs/architecture.md` §8.1.

## Sign up locally

```shell
make start && make migrate
make web       # or make dev
make worker    # sends account mail (mail queue), so it must run
```

1. Open http://127.0.0.1:8000/register and pick a handle, an email and a password.
2. The next page says to check your email; you are not signed in yet. Account mail goes through the queue, so the **worker** sends it, to Mailpit with the `.env.example` settings: open the email at http://127.0.0.1:8125 and its verification link (`/email/verify/…`). With `MAIL_MAILER=log` the link is in the worker's output instead.
3. Sign in; the link then verifies the address and you land on Sources. Subscribe to a few sources; the stream fills from their recent stories.

Sign-up never says whether an address already has an account: it answers the same, and the owner of that address gets a note (at most once an hour) instead of a link. That's why sign-up doesn't sign anyone in.

Password reset works the same way: http://127.0.0.1:8000/forgot-password, then the link in Mailpit (or the worker's log).

## Handles

- 3–30 letters, digits or `_`, unique without regard to case, stored and shown in lowercase. A leading `@` and spaces are dropped as typed.
- Reserved words (`admin`, `support`, route names, …) are in `internal/domain/reserved_handles.txt`, one per line; `#` starts a comment. A handle that starts with a reserved word and `_` (`admin_team`) is reserved too.
- The forms check availability as you type (`GET /handles/{handle}`, 60 a minute per client).
- After a rename the old handle stays reserved for its former owner for 90 days (`handle_reservations`); they can take it back, nobody else can. Since every rename holds a handle, a handle can change once a day.
- Others only ever see the handle. The email appears only in the owner's Settings.

## Changing the email

In Settings, a new address needs the current password, or for an account without one a fresh sign-in with its provider. The new address waits in `users.pending_email` and gets a signed link (valid 60 minutes); the current address stays in use until the link is opened by the signed-in owner. An address that already has an account is answered like a free one, and its owner gets a note. Settings stay reachable before the email is verified, so a mistyped address can be corrected.

## Mail

Which mailer sends, and how to set up a provider: `docs/how-to/mail.md`.

- Dev: `MAIL_MAILER=smtp` to Mailpit (`.env.example`); read the mail at http://127.0.0.1:8125. Without `.env` the `log` mailer writes it to the worker's log. Tests use the mail fake.
- Production: a provider's SMTP or API (`smtp`, `eusend`, `resend`, `ses`), with `MAIL_FROM_ADDRESS` on a domain verified there.
- Account mail (verification, password reset) is queued on its own `mail` queue. `make worker` works it before every other queue (see the queues in `local-setup.md`), so a backlog of articles doesn't hold up a sign-up.

## Social login

Each provider's button appears only when both of its keys are set: `GOOGLE_CLIENT_ID`/`GOOGLE_CLIENT_SECRET`, `GITHUB_…`, `MICROSOFT_…`. Register the callback `APP_URL/auth/{provider}/callback` with the provider (`google`, `github`, `microsoft`).

- A profile is linked to an existing account by its verified email (compared in lowercase). An unverified account with that email loses its password on linking, since someone else may have opened it.
- A new person picks a handle at `/signup/handle` before the account exists. The provider's verified email counts as verified.

## Closing sign-up

`REGISTRATION_OPEN=false` closes registration with an email and with a social login (existing accounts still sign in). The register page then says sign-up is closed.

## Admins

`/admin` and everything under it is for signed-in admins (`users.is_admin`); everyone else gets a 404, also on the admin actions, and guests are sent to sign in first. The overview and the jobs panel: `docs/how-to/admin.md`.

```shell
laravel users:make-admin <handle>            # or: go run . users:make-admin <handle>
laravel users:make-admin <handle> --revoke
```

## Rate limits

A minute, per IP for guests and per account once signed in: login 20, registration 5, password-reset links 5, resets 10, social callbacks 20, social sign-ups 10, resending the verification mail 6, opening a verification or email-change link 6, saving Settings 10, requesting an email change 5. Source discovery is limited per user: 5 a minute and 30 an hour. There is no account lockout: a lockout would let anyone lock a known handle out.
