# Phase 5 – Social (spec)

**Goal:** friends, recommendations and invites, with the privacy model enforced by tests. Friends never influence ranking; reading behaviour stays private; the only public thing is a person's recommendations.

**Read first:**
- `AGENTS.md`, `docs/architecture.md` §1, §8 (all of it), §9, and ADR 0006.
- `docs/planning/design-changes.md` (All screens, Stream, Sources, Friends, Settings) and the mock-up `docs/designs/friends.png`. The mock-up predates the privacy model; design-changes.md wins where they differ.
- The design system README and the READMEs of `FriendCard`, `Comment`, `Avatar`, `Composer`, `Chip`, `StatusBadge`, `TextField`, `Checkbox`, `SegmentedControl` and `PageHeader`.
- The phase 3 and 4 result files, including the coordinator decisions and follow-ups. Phase 3 has the account rules: nothing reveals whether an email has an account; handles are unique and are the only name shown.
- The Laravel Go skills (policies, mail, notifications, rate limiting, queues).

## Scope

### 1. Policy first (`internal/policy`, framework-free)
- Write the tests **before** the code. One table-driven test per row of architecture §8.2, each with the viewer as anonymous, stranger, friend, recipient, the owner, blocked and blocking:
  - public recommendations (`/@handle/recommends`);
  - recommendations sent to a friend, free plan (always public);
  - recommendations sent to a friend, paid, recipients-only;
  - comments on public and on recipients-only recommendations (read and write);
  - sources, reads, likes, votes, rules and stats (owner only);
  - the combined friends' feed (owner, paid only).
- Add the rows the table implies:
  - An item reached through a recommendation can be opened by whoever may see that recommendation, even without a subscription to its source. This extends the phase 3 item access check; nothing else about the item is opened up.
  - A blocked user is hidden everywhere from the person who blocked them, and the other way round: requests, search, recommendations, comments, public page (for signed-in viewers).
  - After unfriending, the old friend keeps the recommendations already in their inbox, but no longer sees comments on public recommendations, and can no longer write any.
- Inputs are plain values (viewer id, owner id, friendship and block state, plan, public flag, recipient set); no database access in the package. The web layer loads the facts and asks the policy.
- Every cross-user read in handlers and stores goes through it. Add a test that lists the social routes and fails when one has no policy check (as for the agent tools in phase 4).

### 2. Friends
- **Data:** `connections(from_user_id, to_user_id, kind, status, created_at, updated_at)` as in §8.3. Friends = both directed edges `accepted`. `kind` is `friend` now; `follow` comes later without a migration. Blocking is its own status (`blocked`) on the blocker's edge.
- **Requests:** send by handle; accept, decline, cancel; unfriend. Sending a request to someone who already requested you makes you friends. Declining is silent: the sender only ever sees "requested".
- **Block:** removes the friendship and pending requests, hides both people from each other (search, requests, recommendations, comments). The blocked person is not told; their new requests and recommendations are dropped silently. A blocked-users list in Settings with "Unblock".
- **Handle search:** prefix and case-insensitive on `handle` only, at least 2 characters, at most 20 results; leaves out people who blocked you or whom you blocked. Results show the handle and the count of public recommendations, nothing else.
- **Limits:** no friend limit. At most 30 friend requests a day per person, and a throttle on search.

### 3. Recommendations
- **Data:** `recommendations(id, from_user_id, item_id, note, public, created_at)` and `recommendation_recipients(recommendation_id, user_id | invite_token)` as in §9. Indexes for the read paths: `(from_user_id, created_at)`, recipients by `(user_id, created_at)`.
- **Recommend dialog** from a stream tile (the tile's comment action becomes **Recommend**, per design-changes), from Saved, and from the Agent's story tile:
  - pick friends (multi-select by handle) and/or up to 5 email addresses, optional note (max 500 characters, plain text);
  - free plan: a clear line "Recommendations are public on your page" before sending; `public` is always true;
  - paid plan: a "Public / Only these people" toggle, default from Settings;
  - recommending without any recipient is allowed: it only goes on the public page (free) or is refused as pointless (paid, recipients-only).
- **Inbox ("Recommended to you"):** recommendations sent to you, newest first, with sender handle, the story tile, the note and comments. An unread count on the Friends nav item. Opening marks it read.
- **Public page `/@handle/recommends`:** works signed out. Shows public recommendations only: title, source name, date, link to the original, the note and the signal bars. No full text, no excerpt, no summary on the public page (the summary is our generated text about someone else's article; we keep the public surface minimal until the legal look in phase 8). Signed-in friends see the summary and comments. Paginated. `noindex` for now.
- **Combined friends' feed (paid):** recommendations from all friends that the viewer may see, newest first, built at read time as in §8.3. Free users see an upgrade teaser and links to each friend's page.
- **Friends never influence ranking.** Recommending writes an `events` row of kind `recommend` (add it to the check constraint) for the sender's own stats only. A test seeds friends and recommendations and checks that the stream ranking and its "Why?" lines are byte-for-byte the same with and without them.
- **Limits:** 50 recommendations a day per person; throttle on sending.

### 4. Comments
- On recommendations only (§8.2): public recommendation → the recommender and all their current friends read and write; recipients-only → the recommender and the recipients who are still friends.
- Plain text, max 1,000 characters; links shown as links with `rel="ugc nofollow noopener"`; no markdown, no HTML.
- Delete your own comment; the recommender can delete any comment on their recommendation. No editing in this phase.
- A commenter's handle is visible to the recommender's other friends (§8.2). Comments by someone you blocked, or who blocked you, are hidden from you.
- Throttle comments (e.g. 10 a minute, 200 a day).

### 5. Invites by email (§8.4)
- **Flow** exactly as §8.4. The plain address lives only in memory for the send; store `email_hmac = HMAC-SHA256(key, normalized_email)` with lower-cased, trimmed addresses (no provider-specific tricks such as removing dots).
- **Key:** a separate `EMAIL_HMAC_KEY` (required in production, a derived dev default otherwise). It must not be `APP_KEY`, so rotating `APP_KEY` doesn't lose the opt-out list. Document rotation: a new key makes old opt-outs unreadable, so don't rotate it.
- **Matching:**
  - the email belongs to an account (match on the HMAC of verified emails, computed on the fly or stored as a column; the builder decides and records why) → in-app friend request (unless already friends) and the recommendation in their inbox; no email is sent;
  - otherwise → the email is sent and an invite stored;
  - opted out or blocked → nothing happens;
  - the sender sees "sent" in every case. A test checks the response and the timing don't differ in a way a person can use (no extra queries or sends visible to the sender; send the email from a queued job on `mail`).
- **Signup via the link** → friends at once, recommendation in the inbox. **Signup with the same verified email** → pending invites for it become friend requests plus inbox items.
- **Invite links without email:** "Copy a link" makes a single-use link (30 days) that makes the two of you friends on signup. At most 20 open links per person.
- **Closed registration:** an invite link (by email or copied) lets the person sign up even when `REGISTRATION_OPEN=false`. Make this a config flag, `INVITES_OPEN_REGISTRATION`, default true.
- **Email content:** personal only: the sender's `@handle`, the article title and source, the note, one short line about NewsGeister, the accept link, and the opt-out button. German and English, by the sender's summary language setting (fallback English). No reminders.
- **Opt-out:** a one-click link in every email (GET shows a page with a button, POST does it, so link scanners don't opt people out), plus `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` (RFC 8058). The HMAC goes to `email_suppressions`. Account mail (verification, reset) is not affected. If the Laravel Go mailer can't set these headers, add a thin adapter and record it.
- **Limits:** 10 email invites a day per sender; at most 1 invite per address per sender, ever; at most 3 invites per address in 30 days from anyone (by HMAC).
- **Cleanup:** expired invites (30 days) are deleted by the scheduler.

### 6. Reports (moderation minimum)
- Public pages carry user text (notes, comments). Add a "Report" action on notes and comments that anyone signed in can use (rate-limited), and on the public page for signed-out visitors (with a short reason, no email asked).
- `/admin/reports`: list, hide the note or comment (the recommendation stays), dismiss. Hidden text shows "Removed by NewsGeister". This is the minimum notice-and-action path; phase 8 checks it against the legal requirements.

### 7. Screens
- **Friends page** per design-changes.md "Friends": friend cards (recommendation count and latest), "Recommended to you" with comments, "What your friends recommend" (paid) or the teaser, requests (incoming and sent), "Invite a friend" (article optional, email or copy a link), and "Find a handle". Use `FriendCard`, `Comment`, `Avatar` and the rest of the design system; new components in the same style, added to `/dev/components`.
- **Public page** `/@handle/recommends` with the app's look, usable signed out.
- **Stream tile:** Recommend action; no friend-based "Why?" reasons anywhere.
- **Header:** the "My recommendations" link to the person's public page (design-changes "All screens").
- **Settings:** "Recommendations" section (free: read-only "Your recommendations are public on @handle/recommends"; paid: the default toggle), and the blocked-users list.
- **Sources and Add a source:** confirm that no handle appears next to reading activity; catalogue counts stay anonymous ("a few readers" below 5).

### 8. Plans until phase 6
- `users.plan` already exists (`free` default). Phase 5 only reads it through one function (e.g. `domain.Plan.IsPaid`). Add a command `laravel users:plan {handle} {free|paid}` for testing; phase 6 replaces it with billing.

### 9. Dev and test data
- `make seed-social`: a few test users (e.g. `@mara`, `@jonas`, `@lea`, one paid), friendships, pending requests, recommendations with comments, a blocked user, and one pending invite. Passwords documented in `docs/how-to/social.md`. Never runs in production.

## Tests
- Policy: every row and viewer kind (§1), written first.
- Feature tests for each flow: request/accept/decline/cancel/unfriend/block/unblock; recommend to friends, to email, to an existing account's email, to an opted-out address; signup via link and via matching email; copied links; closed registration; comment permissions; reports; plan gating.
- Enumeration: the invite endpoint gives the same answer for an unknown address, an existing account, an opted-out address and a blocked person.
- No plain recipient address in the database, the logs, `ai_calls` or queue payloads after a send (grep the tables and the job payload in a test).
- `List-Unsubscribe` headers present; the GET opt-out page does nothing by itself.
- Ranking unaffected by friends and recommendations (§3).
- The route coverage test for policy checks (§1).
- Tests don't hit the internet; mail goes to a fake.

## Benchmarks
On realistic data: 10k users, 1,000 friends for the benchmark user, 200k recommendations, 500k comments.
- Combined friends' feed: p95 < 100 ms.
- Inbox: p95 < 100 ms.
- Public page: p95 < 80 ms (signed out).
- Handle search: p95 < 50 ms.
- `GET /stream` unchanged from phase 4 (no regression from the Recommend action or policy checks).

## Docs
- `docs/how-to/social.md`: friends, recommendations, invites, opt-outs, reports, test users, `users:plan`.
- `.env.example`: `EMAIL_HMAC_KEY`, `INVITES_OPEN_REGISTRATION`, limits if configurable.
- `docs/troubleshooting.md`: invites not arriving (log mailer, opt-out, limits).
- Update architecture §8 / §9 where the build differs, and ADR 0006 if a decision changes it.

## Done when
- You and a few test users (from `make seed-social` or real sign-ups) can befriend, recommend, comment, invite by email and opt out.
- The policy tests cover every visibility case, and the route coverage test passes.
- Screenshots of the Friends page, the public page (signed out and as a friend), the Recommend dialog (free and paid) and the invite email in `docs/planning/results/phase-05/`.
- `docs/planning/results/phase-05-social.md` lists what was built, decisions, what to look at and what to test.

## Carried over from phase 4
- No real model has run yet; nothing in this phase needs one.
- Keep the agent and stats free of friend data (design-changes "Stats", "Agent").
- The 0-rule stream GC tail and `GOGC` stay with phase 8.
