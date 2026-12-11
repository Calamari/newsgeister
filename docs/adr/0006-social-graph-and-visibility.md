# ADR 0006: Private reading, public recommendations, mutual friends

Status: accepted · 2026-12-10 (revised the same day: reading is private for everyone; free plan recommendations always public, paid can choose)

## Decision
- **Reading behaviour is private for all plans**: sources, reads, likes, votes, rules and stats are visible only to the user.
- **Only explicit recommendations are public**, on `/@handle/recommends`. Free plan: every recommendation is public, also when sent to a specific friend. Paid plan: the user chooses per recommendation between public and recipients-only.
- **Pseudonyms only**: the unique `@handle` is the only name shown to others (no separate display name), never the email. The system never reveals whether an email address has an account.
- **No handles on source cards or the catalogue**, not even for friends. Only anonymous counts, with small counts bucketed ("a few readers").
- **Friends don't influence ranking.** They appear in a separate "what your friends recommend" section. The combined feed of all friends' recommendations is a paid feature.
- **Comments on a recommendation** are visible to, and can be written by, all friends of the recommender (recipients only for a non-public one); never to strangers on the public page.
- **Mutual friendship** on directed edges: `connections(from_user_id, to_user_id, kind, status, …)`; friends = both edges `accepted`. A later one-way `follow` is a new `kind`. `blocked` hides a user everywhere.
- **Invites by recommendation**: recommending to an email address creates an invite token. Signing up via the link makes both friends at once; signing up independently with the same verified email turns pending invites into friend requests. Invite emails are sent from our server with a one-click opt-out in every email. Recipient addresses are never stored in plain text, only as a keyed hash (HMAC with a server secret) used for matching and the opt-out list. Invites expire and are deleted.
- **No friend limit**; abuse is limited by rate (requests and invites per day).
- Every cross-user read goes through `internal/policy`.

## Consequences
+ Much smaller privacy surface: no special-category data (reading habits) is ever public, which simplifies GDPR consent.
+ Ranking stays purely personal and explainable.
− The free/paid split can no longer be "public vs. private"; paid value moves to the friends feed, no ads and extras.
− Server-sent invite emails are an accepted legal risk in Germany (unsolicited advertising case law); mitigated by personal content only, rate limits and opt-out (architecture §13).
− An invite email can't be re-sent, because the plain address isn't kept.
− Mock-ups showing "Friends reading", "Public feed" and "Go private" need a redesign.

## Notes from building it (phase 5, 2026-12-11)
- To give the sender the same answer and the same work whatever an address is, every address becomes a queued job; the decision (opted out, account, new, over a limit) happens in the worker. The job carries the address encrypted with `APP_KEY`, so the queue table holds no plain address; it is decrypted only in memory for the send.
- The address HMAC uses `EMAIL_HMAC_KEY`, a key of its own, so rotating `APP_KEY` never makes the opt-out list unreadable. It must never be rotated.
- A friend request that an email invite turned into is hidden from its sender, since it would reveal that the address has an account.
- After the review: an email invite never makes friends or answers a request. To an account with nothing between the two it adds a request hidden from the sender (`hidden_from_sender`); otherwise it delivers to the inbox only, or nothing when the account declined or blocked the sender. Deliveries to accounts count against the same per-address limits as emails, so the inbox can't be used to get past them.
- Daily limits are a rolling 24 hours in a ledger of their own (`limit_uses`), counted and written under a per-person advisory lock in the transaction that writes what they limit. A ledger rather than counting the limited rows, because those can be deleted (a comment, a request taken back) and deleting must not give a use back, and because email addresses count when submitted, before the worker decides anything.
- Across a block the public page shows as signed out instead of a 404, which would tell the blocked person about the block.
