package agent

import (
	"context"
	"errors"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	llm "app/internal/ai/agent"
	"app/internal/ingest"
	"app/internal/rules"
	"app/internal/store"
	"app/jobs"
	"app/models"
	"app/services"
	"app/stream"
)

// ErrNotFound is returned for a message or proposal that isn't the
// person's.
var ErrNotFound = errors.New("not found")

// ErrNeedsConfirmation is returned for a proposal that needs the person to
// confirm it first.
var ErrNeedsConfirmation = errors.New("needs confirmation")

// Apply applies proposal index of the person's message. The proposal is
// checked again: the person's sources, labels and rules may have changed
// since it was made. Applying twice does nothing the second time, also when
// both arrive at once: the person's rule changes take turns (the cap on
// rules), and the message stays locked until the proposal is saved.
func Apply(ctx context.Context, user *models.User, messageID int64, index int, confirmed bool) error {
	svc := services.From(ctx)

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := svc.Store.Lock(ctx, "rules", user.ID); err != nil {
			return err
		}
		message, _, found, err := svc.Store.Message(ctx, user.ID, messageID)
		if err != nil {
			return err
		}
		if !found || index < 0 || index >= len(message.Proposals) {
			return ErrNotFound
		}
		p := &message.Proposals[index]
		if p.Applied {
			return nil
		}
		if p.Confirm != "" && !confirmed {
			return ErrNeedsConfirmation
		}

		switch p.Kind {
		case llm.KindRule:
			r, err := rules.Parse(p.Rule)
			if err != nil {
				return err
			}
			if len(p.NewLabels) > 0 {
				// New labels count against limits for everyone.
				if err := svc.Store.Lock(ctx, "labels", 0); err != nil {
					return err
				}
			}
			b, err := load(ctx, user)
			if err != nil {
				return err
			}
			r, labels, err := check(ctx, user, b, r, p.NewLabels)
			if err != nil {
				return err
			}
			if p.RuleID, err = createRule(ctx, user, r, labels); err != nil {
				return err
			}
		case llm.KindJustThisOne:
			if err := dislike(ctx, user, p.ItemID); err != nil {
				return err
			}
		case llm.KindStrongOnly:
			found, err := svc.Store.SetSubscriptionMode(ctx, user.ID, p.SourceID, store.ModeStrongOnly)
			if err != nil {
				return err
			}
			if !found {
				return rules.Problems{"You no longer follow this source."}
			}
		case llm.KindUnsubscribe:
			err := svc.Store.Unsubscribe(ctx, user.ID, p.SourceID)
			if errors.Is(err, ingest.ErrNotFound) {
				return rules.Problems{"You no longer follow this source."}
			}
			if err != nil {
				return err
			}
		default:
			return ErrNotFound
		}
		p.Applied = true
		if err := svc.Store.SaveProposals(ctx, message.ID, message.Proposals); err != nil {
			return err
		}

		return stream.Forget(ctx, user.ID)
	})
}

// dislike votes the story down, as the tile's dislike does.
func dislike(ctx context.Context, user *models.User, itemID int64) error {
	st := services.From(ctx).Store
	visible, err := st.ItemVisible(ctx, user.ID, itemID)
	if err != nil {
		return err
	}
	if !visible {
		return ErrNotFound
	}
	if err := st.SetVote(ctx, user.ID, itemID, -1); err != nil {
		return err
	}
	err = st.RecordEvents(ctx, []store.Event{{
		UserID: user.ID, ItemID: itemID, Kind: store.EventVote, At: date.Now(ctx), Meta: map[string]any{"value": -1},
	}})
	if err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, jobs.UpdateTaste{UserID: user.ID})

	return err
}
