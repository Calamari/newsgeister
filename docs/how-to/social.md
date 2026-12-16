# Social: friends, recommendations, comments and invites

Friends, recommendations, comments, invites by email and reports. Architecture: `docs/architecture.md` §8 and ADR 0006. Every answer that shows another person's data goes through `internal/policy`.

## Try it with the seed people

```shell
make start && make migrate
make seed-social   # refuses in production and when @mara exists
make web           # or make dev
make worker        # sends invite emails (mail queue)
```

| Handle | Email | Plan | Password |
|---|---|---|---|
| @mara | mara@example.com | free | `newsgeister-demo` |
| @jonas | jonas@example.com | free | `newsgeister-demo` |
| @lea | lea@example.com | paid | `newsgeister-demo` |
| @spammy | spammy@example.com | free | `newsgeister-demo` |

What the seed makes: @mara is friends with @jonas and @lea; @jonas has a request waiting at @lea; @lea blocked @spammy. Recommendations on a seed source ("Stadtbote (seed)", six stories) with notes and comments: public ones by @mara and @jonas, a recipients-only one by @lea (paid) to @mara, and one by @lea to `friend@example.org`, which waits as an invite. All seed accounts are verified. `make migrate-fresh` starts over.

Things to try: sign in as @mara and open **Friends** (`/friends`); open `/@mara/recommends` signed out and as @jonas; recommend a story from the stream (the send icon on a tile) as @mara (free) and as @lea (paid); block @mara as @jonas and look at both pages.

## Plans

`users.plan` is `free` or `paid`; the app reads it only through `User.CurrentPlan()` and `User.Entitlements()`. Mollie payments set it (`docs/how-to/billing.md`); without a Mollie key, and for testing, set it by hand. `users:plan` refuses an account with a live Mollie subscription unless `--force`.

```shell
go run . users:plan lea paid
go run . users:plan @lea free
```

Free: every recommendation is public on `/@handle/recommends`, also one sent to friends; the dialog says so. Paid: "Public" or "Only these people" per recommendation, the default set in Settings → Recommendations; plus the combined feed of everything friends recommend. A downgrade keeps the audience of earlier recommendations.

## Friends

- A request goes by handle (Friends → "Add a friend": search by handle prefix, at least 2 characters, at most 20 results; blocked people don't show up). A request to someone who already asked you makes you friends at once.
- Decline is silent: the sender keeps seeing "Requested". Cancel and unfriend are on the Friends page. There is no friend limit.
- Cancelling a request that was declined removes it from the sender's list only: it stays declined (`connections.hidden_from_sender`), so asking again shows "Requested" but never reaches the decliner a second time.
- Block (from a friend tile or someone's recommendations page) hides both people from each other: requests, search, inbox, feed, comments. On `/@handle/recommends` a signed-in person across a block (either way) gets what someone signed out gets (public recommendations, no comments, no summaries), not a 404, which would tell them about the block; the blocker sees Unblock there. A request to someone who blocked you still says "Request sent". The blocked list is in Settings → Blocked people, with Unblock.
- After an unfriend, recommendations already in the inbox stay; their comments go away, and new comments need friendship again.

## Recommendations

- The Recommend dialog opens from a stream tile, from Saved and from the Agent page's story. Pick friends, add up to 5 email addresses (invites, below) and a note of at most 500 characters.
- Recipients find it in Friends → "Recommended to you". The Friends link in the header shows the unread count (up to "99+"); the inbox is marked read when the page shows it.
- "Only these people" needs at least one friend or address after leaving out handles that aren't friends (or are hidden by a block); otherwise one answer for every reason: "Pick at least one friend or address, or make it public."
- Whoever may see a recommendation may open its story in the app, vote on it, save it and ask the agent about it, strangers on a public one too, and so may someone its owner blocked (a refusal would tell them about the block); that touches only their own stream (`policy.CanOpenRecommendedItem`).
- The paid combined feed stops after 50 pages ("That's all for now"); older recommendations are on each friend's page. Page numbers on every list are clamped (`domain.PageNumber`).
- `/@handle/recommends`: public recommendations, 20 a page, `noindex`. Signed out: title, source, date, the original link, the note and the signal bars, never the summary or excerpt. Signed-in friends also see the summary and comments.
- A recommendation writes an `events` row of kind `recommend`, recorded for the sender's own stats; Stats doesn't use it yet. Ranking and "Why?" never read friends, recommendations or friends' votes, saves and opens.

## Comments

Plain text, at most 1,000 characters; links are clickable with `rel="ugc nofollow noopener"`. Who may read and write follows architecture §8.2: the recommender's friends on a public recommendation, the recipients on a recipients-only one, nobody on the signed-out page. You can delete your own comments (hidden ones too) and any comment on your own recommendation. Comments across a block are hidden both ways.

## Invites by email

Recommending to an email address (or Friends → "Invite a friend", with or without a saved story) queues one `social.invite` job per address on the `mail` queue. The worker decides, and the sender always sees the same "sent" answer; nothing the sender can see differs between "I emailed this person's address" and "I didn't":

| The address… | What happens |
|---|---|
| opted out | nothing |
| is over a limit per address (below) | nothing |
| belongs to a verified account, nothing between the two | a friend request hidden from the sender (it never shows in their "Sent" list) and the recommendation in the account's inbox; no email |
| belongs to a verified account, friends or a request either way | the recommendation in the inbox only; edges stay as they are |
| belongs to a verified account that declined or blocked the sender (or that the sender blocked) | nothing |
| is new | an invite (30 days) and one email |

An email invite never makes friends and never answers a request. When the sender later asks the same person by handle, the hidden request becomes theirs, dated then, like any other.

- **What is stored**: only `HMAC-SHA256(EMAIL_HMAC_KEY, lowercased trimmed address)`, in `invites`, `invite_sends`, `email_suppressions` and `users.email_hmac`. The job carries the address encrypted with `APP_KEY` and decrypts it only in memory; a failing provider error is logged with the address replaced. An invite email can't be re-sent, since the address is gone.
- **The email** is in German or English, by the sender's email language: the sender's handle, the story's title and source, the note, one line about NewsGeister, an accept link and an opt-out button. No reminders.
- **Opt-out**: the button opens `/opt-out/{code}`, which only asks; the button there (a POST) opts out. Every email has `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` (RFC 8058), which mail clients POST to the same URL. The code carries the address HMAC with a signature under a key derived from `EMAIL_HMAC_KEY` (HKDF, label "opt-out"), so no token is stored. The URL therefore carries a pseudonymous hash of the address: stable for that address, meaningless without the key.
- **Accepting**: signing up from the link makes both friends at once and puts the recommendation in the new inbox; the account and the use of the invite are one transaction. Signing up separately with the same address, once verified, delivers open invites as to an account (above): never a friendship. `INVITES_OPEN_REGISTRATION=true` (the default) lets invited people sign up while `REGISTRATION_OPEN=false`; then a link someone used first refuses the next sign-up with "This invite was already used".
- **Copy a link** (Friends → "Invite a friend"): a single-use link valid 30 days, at most 20 open at once; it is shown once (only its hash is stored). Single use holds under concurrent sign-ups.
- **Limits**: 10 addresses per sender in any 24 hours (`EMAIL_INVITES_PER_DAY`, counted per submitted address, whatever became of it). Per address, for every kind of delivery (email or in-app): one per sender ever, and three in 30 days from anyone, by the address HMAC (`invite_sends`). Expired invites and limit uses older than 24 hours are deleted by the daily purge (`privacy:prune`, 03:17, `docs/how-to/accounts.md`).
- **Queue**: invites must go through a real queue. `QUEUE_CONNECTION=sync` would run the delivery inside the sender's request, so its timing would tell whether an address has an account; production refuses to start with it.

### EMAIL_HMAC_KEY

Required in production and must differ from `APP_KEY` (the app refuses to start otherwise). Generate it once with `openssl rand -base64 32` and **never rotate it**: the opt-out list and open invites are kept under it, so a new key would let opted-out addresses be invited again. Outside production an empty key falls back to one derived from `APP_KEY`.

### In development

Invite emails go to Mailpit (http://127.0.0.1:8125, `docs/how-to/mail.md`), where their headers (`List-Unsubscribe`, `List-Unsubscribe-Post`) show. With `MAIL_MAILER=log` the worker's log has them, with the recipient: the one place a plain address appears, and only in development.

## Limits

"A day" is any 24 hours, rolling, enforced exactly: each use is a `limit_uses` row, counted and written under a per-person advisory lock in the transaction that writes what it limits, so concurrent requests can't both slip in, and deleting a comment or taking back a request gives no use back. The per-minute throttles are route middleware as before.

| What | Limit |
|---|---|
| Friend requests | 30 a day (`FRIEND_REQUESTS_PER_DAY`), every request that may go (dropped ones too), 20 a minute |
| Handle search | 60 a minute |
| Recommendations | 50 a day (`RECOMMENDATIONS_PER_DAY`), 10 sends a minute |
| Email invites | 10 addresses a day (`EMAIL_INVITES_PER_DAY`), per address as above |
| Comments | 10 a minute, 200 a day (`COMMENTS_PER_DAY`) |
| Reports | 5 a minute, 50 a day per person or address (rate limiter); 10 a minute per client |
| Public pages | 120 a minute per client |

## Reports

"Report" on a note or comment (also signed out, with a reason: spam, harassment, illegal, other). Admins see them at `/admin/reports` and can **hide** the text (it then reads "Removed by NewsGeister") or **dismiss** the report. A report keeps a copy of the reported text and its author, and stays when the comment or recommendation is deleted; the admin page then says so and offers Dismiss only. Since phase 8a a report is a notice under the DSA (the full form at `/reports/new`, also for any page), with confirmations, a statement of reasons to the author and an objection per party and decision: `docs/how-to/moderation.md`.
