package digest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	core "app/internal/digest"
	"app/internal/redact"
	"app/internal/store"
	"app/models"
	"app/services"
)

const (
	// batchSize is how many due people one scheduler transaction claims.
	batchSize = 500
	// lostAfter is how long a queued digest waits for its job, or a
	// claimed one for its delivery, before the scheduler queues it again (a
	// worker crashed, the queue lost the job).
	lostAfter = 15 * time.Minute
)

// QueueDue queues the digests due at the app's now: the scheduler's task,
// every minute. Each batch is one transaction that claims due people (rows
// another scheduler holds are passed over), records their digest of the
// local day as queued, moves their next digest to the next local morning
// and dispatches a Send job per new digest once it commits. Then the
// digests whose job seems lost (LostDigests) are queued again.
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

	lost, err := services.From(ctx).Store.LostDigests(ctx, now, lostAfter, stuckAfter, batchSize)
	if err != nil || len(lost) == 0 {
		return queued, err
	}
	jobs := make([]Send, len(lost))
	for i, d := range lost {
		jobs[i] = Send{UserID: d.UserID, Day: d.Day.String()}
	}
	slog.InfoContext(ctx, "Queued morning digests again whose job seems lost.", "count", len(lost))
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
// digest queue, through an outbox:
//
//  1. A queued digest is built outside any transaction.
//  2. One transaction claims it: the row (still queued) and the person's
//     settings (still on, still sending on that day) are read again under
//     their locks, the email rendered once is stored with an ID derived
//     from the row, the row becomes sending, and the impressions are
//     recorded.
//  3. After the commit, with no transaction or lock held, the stored email
//     goes to the provider; then the row is sent.
//
// A retry, or the scheduler's sweep, delivers a sending row's stored email
// again under the same ID, which the provider takes as its idempotency key
// (Resend's Idempotency-Key), so a failure after the provider accepted it
// sends no second email. A digest still queued three hours after its time
// is skipped as late; one still sending then has failed.
type Send struct {
	UserID int64  `json:"user_id"`
	Day    string `json:"day"`
}

func (Send) JobName() string { return "digest.send" }

func (Send) JobOptions() queue.Options {
	return queue.Options{
		Queue:    Queue,
		RetryFor: core.LateAfter,
		Backoff:  backoff,
		Timeout:  2 * time.Minute,
	}
}

var backoff = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}

const (
	// deliveryLease is how long one delivery holds a sending digest before
	// another job may try (longer than the job's timeout).
	deliveryLease = 3 * time.Minute
	// stuckAfter is how long a sending digest whose delivery failed waits
	// for its own job's retry before the sweep queues another: longer than
	// the longest backoff, so the sweep never runs ahead of the backoff.
	stuckAfter = 40 * time.Minute
)

// errMailer is a delivery the mailer refused.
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

	return errors.New("delivering a morning digest failed; the mailer's error is on its digest_sends row")
}

// Failed records the digest as failed when its retries ran out: a
// delivery the mailer kept refusing, or a build that kept failing.
func (j Send) Failed(ctx context.Context, err error) error {
	ctx = context.WithoutCancel(ctx)
	day, parseErr := core.ParseDay(j.Day)
	if parseErr != nil {
		return nil
	}
	st := services.From(ctx).Store
	row, ok, lookupErr := st.DigestSendOf(ctx, j.UserID, day, false)
	if lookupErr != nil || !ok {
		return lookupErr
	}
	reason := store.DigestMailer
	switch row.Status {
	case store.DigestQueued:
		reason = store.DigestError
	case store.DigestSending:
	default:
		return nil
	}
	slog.WarnContext(ctx, "A morning digest failed for good.", "user", j.UserID, "day", j.Day, "reason", reason)
	_, failErr := st.FailDigest(ctx, row.ID, reason)

	return failErr
}

// SendAt does Send's work for the person's digest of day, at now: it
// builds, claims and delivers a queued digest, or delivers a sending one
// again.
func SendAt(ctx context.Context, userID int64, day core.Day, now time.Time) error {
	st := services.From(ctx).Store
	row, ok, err := st.DigestSendOf(ctx, userID, day, false)
	if err != nil || !ok {
		return err
	}
	switch row.Status {
	case store.DigestQueued:
		email, err := claim(ctx, row, now)
		if err != nil || email == nil {
			return err
		}
		return deliver(ctx, row, email)
	case store.DigestSending:
		return redeliver(ctx, row, now)
	}

	return nil
}

// claim builds the queued digest and stores it as sending (step 1 and 2
// of Send); nil without an email to deliver (skipped, or another job
// claimed it first).
func claim(ctx context.Context, row store.DigestSend, now time.Time) (*mail.Email, error) {
	st := services.From(ctx).Store
	finish := func(o store.DigestOutcome) (*mail.Email, error) {
		_, err := st.FinishDigest(ctx, row.ID, o)
		return nil, err
	}
	if core.Late(row.DueAt, now) {
		slog.InfoContext(ctx, "A morning digest came too late and was skipped.", "user", row.UserID, "day", row.Day.String(),
			"late", now.Sub(row.DueAt).Round(time.Second).String())
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestLate})
	}
	user, err := model.Find[models.User](ctx, row.UserID)
	if db.IsNotFound(err) {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestOff})
	}
	if err != nil {
		return nil, err
	}
	settings, on, err := digestOn(ctx, &user, row.Day)
	if err != nil {
		return nil, err
	}
	if !on {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestOff})
	}
	address, _, ok, err := st.DigestAddress(ctx, row.UserID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestNoAddress})
	}

	d, err := Build(ctx, &user, settings.Stories, now)
	if err != nil {
		return nil, err
	}
	covers := d.CoversUntil
	if d.Empty() {
		return finish(store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestNothingNew, CoversUntil: &covers})
	}
	loc, err := core.LoadTimezone(settings.Timezone)
	if err != nil {
		loc = time.UTC
	}
	message, err := Compose(ctx, &user, d, now.In(loc))
	if err != nil {
		return nil, err
	}
	email, err := mail.To(mail.Addr(address)).Render(ctx, message)
	if err != nil {
		return nil, err
	}
	email.ID = emailID(row.ID)
	stored, err := email.MarshalJSON()
	if err != nil {
		return nil, err
	}

	claimed := false
	err = db.Transaction(ctx, func(ctx context.Context) error {
		// The settings' lock first, as Settings and Unsubscribe take it: an
		// unsubscribe that came in during the build is seen here.
		if err := st.LockDigest(ctx, row.UserID); err != nil {
			return err
		}
		current, ok, err := st.DigestSendOf(ctx, row.UserID, row.Day, true)
		if err != nil || !ok || current.Status != store.DigestQueued {
			return err
		}
		if _, on, err := digestOn(ctx, &user, row.Day); err != nil || !on {
			if err == nil {
				_, err = st.FinishDigest(ctx, row.ID, store.DigestOutcome{Status: store.DigestSkipped, Reason: store.DigestOff})
			}
			return err
		}
		if claimed, err = st.ClaimDigest(ctx, row.ID, store.ClaimedDigest{
			Email: stored, Stories: len(d.Stories), Recommendations: d.RecommendationCount, CoversUntil: covers,
			LeaseUntil: now.Add(deliveryLease),
		}); err != nil || !claimed {
			return err
		}
		events := make([]store.Event, len(d.Stories))
		for i, s := range d.Stories {
			events[i] = store.Event{UserID: row.UserID, ItemID: s.ID, Kind: store.EventImpression, At: now,
				Meta: map[string]any{"from": "digest", "digest": fmt.Sprint(row.ID)}}
		}

		return st.RecordEvents(ctx, events)
	})
	if err != nil || !claimed {
		return nil, err
	}

	return email, nil
}

// digestOn reads the person's digest settings and reports whether their
// digest of day still goes out: on, in the plan, and day still one of its
// days (weekdays only, turned on since, drops a Saturday's).
func digestOn(ctx context.Context, user *models.User, day core.Day) (store.DigestSettings, bool, error) {
	settings, asked, err := services.From(ctx).Store.DigestSettings(ctx, user.ID)
	if err != nil || !asked || !settings.Enabled || !user.Entitlements(ctx).MorningDigest {
		return settings, false, err
	}

	return settings, core.Schedule{Minute: settings.Minute, WeekdaysOnly: settings.WeekdaysOnly}.Sends(day), nil
}

// redeliver delivers a sending digest's stored email again, under its
// lease; one too late has failed.
func redeliver(ctx context.Context, row store.DigestSend, now time.Time) error {
	st := services.From(ctx).Store
	if core.Late(row.DueAt, now) {
		slog.WarnContext(ctx, "A morning digest couldn't be delivered in time and failed.", "user", row.UserID, "day", row.Day.String())
		_, err := st.FailDigest(ctx, row.ID, store.DigestMailer)
		return err
	}
	stored, ok, err := st.LeaseDigestDelivery(ctx, row.ID, now, now.Add(deliveryLease))
	if err != nil || !ok {
		return err
	}
	var email mail.Email
	if err := email.UnmarshalJSON(stored); err != nil {
		return queue.Fail(fmt.Errorf("digest: the stored email of digest %d: %w", row.ID, err))
	}

	return deliver(ctx, row, &email)
}

// deliver hands the email to the provider (step 3 of Send) and records
// the outcome. No transaction is open here.
func deliver(ctx context.Context, row store.DigestSend, email *mail.Email) error {
	st := services.From(ctx).Store
	if err := mail.To().SendEmail(ctx, email); err != nil {
		// The provider's error may quote the address; keep it out of the
		// logs and the table.
		message := redact.Text(err.Error())
		slog.WarnContext(ctx, "Delivering a morning digest failed; it is tried again.", "user", row.UserID, "day", row.Day.String(),
			"error", message)
		if err := st.DigestDeliveryFailed(ctx, row.ID, message); err != nil {
			return err
		}
		return errMailer{errors.New(message)}
	}

	return st.DigestDelivered(ctx, row.ID)
}

// emailID is the ID of a digest's email, the same for every delivery of
// it: a UUID (version 8) from the digest's row.
func emailID(rowID int64) string {
	sum := sha256.Sum256([]byte("newsgeister digest email " + strconv.FormatInt(rowID, 10)))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x80
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)

	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
