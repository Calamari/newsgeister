package commands

import (
	"context"
	"time"

	"go.laravel.com/schedule"

	"app/billing"
	"app/digest"
	"app/jobs"
	"app/privacy"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()

	// The daily purge: everything kept only for a while (privacy.Steps).
	s.Call("privacy:prune", privacy.Prune).DailyAt("03:17").OnOneRunner()
	// Account deletions whose job failed for good are queued again.
	s.Call("privacy:sweep-deletions", privacy.SweepDeletions).HourlyAt(41).OnOneRunner()
	s.Job(jobs.SweepItems{}).EveryFiveMinutes().OnOneRunner()
	s.Job(jobs.PickEvalSample{}).DailyAt("05:41").OnOneRunner()
	s.Job(jobs.CreateEventPartitions{}).DailyAt("04:23").OnOneRunner()
	s.Job(jobs.RollUpStats{}).Hourly().OnOneRunner()
	s.Job(billing.CheckSubscriptions{}).HourlyAt(23).OnOneRunner()
	// Every minute, so a digest goes out within a minute of its time.
	s.Call("digest:queue-due", digest.QueueDue).EveryMinute().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
}
