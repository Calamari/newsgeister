# Accounts: sign-up, handles, mail, admins, export and deletion

Accounts use the framework's own auth: registration, email verification, login, logout, password reset and social login. Architecture: `docs/architecture.md` §8.1.

## Sign up locally

```shell
make start && make migrate
make web       # or make dev
make worker    # sends account mail (mail queue), so it must run
```

1. Open http://127.0.0.1:8000/register, pick a handle, an email and a password, and tick "I accept the terms" (`docs/how-to/legal.md`).
2. The next page says to check your email; you are not signed in yet. Account mail goes through the queue, so the **worker** sends it, to Mailpit with the `.env.example` settings: open the email at http://127.0.0.1:8125 and its verification link (`/email/verify/…`). With `MAIL_MAILER=log` the link is in the worker's output instead.
3. Opened in the browser you signed up in, the link verifies the address without signing you in, and the sign-in page says the email is confirmed. Opened anywhere else (say, the phone's mail app), it asks you to sign in first and then verifies, so that nobody's click verifies an account someone else signed up with their address. Sign in and add a few sources; the stream fills from their recent stories.

Sign-up never says whether an address already has an account: it answers the same, and the owner of that address gets a note (at most once an hour) instead of a link. That's why sign-up doesn't sign anyone in.

Password reset works the same way: http://127.0.0.1:8000/forgot-password, then the link in Mailpit (or the worker's log).

## Handles

- 3–30 letters, digits or `_`, unique without regard to case, stored and shown in lowercase. A leading `@` and spaces are dropped as typed.
- Reserved words (`admin`, `support`, route names, …) are in `internal/domain/reserved_handles.txt`, one per line; `#` starts a comment. A handle that starts with a reserved word and `_` (`admin_team`) is reserved too.
- The forms check availability as you type (`GET /handles/{handle}`, 60 a minute per client).
- After a rename the old handle stays reserved for its former owner for 90 days (`handle_reservations`); they can take it back, nobody else can. Since every rename holds a handle, a handle can change once a day.
- **Accepted:** once the 90 days are over, the old handle is free, and someone else can take it. Old links to `/@old/recommends` (in emails, bookmarks, other sites) then lead to the new owner's page. We don't redirect old handles or keep them forever: a handle is how people find each other, and holding every former handle would let one person take many. This is a product decision, not a bug (phase 8a review, Minor 14).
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

## Download my data

Settings → "Your data" → **Download my data** (GDPR Art. 15 and 20). Code: `privacy/export.go`, `internal/privacy/export.go`; tests: `tests/feature/export_test.go`.

- It queues `privacy.export` on the `privacy` queue, which writes one ZIP to the exports disk (`EXPORTS_DISK`, by default the raw HTML's disk: MinIO locally): a `README.md` explaining each file, and JSON files for the account, previous handles, subscriptions, source searches, rules, agent conversations, votes, saved stories, history, stats, taste, label requests, friends, requests, blocks, recommendations sent and received, comments, reports filed, invites, digest settings and sends, billing records, sessions and score flags.
- **Other people appear by handle only**: never another person's email address, and nothing of theirs that the person couldn't see in the app (a test seeds markers in another person's private data and checks they are absent). Invite addresses are stored only as a keyed hash, so the export says an invite went to "an address" and contains none.
- The email links to `/exports/{id}`, signed and valid for 7 days (`domain.RetainExports`), for the signed-in owner only. The file is deleted by the daily purge after that.
- **One export per 24 hours** (`domain.ExportEvery`); the button says when the next one is possible.
- A person with 50,000 votes, 20,000 events, 500 recommendations and 1,000 comments exports in about 0.2 s, 0.6 MB zipped (12 MB of JSON), with the heap below 20 MB: rows are streamed into the ZIP, never held (`PRIVACY_BENCH_DATABASE_URL`, `tests/feature/privacy_bench_test.go`).

## Deleting an account

Settings → **Delete my account**: type the handle, and the password; an account without a password (made with a provider) gets an email with a signed link instead, valid for an hour. Code: `privacy/deletion.go`, `internal/store/privacy.go`; tests: `tests/feature/deletion_test.go`.

The person is signed out at once; `users.deletion_requested_at` (and a cleared remember token) keeps any other session from being used until the job has run (`privacy.Deleting`). The `privacy.delete-account` job then runs right away, in this order:

1. `billing.CloseAccount`: cancels at Mollie and refunds per ADR 0008 when billing is on. While billing is off Mollie can't be reached: a subscription that still looks live (often a `pending` one from a checkout that was left) is ended in the database only (`status = canceled`, `ended_by = app`), and an error in the log names it, for an admin to cancel in the Mollie dashboard. The deletion doesn't wait for that: the person was told their account goes.
2. Signs the person out everywhere (their sessions are deleted).
3. Deletes or anonymises, in one transaction:
   - deleted with the row (on delete cascade): subscriptions and source searches, rules, votes, saves, events, stats, taste, agent conversations, friends, requests, blocks, recommendations (with their recipients and comments), comments, invites, digest settings and sends, data exports (their files are deleted after the transaction), sessions;
   - **reports they filed** stay, without the reporter (and their name and address);
   - **reports about their content** stay with the snapshot, for the moderation record (`docs/how-to/moderation.md`);
   - **receipts** stay, without the address they were sent to, for 8 years from the end of the year they were issued in (§ 147 AO, § 14b UStG, as amended by BEG IV; a tax adviser should confirm), linked to an `account_tombstones` row that holds only when the account was deleted and until when its receipts are kept. The closed Mollie customer and its payments point to the tombstone too; the daily purge deletes all of it after the period. A closed customer without receipts (nothing was paid for) is deleted, with its payments and subscriptions, 60 days after closing (`domain.RetainClosedBillingCustomers`, after the 30 days in which the hourly check still goes through it);
   - **a handle kept as text** (`eval_entries.labelled_by`, an admin who labelled eval entries) is cleared. `TestDeletingAnAccountLeavesNothingOfThePerson` scans every text column of every table for the deleted handle and address;
   - **the handle** is reserved for everyone for 90 days (`handle_reservations` with no owner), and handles the person held from earlier renames stay reserved, for everyone, until their 90 days end.
4. Sends a confirmation to the old address, once: a second run of the job (a retry, or a job the sweep queued) finds the account gone and sends nothing.

**A deletion can't get stuck.** The job tries 5 times (10 s, 1 min, 10 min apart). An account whose deletion was asked for more than an hour ago and that still exists is queued again by `privacy:sweep-deletions`, every hour at :41 (`commands/schedule.go`); `/admin` warns about any deletion pending for more than 24 hours, with a link to the failed jobs. The person stays signed out meanwhile.

**Mail queued before the deletion doesn't reach the person after it.** When the deletion is asked for, a keyed hash of the address is kept for 30 days (`domain.RetainGoneAddresses`, in the cache); every mailer drops an email to that address (`privacy.Undeliverable`, wired in `mailers.Register`), except the deletion's confirmation (`privacy.Farewell`).

**An export can't outlive the deletion.** The export job records its file, and the deletion lists the files, under one lock per person (`Store.LockPerson`): an export finished after the deletion finds its row gone, deletes its file and sends no link. The deletion also deletes the person's whole folder (`exports/{id}/`), and the daily purge deletes the folder of anyone who no longer exists.

**Every foreign key a deletion reaches has an index its cascade can use.** `TestEveryCascadeOfADeletionUsesAnIndex` checks all of them, through the cascades, with a generic plan and table scans discouraged; add an index with any new table that references `users` or a table deleted with it. Deleting the benchmark person above takes about 50 ms.

## Deleting expired data

`privacy:prune` runs daily at 03:17 (`commands/schedule.go`), and by hand with `go run . privacy:prune`. Each step logs how many rows it deleted; one failing step doesn't stop the others. Periods are constants in `internal/domain/retention.go`, which the privacy policy quotes (`docs/how-to/legal.md`):

| Step | Deletes |
| --- | --- |
| invites and limits | unused invites after 30 days, uses of the daily limits after a day |
| agent conversations | conversations 30 days after the last message; who flagged a score after 30 days |
| digest records | digest records after 90 days, link hits after a day |
| raw HTML | fetched pages after `RAW_HTML_RETENTION_DAYS` (30) |
| data exports | export files and rows 7 days after they were ready |
| export folders | the export folder of anyone who no longer exists |
| sessions | sessions past their lifetime |
| expired cache entries | password reset tokens (an hour) and everything else expired in the database cache |
| schedule runs, failed jobs | after 30 days |
| handle reservations | when they end (90 days) |
| deleted accounts' receipts | the receipts, closed customer and tombstone after the receipts' period |
| closed billing customers | a deleted account's Mollie customer without receipts, with its payments and subscriptions, 60 days after closing |
| reports | 365 days after the last decision (never while open or while an objection waits) |

Opt-outs from invite emails (an address's keyed hash) are kept as long as the app runs, so the address is never emailed again; the record that a person invited an address stays until that person deletes their account, so the address never gets a second invite from them.

## Rate limits

Every route, command and job that sends mail or calls a model, with its limits and the test that hits each: `docs/how-to/limits.md`. There is no account lockout: a lockout would let anyone lock a known handle out.
