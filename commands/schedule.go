package commands

import (
	"context"

	"go.laravel.com/schedule"

	"app/billing"
	"app/jobs"
	"app/social"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()

	s.Job(jobs.PruneRawHTML{}).DailyAt("03:17").OnOneRunner()
	s.Job(jobs.SweepItems{}).EveryFiveMinutes().OnOneRunner()
	s.Job(jobs.PickEvalSample{}).DailyAt("05:41").OnOneRunner()
	s.Job(jobs.CreateEventPartitions{}).DailyAt("04:23").OnOneRunner()
	s.Job(jobs.RollUpStats{}).Hourly().OnOneRunner()
	s.Job(jobs.PruneConversations{}).DailyAt("03:47").OnOneRunner()
	s.Job(social.PruneInvites{}).DailyAt("04:53").OnOneRunner()
	s.Job(billing.CheckSubscriptions{}).HourlyAt(23).OnOneRunner()
}
