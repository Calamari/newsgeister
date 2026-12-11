package jobs

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/date"

	"app/internal/store"
	"app/services"
)

// statsRecheck is how many days back a person's stats are rolled up again
// after they read or voted: stories are read within days of arriving.
const statsRecheck = 8 * 24 * time.Hour

// RollUpStats fills stats_daily up to yesterday, incrementally: days not
// rolled up yet for everyone, and the last days again for the people who
// read, voted or subscribed since the last run. Today is computed live by
// the Stats page. Running it again changes nothing.
type RollUpStats struct{}

func (RollUpStats) JobName() string { return "stats.rollup" }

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
	var rows int64
	for from := rolled; from.Before(today); from = from.AddDate(0, 0, 7) {
		n, err := svc.Store.RollUpStats(ctx, everyone, from, minTime(from.AddDate(0, 0, 7), today))
		if err != nil {
			return err
		}
		rows += n
	}

	if !state.EventsUntil.IsZero() {
		active, err := svc.Store.ActiveStatsUsers(ctx, state.EventsUntil, now)
		if err != nil {
			return err
		}
		n, err := svc.Store.RollUpStats(ctx, active, maxTime(today.Add(-statsRecheck), first), minTime(rolled, today))
		if err != nil {
			return err
		}
		rows += n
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
	_, err = svc.Store.ForgetFlagReaders(ctx, before)

	return err
}
