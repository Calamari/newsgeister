package ingest

import (
	"slices"
	"time"

	"app/internal/domain"
)

// Schedule decides when a source is fetched next and what its health is.
type Schedule struct {
	Min, Max, Default    time.Duration
	FailuresUntilFailing int
}

func (c Config) Schedule() Schedule {
	return Schedule{
		Min:                  c.MinInterval,
		Max:                  c.MaxInterval,
		Default:              c.DefaultInterval,
		FailuresUntilFailing: c.FailuresUntilFailing,
	}
}

// Interval adapts the polling interval to how often a source publishes: half
// the mean gap between its latest ten dated entries, bounded to [Min, Max].
// Without two dated entries the previous interval (or Default) stays. Dates
// after now (scheduled posts, wrong clocks) don't count: one entry dated next
// year would otherwise stretch the interval to the maximum.
func (s Schedule) Interval(previous time.Duration, published []time.Time, now time.Time) time.Duration {
	interval := previous
	if interval <= 0 {
		interval = s.Default
	}

	var dates []time.Time
	for _, date := range published {
		if !date.After(now.Add(time.Minute)) {
			dates = append(dates, date)
		}
	}
	slices.SortFunc(dates, func(a, b time.Time) int { return b.Compare(a) })
	dates = dates[:min(len(dates), 10)]
	if len(dates) >= 2 {
		span := dates[0].Sub(dates[len(dates)-1])
		interval = span / time.Duration(len(dates)-1) / 2
	}

	return s.clamp(interval)
}

// Backoff is the wait after the n-th failure in a row: Min, doubling with
// each further failure, at most Max.
func (s Schedule) Backoff(failures int) time.Duration {
	wait := s.Min
	for range max(failures-1, 0) {
		wait *= 2
		if wait >= s.Max {
			return s.Max
		}
	}

	return s.clamp(wait)
}

// Health after a fetch: failing once FailuresUntilFailing fetches in a row
// have failed, ok again after a success. Paused stays paused.
func (s Schedule) Health(current domain.Health, failures int) domain.Health {
	switch {
	case current == domain.HealthPaused:
		return current
	case failures >= s.FailuresUntilFailing:
		return domain.HealthFailing
	default:
		return domain.HealthOK
	}
}

func (s Schedule) clamp(d time.Duration) time.Duration {
	return min(max(d, s.Min), s.Max)
}
