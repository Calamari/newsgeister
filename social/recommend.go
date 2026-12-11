package social

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/models"
	"app/services"
)

// Recommendation is what the recommend dialog sends.
type Recommendation struct {
	// ItemID is the story; 0 for a plain invite by email.
	ItemID int64
	// Friends are handles of friends to send it to.
	Friends []string
	// Emails are addresses to send it to (at most domain.MaxEmailRecipients).
	Emails []string
	Note   string
	// Public is the paid plan's choice; free recommendations are public.
	Public bool
}

// Recommended is what became of a recommendation, as far as the sender may
// know: the id, and whether it is public.
type Recommended struct {
	ID     int64
	Public bool
}

// ErrNotFound answers as a 404: the thing doesn't exist, or the person may
// not see it, which reads the same.
var ErrNotFound = errors.New("not found")

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}

// CleanEmails checks and dedupes the addresses (normalized).
func CleanEmails(emails []string) ([]string, error) {
	clean := []string{}
	for _, e := range emails {
		e = domain.NormalizeEmail(e)
		if e == "" {
			continue
		}
		parsed, err := mail.ParseAddress(e)
		if err != nil || parsed.Address != e || len(e) > 255 || !strings.Contains(e[strings.LastIndex(e, "@")+1:], ".") {
			return nil, invalid("emails", fmt.Sprintf("“%s” isn't an email address.", e))
		}
		if !slices.Contains(clean, e) {
			clean = append(clean, e)
		}
	}
	if len(clean) > domain.MaxEmailRecipients {
		return nil, invalid("emails", fmt.Sprintf("Send it to at most %d addresses at once.", domain.MaxEmailRecipients))
	}

	return clean, nil
}

// Recommend stores a recommendation from the person and delivers it: to the
// friends among the handles (others, and people hidden by a block, are left
// out without a word), and to each address by a queued job that does the
// same work whatever the address is. The sender's own stats get a
// recommend event; ranking never reads it.
func Recommend(r *web.Request, user *models.User, rec Recommendation) (Recommended, error) {
	svc := services.From(r)
	st := svc.Store
	// A recommendation is the person's own act; who it may reach is asked
	// below, per friend and per story.
	if !Allow(r, policy.OwnSocial(policy.Relation{Viewer: user.ID, Owner: user.ID})) {
		return Recommended{}, ErrNotFound
	}

	note, ok := domain.CleanUserText(rec.Note, domain.NoteMaxLength)
	if !ok {
		return Recommended{}, invalid("note", fmt.Sprintf("A note has at most %d characters.", domain.NoteMaxLength))
	}
	emails, err := CleanEmails(rec.Emails)
	if err != nil {
		return Recommended{}, err
	}
	public := policy.RecommendationPublic(user.CurrentPlan(), rec.Public)

	handles := []string{}
	for _, h := range rec.Friends {
		h = domain.NormalizeHandle(h)
		if h != "" && !slices.Contains(handles, h) {
			handles = append(handles, h)
		}
	}
	recipients, err := friendRecipients(r, user.ID, handles)
	if err != nil {
		return Recommended{}, err
	}

	if rec.ItemID == 0 {
		if len(emails) == 0 {
			return Recommended{}, invalid("emails", "Enter the address to invite.")
		}
		if err := limitEmails(r, user.ID, len(emails)); err != nil {
			return Recommended{}, err
		}

		return Recommended{}, SendInvites(r, user.ID, 0, emails)
	}

	// Recipients-only without recipients would reach nobody.
	if !public && len(handles) == 0 && len(emails) == 0 {
		return Recommended{}, invalid("friends", "Pick at least one person, or make it public.")
	}
	visible, err := st.ItemVisible(r, user.ID, rec.ItemID)
	if err != nil {
		return Recommended{}, err
	}
	if !Allow(r, visible) {
		return Recommended{}, ErrNotFound
	}

	if _, err := rate.Attempt(r, fmt.Sprintf("recommendations:%d", user.ID), rate.PerDay(svc.Social.RecommendationsPerDay)); err != nil {
		return Recommended{}, tooMany(err, "note", "You made a lot of recommendations today. Try again in :seconds seconds.")
	}
	if err := limitEmails(r, user.ID, len(emails)); err != nil {
		return Recommended{}, err
	}

	var id int64
	err = db.Transaction(r, func(ctx context.Context) error {
		var err error
		id, err = st.CreateRecommendation(ctx, store.NewRecommendation{FromID: user.ID, ItemID: rec.ItemID, Note: note, Public: public})
		if err != nil {
			return err
		}
		for _, to := range recipients {
			if err := st.AddRecipient(ctx, id, to); err != nil {
				return err
			}
		}
		if err := st.RecordEvents(ctx, []store.Event{{
			UserID: user.ID, ItemID: rec.ItemID, Kind: store.EventRecommend, At: date.Now(ctx),
			Meta: map[string]any{"public": public},
		}}); err != nil {
			return err
		}

		return SendInvites(ctx, user.ID, id, emails)
	})

	return Recommended{ID: id, Public: public}, err
}

// friendRecipients keeps the handles of the person's friends that the policy
// lets them recommend to.
func friendRecipients(ctx context.Context, me int64, handles []string) ([]int64, error) {
	if len(handles) == 0 {
		return nil, nil
	}
	st := services.From(ctx).Store
	ids := []int64{}
	for _, h := range handles {
		id, ok, err := st.UserIDByHandle(ctx, h)
		if err != nil {
			return nil, err
		}
		if ok {
			ids = append(ids, id)
		}
	}
	relations, err := st.Relations(ctx, me, ids)
	if err != nil {
		return nil, err
	}
	recipients := []int64{}
	for _, id := range ids {
		if Allow(ctx, policy.RecommendTo(relations[id])) {
			recipients = append(recipients, id)
		}
	}

	return recipients, nil
}

// limitEmails counts n email deliveries against the sender's daily limit,
// whatever becomes of them, so the limit tells nothing about the addresses.
func limitEmails(ctx context.Context, userID int64, n int) error {
	if n == 0 {
		return nil
	}
	limit := rate.PerDay(services.From(ctx).Social.EmailInvitesPerDay)
	key := fmt.Sprintf("email-invites:%d", userID)
	quota, err := rate.Check(ctx, key, limit)
	if err == nil && quota.Remaining < n {
		return invalid("emails", fmt.Sprintf("You can send %d more emails today.", quota.Remaining))
	}
	if err != nil {
		return tooMany(err, "emails", "You sent a lot of emails today. Try again in :seconds seconds.")
	}
	for range n {
		if err := rate.Hit(ctx, key, limit); err != nil {
			return err
		}
	}

	return nil
}

func tooMany(err error, field, message string) error {
	if e, ok := err.(*rate.TooManyAttemptsError); ok {
		return e.On(field, message)
	}

	return err
}
