package jobs

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/domain"
	"app/internal/store"
	"app/services"
)

// statsUsersPerRun is how many people one statement rolls up, and
// statsDaysPerRun how many days: the first rollup of a large installation
// goes in pieces of a bounded size.
const (
	statsUsersPerRun = 200
	statsDaysPerRun  = 7
)

// RollUpStats fills stats_daily up to yesterday, incrementally: days not
// rolled up yet for everyone, and the last days (store.StatsFreeze) again
// for the people who read, voted or changed their subscriptions since the
// last run; older days are frozen. Today is computed live by the Stats
// page. Running it again changes nothing.
type RollUpStats struct{}

func (RollUpStats) JobName() string { return "stats.rollup" }

// JobOptions give the rollup a quarter of an hour. One run takes seconds
// once it is up to date; catching up on weeks (a scheduler that was down,
// a large import) takes minutes, and goes on from where a run that
// stopped left off.
func (RollUpStats) JobOptions() queue.Options {
	return queue.Options{Timeout: 15 * time.Minute}
}

func (RollUpStats) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	now := date.Now(ctx).UTC()
	today := now.Truncate(24 * time.Hour)

	state, err := svc.Store.StatsRollupState(ctx)
	if err != nil {
		return err
	}
	everyone, first, err := svc.Store.StatsUsers(ctx)
	if err != nil {
		return err
	}
	if len(everyone) == 0 {
		return svc.Store.SetStatsRollupState(ctx, store.StatsRollup{RolledUntil: today, EventsUntil: now})
	}
	rolled := state.RolledUntil
	if rolled.IsZero() {
		rolled = first.Truncate(24 * time.Hour)
	}
	window := svc.Stream.Window
	var rows int64
	rollUp := func(users []int64, from, to time.Time) error {
		for start := 0; start < len(users); start += statsUsersPerRun {
			part := users[start:min(start+statsUsersPerRun, len(users))]
			for day := from; day.Before(to); day = day.AddDate(0, 0, statsDaysPerRun) {
				n, err := svc.Store.RollUpStats(ctx, part, day, minTime(day.AddDate(0, 0, statsDaysPerRun), to), window)
				if err != nil {
					return err
				}
				rows += n
			}
		}

		return nil
	}
	// The days not rolled up yet, for everyone, a piece at a time: the
	// progress is kept after each piece.
	for from := rolled; from.Before(today); from = from.AddDate(0, 0, statsDaysPerRun) {
		to := minTime(from.AddDate(0, 0, statsDaysPerRun), today)
		if err := rollUp(everyone, from, to); err != nil {
			return err
		}
		if err := svc.Store.SetStatsRollupState(ctx, store.StatsRollup{RolledUntil: to, EventsUntil: state.EventsUntil}); err != nil {
			return err
		}
	}
	if !state.EventsUntil.IsZero() {
		active, err := svc.Store.ActiveStatsUsers(ctx, state.EventsUntil, now)
		if err != nil {
			return err
		}
		if err := rollUp(active, maxTime(today.Add(-store.StatsFreeze), first), minTime(rolled, today)); err != nil {
			return err
		}
	}
	slog.InfoContext(ctx, "Stats rolled up.", "until", today.Format(time.DateOnly), "rows", rows)

	return svc.Store.SetStatsRollupState(ctx, store.StatsRollup{RolledUntil: today, EventsUntil: now})
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}

	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

// PruneConversations deletes agent conversations untouched for longer than
// the retention (30 days), and drops who made eval flags older than that.
type PruneConversations struct{}

func (PruneConversations) JobName() string { return "agent.prune" }

func (PruneConversations) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	before := date.Now(ctx).Add(-svc.Agent.Retention)
	n, err := svc.Store.PruneConversations(ctx, before)
	if err != nil {
		return err
	}
	if n > 0 {
		slog.InfoContext(ctx, "Old agent conversations deleted.", "conversations", n)
	}
	_, err = svc.Store.ForgetFlagReaders(ctx, date.Now(ctx).Add(-domain.RetainEvalFlagReaders))

	return err
}
