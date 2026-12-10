package commands

import (
	"context"

	"go.laravel.com/schedule"

	"app/jobs"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()

	s.Job(jobs.PruneRawHTML{}).DailyAt("03:17").OnOneRunner()
	s.Job(jobs.SweepItems{}).EveryFiveMinutes().OnOneRunner()
	s.Job(jobs.PickEvalSample{}).DailyAt("05:41").OnOneRunner()
	s.Job(jobs.CreateEventPartitions{}).DailyAt("04:23").OnOneRunner()
}
