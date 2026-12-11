package store

import (
	"context"
	"time"
)

// Daily limits (limit_uses.kind).
const (
	LimitEmailInvites    = "email_invites"
	LimitFriendRequests  = "friend_requests"
	LimitRecommendations = "recommendations"
	LimitComments        = "comments"
)

// LimitWindow is the "day" of the daily limits: the last 24 hours, rolling.
const LimitWindow = 24 * time.Hour

// UseLimit records n uses of the person's daily limit of kind if they fit:
// under a lock per person, it counts their uses in the last LimitWindow and
// adds n rows when used+n stays within limit. left is what remains after
// (or, when they don't fit, what remained). Call it in the transaction that
// writes what it limits, so a failed write gives the uses back and two
// requests at once can't both fit.
func (s *Store) UseLimit(ctx context.Context, userID int64, kind string, n, limit int) (left int, ok bool, err error) {
	if err := s.Lock(ctx, "limits", userID); err != nil {
		return 0, false, err
	}
	now := s.now(ctx)
	var used int
	if err := s.db(ctx).QueryRowContext(ctx, `
		select count(*) from limit_uses where user_id = $1 and kind = $2 and created_at > $3`,
		userID, kind, now.Add(-LimitWindow)).Scan(&used); err != nil {
		return 0, false, err
	}
	if used+n > limit {
		return max(limit-used, 0), false, nil
	}
	if n > 0 {
		if _, err := s.exec(ctx, `
			insert into limit_uses (user_id, kind, created_at) select $1, $2, $3 from generate_series(1, $4::int)`,
			userID, kind, now, n); err != nil {
			return 0, false, err
		}
	}

	return limit - used - n, true, nil
}

// PruneLimitUses deletes the uses that no longer count.
func (s *Store) PruneLimitUses(ctx context.Context, now time.Time) (int64, error) {
	return s.exec(ctx, `delete from limit_uses where created_at <= $1`, now.Add(-LimitWindow).UTC())
}
