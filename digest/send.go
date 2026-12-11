package digest

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	core "app/internal/digest"
	"app/internal/store"
	"app/models"
	"app/services"
)

const (
	// batchSize is how many due people one scheduler transaction claims.
	batchSize = 500
	// lostAfter is how long a queued digest waits for its job before the
	// scheduler queues it again (a worker crashed, the queue lost it).
	lostAfter = 15 * time.Minute
)

// QueueDue queues the digests due at the app's now: the scheduler's task,
// every minute. Each batch is one transaction that claims due people (rows
// another scheduler holds are passed over), records their digest of the
// local day as queued, moves their next digest to the next local morning
// and dispatches a Send job per new digest once it commits. Then digests
// queued long ago without a job's word are queued again.
func QueueDue(ctx context.Context) error {
	_, err := QueueDueAt(ctx, date.Now(ctx))

	return err
}

// QueueDueAt is QueueDue at now, which digest:run moves for a test of the
// schedule; it returns the digests it queued.
func QueueDueAt(ctx context.Context, now time.Time) ([]Send, error) {
	var queued []Send
	for {
		n, jobs, err := queueBatch(ctx, now)
		if err != nil {
			return queued, err
		}
		queued = append(queued, jobs...)
		if n < batchSize {
			break
		}
	}

	lost, err := services.From(ctx).Store.LostDigests(ctx, now, lostAfter, batchSize)
	if err != nil || len(lost) == 0 {
		return queued, err
	}
	jobs := make([]Send, len(lost))
	for i, d := range lost {
		jobs[i] = Send{UserID: d.UserID, Day: d.Day.String()}
	}
	slog.InfoContext(ctx, "Queued morning digests again that waited too long for their job.", "count", len(lost))
	_, err = queue.Bulk(ctx, jobs)

	return append(queued, jobs...), err
}

func queueBatch(ctx context.Context, now time.Time) (int, []Send, error) {
	st := services.From(ctx).Store
	var claimed int
	var jobs []Send
	err := db.Transaction(ctx, func(ctx context.Context) error {
		due, err := st.LockDueDigests(ctx, now, batchSize)
		if err != nil {
			return err
		}
		claimed = len(due)
		fresh, err := st.QueueDigests(ctx, now, due)
		if err != nil {
			return err
		}
		moves := make([]store.DigestMove, len(due))
		for i, d := range due {
			loc, err := core.LoadTimezone(d.Timezone)
			if err != nil {
				loc = time.UTC
			}
			day, at := core.Schedule{Minute: d.Minute, WeekdaysOnly: d.WeekdaysOnly, Location: loc}.Next(now, d.Day)
			moves[i] = store.DigestMove{UserID: d.UserID, At: at, Day: day}
		}
		if err := st.MoveDigests(ctx, moves); err != nil {
			return err
		}
		if len(fresh) == 0 {
			return nil
		}
		jobs = make([]Send, len(fresh))
		for i, d := range fresh {
			jobs[i] = Send{UserID: d.UserID, Day: d.Day.String()}
		}
		// Pushed once the transaction commits.
		_, err = queue.Bulk(ctx, jobs)

		return err
	})

	return claimed, jobs, err
}

// Send builds and sends one person's digest of one local day, on the
// digest queue. Only a queued digest goes out, and the send happens while
// the job holds the digest's row, so a second job (a retry, a duplicate)
// waits and then finds it done. A digest more than three hours late is
// skipped; a mailer error is retried with backoff within that window,
// after which the digest is recorded as failed.
type Send struct {
	UserID int64  `json:"user_id"`
	Day    string `json:"day"`
}

func (Send) JobName() string { return "digest.send" }

func (Send) JobOptions() queue.Options {
	return queue.Options{
		Queue:    Queue,
		RetryFor: core.LateAfter,
		Backoff:  []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute},
		Timeout:  2 * time.Minute,
	}
}

// errMailer is a send the mailer refused.
type errMailer struct{ err error }

func (e errMailer) Error() string { return e.err.Error() }

func (j Send) Handle(ctx context.Context) error {
	day, err := core.ParseDay(j.Day)
	if err != nil {
		return queue.Fail(err)
	}
	err = SendAt(ctx, j.UserID, day, date.Now(ctx))
	var refused errMailer
	if !errors.As(err, &refused) {
		return err
	}

	return errors.New("sending a morning digest failed; the mailer's error is on its digest_sends row")
}

// Failed records the digest as failed when its retries ran out.
func (j Send) Failed(ctx context.Context, err error) error {
	ctx = context.WithoutCancel(ctx)
	day, parseErr := core.ParseDay(j.Day)
	if parseErr != nil {
		return nil
	}
	st := services.From(ctx).Store
	row, ok, lookupErr := st.DigestSendOf(ctx, j.UserID, day, false)
	if lookupErr != nil || !ok || row.Status != store.DigestQueued {
		return lookupErr
	}
	slog.WarnContext(ctx, "A morning digest failed for good.", "user", j.UserID, "day", j.Day)
	_, finishErr := st.FinishDigest(ctx, row.ID, store.DigestOutcome{Status: store.DigestFailed, Reason: store.DigestMailer})

	return finishErr
}

// SendAt sends the person's queued digest of day as Send does, at now.
func SendAt(ctx context.Context, userID int64, day core.Day, now time.Time) error {
	st := services.From(ctx).Store
	row, ok, err := st.DigestSendOf(ctx, userID, day, false)
	if err != nil || !ok || row.Status != store.DigestQueued {
		return err
	}
	finish := func(o store.DigestOutcome) error {
		_, err := st.FinishDigest(ctx, row.ID, o)
		return err
	}

	if core.Late(row.DueAt, now) {
		if row.Attempts > 0 {
			return finish(store.DigestOutcome{Status: store.DigestFailed, Reason: store.DigestMailer})
		}
		slog.InfoContext(ctx, "A morning digest came too late and was skipped.", "user", userID, "day", day.String(),
			"late", now.Sub(row.DueAt).Round(time.Second).String())
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestLate})
	}
	settings, asked, err := st.DigestSettings(ctx, userID)
	if err != nil {
		return err
	}
	user, err := model.Find[models.User](ctx, userID)
	if db.IsNotFound(err) {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestOff})
	}
	if err != nil {
		return err
	}
	if !asked || !settings.Enabled || !user.Entitlements(ctx).MorningDigest {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestOff})
	}
	email, _, ok, err := st.DigestAddress(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestNoAddress})
	}

	loc, err := core.LoadTimezone(settings.Timezone)
	if err != nil {
		loc = time.UTC
	}
	d, err := Build(ctx, &user, settings.Stories, now)
	if err != nil {
		return err
	}
	covers := d.CoversUntil
	if len(d.Stories) == 0 {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestNothingNew, CoversUntil: &covers})
	}
	message, err := Compose(ctx, &user, d, now.In(loc))
	if err != nil {
		return err
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		row, ok, err := st.DigestSendOf(ctx, userID, day, true)
		if err != nil || !ok || row.Status != store.DigestQueued {
			return err
		}
		if err := mail.To(mail.Addr(email)).Send(ctx, message); err != nil {
			return errMailer{err}
		}
		if _, err := st.FinishDigest(ctx, row.ID, store.DigestOutcome{
			Status: store.DigestSent, Stories: len(d.Stories), Recommendations: d.RecommendationCount, CoversUntil: &covers,
		}); err != nil {
			return err
		}
		events := make([]store.Event, len(d.Stories))
		for i, s := range d.Stories {
			events[i] = store.Event{UserID: userID, ItemID: s.ID, Kind: store.EventImpression, At: now, Meta: map[string]any{"from": "digest"}}
		}

		return st.RecordEvents(ctx, events)
	})
	var refused errMailer
	if errors.As(err, &refused) {
		// The provider's error may quote the address; keep it out of the
		// logs and the table.
		message := strings.ReplaceAll(refused.Error(), email, "[address]")
		slog.WarnContext(ctx, "Sending a morning digest failed; it is tried again.", "user", userID, "day", day.String(), "error", message)
		if err := st.DigestAttemptFailed(ctx, row.ID, message); err != nil {
			return err
		}
	}

	return err
}
