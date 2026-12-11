package listeners

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/schedule"

	"app/admin"
	"app/internal/store"
	"app/services"
)

// RecordScheduleRun keeps each scheduled task's last run in schedule_runs,
// for the jobs panel: Laravel Go's scheduler logs its runs but keeps no
// record of them. One upsert per run, on the scheduler's own process; a
// failure to record is the scheduler's to log and changes nothing for the
// task.
func RecordScheduleRun(ctx context.Context, e schedule.TaskFinished) error {
	run := store.ScheduleRun{
		Task:       e.Result.Task.Name,
		Expression: e.Result.Task.Expression,
		FinishedAt: date.Now(ctx),
		DurationMS: e.Result.Duration.Milliseconds(),
		Succeeded:  e.Result.Err == nil,
	}
	if e.Result.Err != nil {
		run.Error = admin.ErrorLine(e.Result.Err.Error())
	}

	return services.From(ctx).Store.RecordScheduleRun(ctx, run)
}
