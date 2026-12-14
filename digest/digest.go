// Package digest sends The Digest: an opt-in email at the person's
// local time with their top new stories, in the order of their stream.
//
// The scheduler (QueueDue, every minute) claims the people whose
// next_digest_at has come, records each person's digest of that local day
// as queued (unique per person and day) and moves next_digest_at to the
// next local day's time, in one transaction; then a Send job on the digest
// queue builds and sends it. The unique row is what makes a second
// scheduler, a retried job or two jobs at once send one email. The DST
// maths is internal/digest's.
package digest

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	core "app/internal/digest"
	"app/internal/domain"
	"app/internal/store"
	"app/legal"
	"app/services"
)

// Queue is the queue of the digest's jobs.
const Queue = "digest"

// Jobs are the queued jobs of this package.
var Jobs = []any{Send{}, Prune{}}

// Choice is what a person chose for their digest.
type Choice struct {
	Enabled      bool
	Minute       int
	WeekdaysOnly bool
	Stories      int
	Timezone     string
}

// DefaultChoice is the digest's settings before the person changes any:
// off, 07:00 every day, seven stories, in timezone.
func DefaultChoice(timezone string) Choice {
	return Choice{Minute: core.DefaultMinute, Stories: core.DefaultStories, Timezone: timezone}
}

// ErrChoice is a choice outside what the digest offers.
var ErrChoice = errors.New("digest: not a valid choice")

// Validate checks a choice the way Settings offers it.
func (c Choice) Validate() error {
	if !core.ValidMinute(c.Minute) || !validStories(c.Stories) {
		return ErrChoice
	}
	if _, err := core.LoadTimezone(c.Timezone); err != nil {
		return err
	}

	return nil
}

func validStories(n int) bool {
	for _, count := range core.StoryCounts {
		if n == count {
			return true
		}
	}

	return false
}

// Current returns the person's choice and when their next digest comes;
// asked is false when they never answered the stream's offer nor saved
// the Settings section.
func Current(ctx context.Context, userID int64) (settings store.DigestSettings, asked bool, err error) {
	return services.From(ctx).Store.DigestSettings(ctx, userID)
}

// Save stores the person's choice and moves their next digest to match:
// the first one at the chosen time after now, on a day after their latest
// digest (so a change never brings a second digest the same day). When
// the time, the days and the timezone stay as they were, the next digest
// stays too, so saving Settings while today's is due doesn't lose it.
// Turning it on clears a suppression (a bounce or complaint) and, after a
// complaint, lets the digest through to the address again.
func Save(ctx context.Context, userID int64, c Choice) error {
	if err := c.Validate(); err != nil {
		return err
	}
	st := services.From(ctx).Store

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.LockDigest(ctx, userID); err != nil {
			return err
		}
		current, _, err := st.DigestSettings(ctx, userID)
		if err != nil {
			return err
		}
		next := store.DigestSettings{
			UserID: userID, Enabled: c.Enabled, Minute: c.Minute, WeekdaysOnly: c.WeekdaysOnly,
			Stories: c.Stories, Timezone: c.Timezone,
			SuppressedReason: current.SuppressedReason, SuppressedAt: current.SuppressedAt,
		}
		switch {
		case !c.Enabled:
		case current.Enabled && current.NextAt != nil && current.Minute == c.Minute &&
			current.WeekdaysOnly == c.WeekdaysOnly && current.Timezone == c.Timezone:
			// The schedule is the same: the next digest stays, even one
			// that is due and the scheduler hasn't taken yet.
			next.NextAt, next.NextDay = current.NextAt, current.NextDay
		default:
			next.SuppressedReason, next.SuppressedAt = "", nil
			// Turning it on is the person's own opt-in: it overrides an
			// earlier complaint about their address, for the digest only.
			optedIn, err := st.OptInToDigest(ctx, userID)
			if err != nil {
				return err
			}
			if optedIn {
				slog.InfoContext(ctx, "A person turned the digest back on after a complaint; it goes to them again.", "user_id", userID)
			}
			last, err := st.LastDigestDay(ctx, userID)
			if err != nil {
				return err
			}
			loc, _ := core.LoadTimezone(c.Timezone)
			day, at := core.Schedule{Minute: c.Minute, WeekdaysOnly: c.WeekdaysOnly, Location: loc}.Next(date.Now(ctx), last)
			next.NextAt, next.NextDay = &at, day
		}

		return st.SaveDigestSettings(ctx, next)
	})
}

// Answered is what Answer saved.
type Answered struct {
	// Minute is the time the digest goes out, as the person picked it.
	Minute int
	// Saved is false when the person had answered before or saved
	// Settings: they keep what they have.
	Saved bool
	// Timezone is the one the digest runs in; Guessed says it is UTC
	// because the browser sent no timezone we know.
	Timezone string
	Guessed  bool
}

// Answer records the person's answer to the stream's one-time offer: on
// at the time they picked (minute, one of core.Minutes) in their browser's
// timezone (UTC when it sent none we know), or off. A person who answered
// before, or saved Settings, keeps what they have.
func Answer(ctx context.Context, userID int64, turnOn bool, minute int, timezone string) (Answered, error) {
	if !core.ValidMinute(minute) {
		return Answered{}, ErrChoice
	}
	answered := Answered{Minute: minute, Timezone: timezone}
	if _, err := core.LoadTimezone(timezone); err != nil {
		answered.Timezone, answered.Guessed = "UTC", true
	}
	st := services.From(ctx).Store

	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.LockDigest(ctx, userID); err != nil {
			return err
		}
		_, asked, err := st.DigestSettings(ctx, userID)
		if err != nil || asked {
			return err
		}
		c := DefaultChoice(answered.Timezone)
		c.Enabled, c.Minute = turnOn, minute
		answered.Saved = true

		return Save(ctx, userID, c)
	})
	if err != nil {
		return Answered{}, err
	}

	return answered, nil
}

// SuppressFor turns the person's digest off because their address can't
// take it (reason: a hard bounce, a complaint) and Settings says so. Phase
// 8's bounce and complaint webhooks call it; turning the digest on again
// clears it.
func SuppressFor(ctx context.Context, userID int64, reason string) error {
	return services.From(ctx).Store.DigestSuppressed(ctx, userID, reason)
}

// Resume turns the digest back on for a person whose digest a hard bounce
// turned off, on the schedule they had: they said their address works
// again. A digest that is off for any other reason stays off.
func Resume(ctx context.Context, userID int64) (bool, error) {
	current, _, err := Current(ctx, userID)
	if err != nil || current.Enabled || current.SuppressedReason != "bounce" {
		return false, err
	}

	return true, Save(ctx, userID, Choice{Enabled: true, Minute: current.Minute, WeekdaysOnly: current.WeekdaysOnly,
		Stories: current.Stories, Timezone: current.Timezone})
}

// Unsubscribe turns the person's digest off (the email's one-click link).
func Unsubscribe(ctx context.Context, userID int64) error {
	st := services.From(ctx).Store

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.LockDigest(ctx, userID); err != nil {
			return err
		}
		current, asked, err := st.DigestSettings(ctx, userID)
		if err != nil || !asked || !current.Enabled {
			return err
		}
		current.Enabled, current.NextAt = false, nil

		return st.SaveDigestSettings(ctx, current)
	})
}

// Keys are the digest's link keys, derived from EMAIL_HMAC_KEY.
func Keys(ctx context.Context) core.Keys {
	return core.KeysFrom(services.From(ctx).Social.EmailKey)
}

// Next says when the person's next digest comes, as Settings shows it
// ("tomorrow at 07:00"); empty while it is off.
func Next(ctx context.Context, s store.DigestSettings) string {
	if !s.Enabled || s.NextAt == nil {
		return ""
	}
	loc, err := core.LoadTimezone(s.Timezone)
	if err != nil {
		return ""
	}

	if legal.Lang(ctx) == "de" {
		return core.WhenDE(date.Now(ctx), *s.NextAt, loc)
	}

	return core.When(date.Now(ctx), *s.NextAt, loc)
}

// pruneAfter is how long the records of digests are kept.
const pruneAfter = domain.RetainDigestSends

// Prune deletes the records of digests older than 90 days, ends digests
// left queued or sending for two days (the scheduler was down) and drops
// the story links' hits older than a day.
type Prune struct{}

func (Prune) JobName() string { return "digest.prune" }

func (Prune) JobOptions() queue.Options { return queue.Options{Queue: Queue} }

func (Prune) Handle(ctx context.Context) error {
	st, now := services.From(ctx).Store, date.Now(ctx)
	if _, err := st.CloseStaleDigests(ctx, now); err != nil {
		return err
	}
	if _, err := st.PruneDigestLinkHits(ctx, now.Add(-domain.RetainDigestLinkHits)); err != nil {
		return err
	}
	_, err := st.PruneDigestSends(ctx, now.Add(-pruneAfter))

	return err
}

// RecordOpen records a reader's open through a story link of their digest
// at now, unless the person is gone or the open is part of a mail
// scanner's burst (core.ScannerBurst links of one digest within
// core.ScannerWindow), in which case the burst's opens are taken back.
// recorded says whether it counted.
func RecordOpen(ctx context.Context, link core.Link, now time.Time) (recorded bool, err error) {
	st := services.From(ctx).Store
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.Lock(ctx, "digest-link", link.UserID); err != nil {
			return err
		}
		recorded, err = st.DigestLinkOpen(ctx, link.UserID, link.ItemID, link.Expires.Unix(), now, core.ScannerWindow, core.ScannerBurst)

		return err
	})

	return recorded, err
}
