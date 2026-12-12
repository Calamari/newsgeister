# Design changes required by the privacy model

The mock-ups in [`designs/`](../designs/) were drawn for an earlier model where free accounts had a public feed. The current model (ADR 0006, architecture §8) is:

- Reading behaviour (sources, reads, likes, votes, rules, stats) is private for everyone.
- Only recommendations are public, on `/@handle/recommends`. Free: every recommendation is public. Paid: public or recipients-only, chosen per recommendation.
- The unique `@handle` is the only name other users see. No separate display name, never an email.
- Friends never influence ranking. Friends' recommendations live in their own section; the combined feed of all friends' recommendations is paid.
- Comments exist only on recommendations, visible to the recommender's friends (recipients only for a non-public recommendation).
- Catalogue and source cards show anonymous counts only, never handles.

Treat the list below as things to consider while implementing, not a finished spec.

## All screens

- Header chip **"Public feed"** next to `@georg` → replace with a link to the user's public page ("My recommendations").
- Sidebar link **"Go private, no ads"** → reword for the new paid value, e.g. "Go ad-free" / "Upgrade".
- Any `@handle` shown next to reading activity (read, liked, reads this source) must go. Handles appear only as recommender, recipient, commenter or friend.

## Stream (`stream.png`)

- "Why?" reasons that mention friends ("two friends read this source", "Shared by @jonas") → remove; reasons come only from the user's own topics, votes, sources and rules.
- Tile actions: the comment icon has no target now (comments live on recommendations) → replace with **Recommend**. The recommend dialog:
  - free: pick friends and/or an email address, optional note, with a clear line "Recommendations are public on your page".
  - paid: same, plus a "public / only these people" toggle (default from Settings).
- Optional: a slim "Your friends recommend" strip or link into the Friends section, visually separate from the ranked stream.

## Sources (`sources.png`)

- Column **"Friends reading"** → remove (optionally replace with an anonymous "readers" count: "a few", "12", …).
- Tab **"From friends · 2"** → remove, or replace with "From recommendations": sources of items friends recommended to you (no handle-to-source mapping beyond what the recommendation itself shows).
- Section **"Your friends read these, you don't yet"** with "Read by @mara and @lea" → replace with "Popular in the catalogue" using anonymous counts.

## Add a source (`add-a-source.png`)

- Catalogue entries "Read by @jonas", "No friends yet" → anonymous counts ("read by 40 people", "a few readers", "new").
- Step 3 checkbox **"Show this source on my public feed"** → remove.

## Friends (`friends.png`)

- Friend cards: "9 sources · 3 in common", "Reading most: …" → replace with recommendation info ("14 recommendations", latest one); button "See @mara's feed" → "See @mara's recommendations" (their public page; recipients-only items appear only if sent to you).
- **"Recommended to you"** → keep; this is the inbox of recommendations sent directly to you (free and paid). Comments as drawn are fine, visible to all friends of the recommender.
- **"What friends read today"** (liked / read / commented) → replace with the combined "What your friends recommend" feed. Paid only; free users see an upgrade teaser and can still open each friend's page.
- **"Sources they read, you don't"** → remove.
- Footer "Friends see your reads and likes too, because your feed is public. Change in Settings" → remove.
- **"Invite a friend"** → recommendation-based invite: pick an article (or none), enter an email or copy a link. Pending invites and friend requests need a visible place (inbox / requests list).
- **"Find a handle"** → searches handles only; results show handle and public recommendations, nothing else.

## Stats (`stats.png`)

- No change needed: it is private by nature. Make sure no friend data appears here.

## Agent (`agent.png`)

- No change needed. "Why was it shown?" must not mention friends.

## Settings (`settings.png`)

- Profile: **merge "Handle" and "Display name"** into one field, "Handle (your public name, unique)". Show availability while typing. Label the email field "Never shown to other people".
- **"Who can see your feed"** (Public / Private) → replace with **"Recommendations"**: free shows "Your recommendations are public on @georg/recommends" (read-only); paid shows a default "Public / Only the people I send them to".
- Checkboxes **"Show friends which stories I liked"** and **"Let friends add sources from my list"** → remove.
- Plan box: "You are on Free: public feed, with ads later on" and "Private adds a hidden feed…" → rewrite for: free = ads later, recommendations always public; paid = no ads, recipients-only recommendations, combined friends' feed, presentation styles, Morning PDF. Button "Go private · price" → "Upgrade · price".
- New: email preferences for invites/recommendation notifications, and a blocked-users list.

## Mosaic blocks of fewer than seven stories (follow-up, 2026-12-12)

Not a privacy change: a layout gap. The design system's Mosaic places seven tiles on fixed slots; a block with fewer stories (the stream's last page, Saved, a page whose item went away) leaves those slots empty, which shows as holes of up to a third of the grid. `StreamMosaic` (`resources/js/components/StreamTile.tsx`, `mosaicSlots`) keeps the design system's layouts for seven and uses its own arrangements of the same tile sizes for one to six, filling whole rows one row at a time, best story first. The second layout (`layout` 1) puts the feature on the right, as its block of seven does: only its first row is mirrored, so the rows below read left to right in rank order. In the grid a tile's cover grows to the height of its row, and a tile without a cover centres its text, so no tile has a large blank inside (`resources/css/components.css`). The design system's files are unchanged. Proposed addition to `components/Mosaic/README.md`, for the design system's owner:

> - A block of fewer than seven stories must not use the seven-story slots, which leave holes. Fill whole rows instead, one row at a time: one story as a full-width feature; two as feature (4 columns) and tall (2); then rows of side (4) and small (2), or of three smalls. Don't let a feature span two rows beside shorter tiles: it is left with blank space. Keep the tiles in match order, the best story in the biggest tile.
> - A tile in the grid is as high as its row: let its cover take the height its text doesn't.
