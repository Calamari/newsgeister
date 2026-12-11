package commands

import (
	"context"
	"time"

	"go.laravel.com/schedule"

	"app/billing"
	"app/digest"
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
	// Every minute, so a digest goes out within a minute of its time.
	s.Call("digest:queue-due", digest.QueueDue).EveryMinute().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
	s.Job(digest.Prune{}).DailyAt("04:37").OnOneRunner()
}
