# ADR 0006: Mutual friendship on directed edges; central visibility policy

Status: accepted · 2026-12-10

## Decision
- Table `connections(from_user_id, to_user_id, kind, status, created_at, accepted_at)`.
- Friendship is mutual: A→B `pending`; on accept both A→B and B→A become `accepted` in one transaction. `kind = 'friend'` for now; a one-way `follow` can be added later without migrating data.
- `blocked` hides a user everywhere (search, "Read by", comments, recommendations).
- Every cross-user read goes through `internal/policy` (wired into Laravel Go policies). No query exposes another user's sources, reads, likes or comments without it, including counts and "Read by @x".
- Public visibility on the free plan requires explicit, informed consent at signup (reading behaviour can reveal special-category data under GDPR).

## Consequences
+ Follow can be added later cheaply.
+ One place to audit privacy.
− Exact visibility matrix for private-plan users toward friends is still open.
