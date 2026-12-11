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

`users.plan` is `free` or `paid`; the app reads it only through `User.CurrentPlan()`, so billing can replace it later.

```shell
go run . users:plan lea paid
go run . users:plan @lea free
```

Free: every recommendation is public on `/@handle/recommends`, also one sent to friends; the dialog says so. Paid: "Public" or "Only these people" per recommendation, the default set in Settings → Recommendations; plus the combined feed of everything friends recommend. A downgrade keeps the audience of earlier recommendations.

## Friends

- A request goes by handle (Friends → "Add a friend": search by handle prefix, at least 2 characters, at most 20 results; blocked people don't show up). A request to someone who already asked you makes you friends at once.
- Decline is silent: the sender keeps seeing "Requested". Cancel and unfriend are on the Friends page. There is no friend limit.
- Block (from a friend tile or someone's recommendations page) hides both people from each other everywhere: requests, search, recommendations, comments, public pages (they get a 404). The blocked list is in Settings → Blocked people, with Unblock.
- After an unfriend, recommendations already in the inbox stay; their comments go away, and new comments need friendship again.

## Recommendations

- The Recommend dialog opens from a stream tile, from Saved and from the Agent page's story. Pick friends, add up to 5 email addresses (invites, below) and a note of at most 500 characters.
- Recipients find it in Friends → "Recommended to you". The Friends link in the header shows the unread count; the inbox is marked read when the page shows it.
- `/@handle/recommends`: public recommendations, 20 a page, `noindex`. Signed out: title, source, date, the original link, the note and the signal bars, never the summary or excerpt. Signed-in friends also see the summary and comments.
- A recommendation writes an `events` row of kind `recommend` for the sender's own stats. Ranking and "Why?" never read friends or recommendations.

## Comments

Plain text, at most 1,000 characters; links are clickable with `rel="ugc nofollow noopener"`. Who may read and write follows architecture §8.2: the recommender's friends on a public recommendation, the recipients on a recipients-only one, nobody on the signed-out page. You can delete your own comments and any comment on your own recommendation. Comments across a block are hidden both ways.

## Invites by email

Recommending to an email address (or Friends → "Invite a friend", with or without a saved story) queues one `social.invite` job per address on the `mail` queue. The worker decides, and the sender always sees the same "sent" answer:

| The address… | What happens |
|---|---|
| opted out | nothing |
| belongs to a verified account | a friend request (unless already friends) and the recommendation in their inbox; no email; nothing across a block |
| is new, within the limits | an invite (30 days) and one email |
| is over a limit | nothing |

- **What is stored**: only `HMAC-SHA256(EMAIL_HMAC_KEY, lowercased trimmed address)`, in `invites`, `invite_sends`, `email_suppressions` and `users.email_hmac`. The job carries the address encrypted with `APP_KEY` and decrypts it only in memory; a failing provider error is logged with the address replaced. An invite email can't be re-sent, since the address is gone.
- **The email** is in German or English, by the sender's summary language: the sender's handle, the story's title and source, the note, one line about NewsGeister, an accept link and an opt-out button. No reminders.
- **Opt-out**: the button opens `/opt-out/{code}`, which only asks; the button there (a POST) opts out. Every email has `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` (RFC 8058), which mail clients POST to the same URL. The code carries the address HMAC with a signature, so no token is stored.
- **Accepting**: signing up from the link makes both friends at once and puts the recommendation in the new inbox. Signing up separately with the same address, once verified, turns open invites into friend requests with their recommendations. `INVITES_OPEN_REGISTRATION=true` (the default) lets invited people sign up while `REGISTRATION_OPEN=false`.
- **Copy a link** (Friends → "Invite a friend"): a single-use link valid 30 days, at most 20 open at once; it is shown once (only its hash is stored).
- **Limits**: 10 addresses a day per sender (`EMAIL_INVITES_PER_DAY`, counted per submitted address, whatever became of it); one invite per sender and address ever; three per address in 30 days from anyone. Expired invites are deleted daily at 04:53 (`social.prune-invites`).

### EMAIL_HMAC_KEY

Required in production and must differ from `APP_KEY` (the app refuses to start otherwise). Generate it once with `openssl rand -base64 32` and **never rotate it**: the opt-out list and open invites are kept under it, so a new key would let opted-out addresses be invited again. Outside production an empty key falls back to one derived from `APP_KEY`.

### In development

`MAIL_MAILER=log` writes invite emails, with their headers and recipient, to the worker's log. That's the one place a plain address appears, and only in development; production sends through Resend.

## Limits

| What | Limit |
|---|---|
| Friend requests | 30 a day (`FRIEND_REQUESTS_PER_DAY`) |
| Handle search | 60 a minute |
| Recommendations | 50 a day (`RECOMMENDATIONS_PER_DAY`), 10 sends a minute |
| Email invites | 10 addresses a day (`EMAIL_INVITES_PER_DAY`), per address as above |
| Comments | 10 a minute, 200 a day |
| Reports | 5 a minute, 50 a day per person or address; 10 a minute per client |
| Public pages | 120 a minute per client |

## Reports

"Report" on a note or comment (also signed out, with a reason: spam, harassment, illegal, other). Admins see them at `/admin/reports` and can **hide** the text (it then reads "Removed by NewsGeister") or **dismiss** the report.
