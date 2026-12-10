package ingest

import (
	"testing"
	"time"

	"app/internal/domain"
)

var schedule = Schedule{Min: 10 * time.Minute, Max: 6 * time.Hour, Default: time.Hour, FailuresUntilFailing: 5}

var noon = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func every(gap time.Duration, n int) []time.Time {
	return everyFrom(noon, gap, n)
}

func everyFrom(start time.Time, gap time.Duration, n int) []time.Time {
	dates := make([]time.Time, n)
	for i := range dates {
		dates[i] = start.Add(-time.Duration(i) * gap)
	}

	return dates
}

func TestIntervalFollowsHowOftenASourcePublishes(t *testing.T) {
	tests := []struct {
		name      string
		previous  time.Duration
		published []time.Time
		want      time.Duration
	}{
		{"hourly posts: every 30 minutes", time.Hour, every(time.Hour, 10), 30 * time.Minute},
		{"constant stream: the minimum", time.Hour, every(time.Minute, 10), 10 * time.Minute},
		{"weekly posts: the maximum", time.Hour, every(7*24*time.Hour, 5), 6 * time.Hour},
		{"only the latest ten count", time.Hour, append(everyFrom(noon.Add(-100*time.Hour), 1000*time.Hour, 3), every(time.Hour, 10)...), 30 * time.Minute},
		{"undated entries keep the interval", 2 * time.Hour, nil, 2 * time.Hour},
		{"a new source starts at the default", 0, every(time.Hour, 1), time.Hour},
		{"future dates don't count", time.Hour, append(every(time.Hour, 10), noon.AddDate(1, 0, 0)), 30 * time.Minute},
	}

	for _, tt := range tests {
		if got := schedule.Interval(tt.previous, tt.published, noon); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestBackoffDoublesUpToTheMaximum(t *testing.T) {
	tests := map[int]time.Duration{
		1:  10 * time.Minute,
		2:  20 * time.Minute,
		3:  40 * time.Minute,
		5:  160 * time.Minute,
		6:  320 * time.Minute,
		7:  6 * time.Hour,
		40: 6 * time.Hour,
	}

	for failures, want := range tests {
		if got := schedule.Backoff(failures); got != want {
			t.Errorf("Backoff(%d) = %s, want %s", failures, got, want)
		}
	}
}

func TestHealth(t *testing.T) {
	tests := []struct {
		current  domain.Health
		failures int
		want     domain.Health
	}{
		{domain.HealthOK, 4, domain.HealthOK},
		{domain.HealthOK, 5, domain.HealthFailing},
		{domain.HealthFailing, 0, domain.HealthOK},
		{domain.HealthPaused, 9, domain.HealthPaused},
	}

	for _, tt := range tests {
		if got := schedule.Health(tt.current, tt.failures); got != tt.want {
			t.Errorf("Health(%s, %d) = %s, want %s", tt.current, tt.failures, got, tt.want)
		}
	}
}
