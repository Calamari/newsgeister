package social

import (
	"context"
	"fmt"

	"app/services"
)

// UseLimit takes n uses of the person's daily limit of kind (store.Limit*)
// in the transaction ctx holds, or answers with an error on field when they
// don't fit. The day is the last 24 hours, rolling; see store.UseLimit.
//
// what names the things counted ("emails", "friend requests") in the
// message.
func UseLimit(ctx context.Context, userID int64, kind string, n, limit int, field, what string) error {
	if n == 0 {
		return nil
	}
	left, ok, err := services.From(ctx).Store.UseLimit(ctx, userID, kind, n, limit)
	switch {
	case err != nil:
		return err
	case ok:
		return nil
	case left > 0:
		return invalid(field, fmt.Sprintf("You can send %d more %s for now: at most %d in 24 hours.", left, what, limit))
	default:
		return invalid(field, fmt.Sprintf("That's the most %s for 24 hours (%d). Try again later.", what, limit))
	}
}
