package social

import (
	"context"
	"errors"

	"go.laravel.com/db"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/services"
)

// ErrUnblockFirst refuses a friend request to someone the sender blocked.
var ErrUnblockFirst = errors.New("You blocked this person. Unblock them in Settings first.")

// ErrNoSuchHandle is a handle without a (verified) account.
var ErrNoSuchHandle = errors.New("There is no one with this handle.")

// Target finds the account with the handle and the viewer's relation to it.
func Target(ctx context.Context, viewer int64, handle string) (policy.Relation, bool, error) {
	st := services.From(ctx).Store
	id, ok, err := st.UserIDByHandle(ctx, domain.NormalizeHandle(handle))
	if err != nil || !ok {
		return policy.Relation{}, false, err
	}
	rel, err := st.Relation(ctx, viewer, id)

	return rel, err == nil, err
}

// RequestFriend sends a friend request from one person to another as the
// policy decides: refused, dropped (stored as declined, which the sender
// can't tell from waiting), sent, or not needed.
func RequestFriend(ctx context.Context, from, to int64) (store.Request, error) {
	st := services.From(ctx).Store
	var result store.Request
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.LockPair(ctx, from, to); err != nil {
			return err
		}
		rel, err := st.Relation(ctx, from, to)
		if err != nil {
			return err
		}
		outcome := Allowed(ctx, policy.FriendRequest(rel))
		if outcome == policy.RequestRefused {
			if rel.Blocking {
				return ErrUnblockFirst
			}
			return ErrNoSuchHandle
		}
		result, err = st.RequestFriend(ctx, from, to, outcome, false)

		return err
	})

	return result, err
}

// Allowed records that the policy was asked, as Allow does, for decisions
// that aren't yes or no.
func Allowed[T any](ctx context.Context, decision T) T {
	Allow(ctx, true)

	return decision
}

// Locked runs fn in a transaction that holds the lock on the pair's
// connections.
func Locked(ctx context.Context, a, b int64, fn func(ctx context.Context, st *store.Store) error) error {
	st := services.From(ctx).Store

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.LockPair(ctx, a, b); err != nil {
			return err
		}

		return fn(ctx, st)
	})
}
