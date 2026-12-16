package commands

import (
	"context"
	"time"

	"go.laravel.com/schedule"

	"app/backups"
	"app/billing"
	"app/digest"
	"app/jobs"
	"app/monitoring"
	"app/privacy"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()

	// The daily purge: everything kept only for a while (privacy.Steps).
	s.Call("privacy:prune", privacy.Prune).DailyAt("03:17").OnOneRunner()
	// Account deletions whose job failed for good are queued again.
	s.Call("privacy:sweep-deletions", privacy.SweepDeletions).HourlyAt(41).OnOneRunner()
	s.Job(jobs.SweepItems{}).EveryFiveMinutes().OnOneRunner()
	// Labels whose translation failed, and all of them after a language is
	// added, get their translations.
	s.Call("labels:translate", translateLabels).DailyAt("05:53").OnOneRunner()
	s.Job(jobs.PickEvalSample{}).DailyAt("05:41").OnOneRunner()
	s.Job(jobs.CreateEventPartitions{}).DailyAt("04:23").OnOneRunner()
	s.Job(jobs.RollUpStats{}).Hourly().OnOneRunner()
	s.Job(billing.CheckSubscriptions{}).HourlyAt(23).OnOneRunner()
	// The nightly backup, and the weekly restore test of the newest one
	// (docs/how-to/backups.md). Both skip where backups aren't set up.
	s.Call("backup:run", scheduled(backups.Run)).DailyAt("02:47").OnOneRunner().WithoutOverlappingFor(2 * time.Hour)
	s.Call("backup:restore-test", scheduled(backups.RestoreTest)).WeeklyOn(time.Sunday, "04:41").OnOneRunner().
		WithoutOverlappingFor(4 * time.Hour)
	// The /admin warnings, emailed to the admins when one starts and when
	// it clears (docs/how-to/monitoring.md).
	s.Call("monitor:check", checkWarnings).EveryFiveMinutes().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
	// Every minute, so a digest goes out within a minute of its time.
	s.Call("digest:queue-due", digest.QueueDue).EveryMinute().OnOneRunner().WithoutOverlappingFor(10 * time.Minute)
}

func checkWarnings(ctx context.Context) error {
	_, err := monitoring.Check(ctx)
	return err
}
