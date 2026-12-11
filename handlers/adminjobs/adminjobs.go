// Package adminjobs is the jobs panel: per queue how many jobs wait, run
// and are delayed and how long the oldest has waited; the jobs running
// now against their timeouts; the failed jobs; and each scheduled task's
// last run. It never shows a job's payload, which can hold encrypted
// addresses or personal data: only the job's name, queue, attempt and
// times, and the first line of a failure's error with addresses redacted.
//
// Done counts aren't shown: the database queue deletes a job when it
// finishes and keeps no count, so they would need a counter written by
// every job.
package adminjobs

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/schedule"
	"go.laravel.com/web"

	"app/admin"
	"app/commands"
	"app/internal/store"
	"app/queues"
	"app/services"
)

const (
	pageSize = 50
	// runningShown is how many running jobs the panel lists, longest
	// running first.
	runningShown = 100
)

type Filter struct {
	// Queue shows the failed jobs of one queue; empty for all.
	Queue string `json:"queue"`
	// Before is the failed job's row id the page starts below (keyset
	// paging, newest first); empty for the first page.
	Before string `json:"before"`
}

// Running is a running job with its timeout.
type Running struct {
	store.RunningJob
	RunningSeconds int64 `json:"runningSeconds"`
	TimeoutSeconds int64 `json:"timeoutSeconds"`
}

// Task is a scheduled task and its last run, if the scheduler recorded
// one.
type Task struct {
	Name       string             `json:"name"`
	Expression string             `json:"expression"`
	LastRun    *store.ScheduleRun `json:"lastRun"`
}

var queueName = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,100}$`)

func Index(r *web.Request) *web.Response {
	q, _ := r.Query[Filter]()
	before, err := strconv.ParseInt(q.Before, 10, 64)
	if err != nil || before < 0 {
		before = 0
	}
	filter := q.Queue
	if !queueName.MatchString(filter) {
		filter = ""
	}
	st := services.From(r).Store

	return inertia.Render("Admin/Jobs/Index", inertia.Props{
		// now is the server's clock, which the page counts from.
		"now":    func(ctx context.Context) (time.Time, error) { return date.Now(ctx).UTC(), nil },
		"queue":  filter,
		"before": before,
		"queues": func(ctx context.Context) ([]admin.Queue, error) {
			return admin.Queues(ctx, date.Now(ctx))
		},
		"running": func(ctx context.Context) ([]Running, error) {
			now := date.Now(ctx)
			jobs, err := st.RunningJobs(ctx, now, queue.Lease, runningShown)
			if err != nil {
				return nil, err
			}
			list := make([]Running, len(jobs))
			for i, j := range jobs {
				list[i] = Running{
					RunningJob:     j,
					RunningSeconds: max(int64(now.Sub(j.StartedAt).Seconds()), 0),
					TimeoutSeconds: int64(queues.Timeout(j.Name).Seconds()),
				}
			}
			return list, nil
		},
		"failed": func(ctx context.Context) (map[string]any, error) {
			rows, err := st.FailedJobs(ctx, filter, before, pageSize+1)
			if err != nil {
				return nil, err
			}
			jobs := rows[:min(len(rows), pageSize)]
			for i := range jobs {
				jobs[i].Error = admin.ErrorLine(jobs[i].Error)
			}
			// The next page starts below the last job shown.
			var next int64
			if len(rows) > pageSize {
				next = jobs[len(jobs)-1].ID
			}
			return map[string]any{"jobs": jobs, "next": next}, nil
		},
		"schedule": func(ctx context.Context) ([]Task, error) {
			runs, err := st.ScheduleRuns(ctx)
			if err != nil {
				return nil, err
			}
			s := schedule.New(schedule.Config{})
			commands.Schedule(ctx, s)
			tasks := []Task{}
			for _, info := range s.Tasks() {
				task := Task{Name: info.Name, Expression: info.Expression}
				if run, ok := runs[info.Name]; ok {
					run.Error = admin.ErrorLine(run.Error)
					task.LastRun = &run
				}
				tasks = append(tasks, task)
			}
			return tasks, nil
		},
	})
}
