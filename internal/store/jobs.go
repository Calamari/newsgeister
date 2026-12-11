package store

import (
	"context"
	"database/sql"
	"time"
)

// The admin's view of the database queue (tables jobs and failed_jobs,
// Laravel Go's) and of the scheduler. Nothing here reads a job's payload
// beyond its name: payloads can hold encrypted addresses and personal
// data, and none of it leaves the database.

// jobName takes the job's registered name out of its payload, the first
// "job" key (the payload's own; the job's data comes after it), without
// parsing the rest.
const jobName = `coalesce(substring(payload from '"job":"([^"\\]{1,200})"'), '')`

// QueueCounts is one queue's jobs now.
type QueueCounts struct {
	Queue string `json:"queue"`
	// Waiting can be taken now: due and not reserved, or reserved by a
	// worker whose lease ran out.
	Waiting int64 `json:"waiting"`
	// Running is reserved by a worker that holds its lease.
	Running int64 `json:"running"`
	// Delayed is due later (a delay, a backoff or a release).
	Delayed int64 `json:"delayed"`
	// OldestWaiting is when the oldest waiting job became due.
	OldestWaiting *time.Time `json:"oldestWaiting"`
	// Failed is in failed_jobs, all of them, and Failed24h of the last day.
	Failed    int64 `json:"failed"`
	Failed24h int64 `json:"failed24h"`
}

// QueueCounts counts every queue that has jobs or failed jobs. A
// reservation older than lease has lapsed, as the database driver sees
// it.
//
// It reads no payload: the totals come from jobs_queue_id_index, the
// running jobs from jobs_reserved_index and the delayed ones from
// jobs_delayed_index (a job due later was dispatched with a delay or
// released with a backoff: its available_at is after its created_at, and
// no worker holds it). Waiting is the rest. The oldest waiting job is the
// queue's lowest id that waits, which is the one a worker takes next; its
// age counts from when it became due.
func (s *Store) QueueCounts(ctx context.Context, now time.Time, lease time.Duration) ([]QueueCounts, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with totals as (
			select queue, count(*) as n from jobs group by queue
		), reserved as (
			select queue, count(*) filter (where reserved_at > $2) as running
			from jobs where reserved_at is not null group by queue
		), delayed as (
			select queue, count(*) as n from jobs where available_at > created_at and available_at > $1 group by queue
		), j as (
			select t.queue, coalesce(r.running, 0) as running, coalesce(d.n, 0) as delayed,
				t.n - coalesce(r.running, 0) - coalesce(d.n, 0) as waiting,
				(select o.available_at from jobs o
					where o.queue = t.queue and ((o.reserved_at is null and o.available_at <= $1) or o.reserved_at <= $2)
					order by o.id limit 1) as oldest
			from totals t left join reserved r on r.queue = t.queue left join delayed d on d.queue = t.queue
		), f as (
			select queue, count(*) as failed, count(*) filter (where failed_at >= $3) as failed24h
			from failed_jobs group by queue
		)
		select coalesce(j.queue, f.queue), coalesce(j.waiting, 0), coalesce(j.running, 0), coalesce(j.delayed, 0), j.oldest,
			coalesce(f.failed, 0), coalesce(f.failed24h, 0)
		from j full join f on f.queue = j.queue`,
		now.UTC(), now.Add(-lease).UTC(), now.Add(-24*time.Hour).UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := []QueueCounts{}
	for rows.Next() {
		var c QueueCounts
		var oldest sql.NullTime
		if err := rows.Scan(&c.Queue, &c.Waiting, &c.Running, &c.Delayed, &oldest, &c.Failed, &c.Failed24h); err != nil {
			return nil, err
		}
		c.OldestWaiting = nullTime(oldest)
		counts = append(counts, c)
	}

	return counts, rows.Err()
}

// RunningJob is a job a worker is running now.
type RunningJob struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Queue   string `json:"queue"`
	Attempt int    `json:"attempt"`
	// StartedAt is when this attempt began (jobs.started_at, or the
	// reservation for a job taken before that column existed).
	StartedAt time.Time `json:"startedAt"`
}

// RunningJobs lists the jobs whose lease a worker holds, longest running
// first.
func (s *Store) RunningJobs(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]RunningJob, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, `+jobName+`, queue, attempts, coalesce(started_at, reserved_at)
		from jobs where reserved_at > $1
		order by coalesce(started_at, reserved_at), id limit $2`,
		now.Add(-lease).UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := []RunningJob{}
	for rows.Next() {
		var j RunningJob
		if err := rows.Scan(&j.ID, &j.Name, &j.Queue, &j.Attempt, &j.StartedAt); err != nil {
			return nil, err
		}
		j.StartedAt = j.StartedAt.UTC()
		jobs = append(jobs, j)
	}

	return jobs, rows.Err()
}

// FailedJob is a failed job as the admin sees it: no payload, and only
// the first line of the error (the caller redacts addresses).
type FailedJob struct {
	ID         int64     `json:"id"`
	JobID      string    `json:"jobId"`
	Name       string    `json:"name"`
	Connection string    `json:"connection"`
	Queue      string    `json:"queue"`
	Error      string    `json:"error"`
	FailedAt   time.Time `json:"failedAt"`
}

// FailedJobs lists failed jobs, newest first, of one queue or of all
// (queue ""), starting below the row id before (0 for the newest).
func (s *Store) FailedJobs(ctx context.Context, queue string, before int64, limit int) ([]FailedJob, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, job_id, `+jobName+`, connection, queue, left(split_part(error, E'\n', 1), 500), failed_at
		from failed_jobs
		where ($1 = '' or queue = $1) and ($2 = 0 or id < $2)
		order by id desc limit $3`,
		queue, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := []FailedJob{}
	for rows.Next() {
		var j FailedJob
		if err := rows.Scan(&j.ID, &j.JobID, &j.Name, &j.Connection, &j.Queue, &j.Error, &j.FailedAt); err != nil {
			return nil, err
		}
		j.FailedAt = j.FailedAt.UTC()
		jobs = append(jobs, j)
	}

	return jobs, rows.Err()
}

// FailedJobIDs lists the job IDs of a queue's failed jobs, oldest first,
// for "Retry all".
func (s *Store) FailedJobIDs(ctx context.Context, queue string, limit int) ([]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select job_id from failed_jobs where queue = $1 order by id limit $2`, queue, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// RestoreFailedJob puts a failed job back into failed_jobs after a retry
// that took it out couldn't push it onto its queue.
func (s *Store) RestoreFailedJob(ctx context.Context, jobID, connection, queue string, payload []byte, message string, failedAt time.Time) error {
	_, err := s.exec(ctx, `
		insert into failed_jobs (job_id, connection, queue, payload, error, failed_at) values ($1, $2, $3, $4, $5, $6)
		on conflict (job_id) do nothing`,
		jobID, connection, queue, string(payload), message, failedAt.UTC())

	return err
}

// ScheduleRun is the last run of a scheduled task.
type ScheduleRun struct {
	Task       string    `json:"task"`
	Expression string    `json:"expression"`
	FinishedAt time.Time `json:"finishedAt"`
	DurationMS int64     `json:"durationMs"`
	Succeeded  bool      `json:"succeeded"`
	// Error is the first line of the last run's error, addresses redacted
	// by the caller; empty after a success.
	Error        string     `json:"error"`
	LastFailedAt *time.Time `json:"lastFailedAt"`
}

// RecordScheduleRun keeps a task's last run (one row per task).
func (s *Store) RecordScheduleRun(ctx context.Context, run ScheduleRun) error {
	var failedAt any
	if !run.Succeeded {
		failedAt = run.FinishedAt.UTC()
	}
	_, err := s.exec(ctx, `
		insert into schedule_runs (task, expression, finished_at, duration_ms, succeeded, error, last_failed_at)
		values ($1, $2, $3, $4, $5, $6, $7)
		on conflict (task) do update set expression = excluded.expression, finished_at = excluded.finished_at,
			duration_ms = excluded.duration_ms, succeeded = excluded.succeeded, error = excluded.error,
			last_failed_at = coalesce(excluded.last_failed_at, schedule_runs.last_failed_at)`,
		run.Task, run.Expression, run.FinishedAt.UTC(), run.DurationMS, run.Succeeded, text(run.Error), failedAt)

	return err
}

// ScheduleRuns returns every task's last run, by task name.
func (s *Store) ScheduleRuns(ctx context.Context) (map[string]ScheduleRun, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select task, expression, finished_at, duration_ms, succeeded, coalesce(error, ''), last_failed_at from schedule_runs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	runs := map[string]ScheduleRun{}
	for rows.Next() {
		var r ScheduleRun
		var failed sql.NullTime
		if err := rows.Scan(&r.Task, &r.Expression, &r.FinishedAt, &r.DurationMS, &r.Succeeded, &r.Error, &failed); err != nil {
			return nil, err
		}
		r.FinishedAt = r.FinishedAt.UTC()
		r.LastFailedAt = nullTime(failed)
		runs[r.Task] = r
	}

	return runs, rows.Err()
}

// AdminCounts are the headline numbers and the warnings of the admin
// overview.
type AdminCounts struct {
	Sources        int64 `json:"sources"`
	FailingSources int64 `json:"failingSources"`
	ActiveLabels   int64 `json:"activeLabels"`
	OpenReports    int64 `json:"openReports"`
	People         int64 `json:"people"`
	Paid           int64 `json:"paid"`
	EvalEntries    int64 `json:"evalEntries"`
	// Cost is what model calls cost since costSince (the costs page's
	// window), in dollars; Unpriced counts calls without a known price.
	Cost     float64 `json:"cost"`
	Unpriced int64   `json:"unpriced"`
	// FailedRefunds are duplicate payments whose refund Mollie refused (the
	// hourly check tries again). DuplicateSubscriptions are second live
	// subscriptions of one person flagged (and ended) in the last 7 days.
	FailedRefunds          int64 `json:"failedRefunds"`
	DuplicateSubscriptions int64 `json:"duplicateSubscriptions"`
	// DigestsFailedToday failed since midnight UTC.
	DigestsFailedToday int64 `json:"digestsFailedToday"`
}

// AdminCounts counts what the overview shows, in one round trip.
func (s *Store) AdminCounts(ctx context.Context, now, costSince time.Time) (AdminCounts, error) {
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var c AdminCounts
	err := s.db(ctx).QueryRowContext(ctx, `
		select
			(select count(*) from sources),
			(select count(*) from sources where health = 'failing'),
			(select count(*) from labels where active),
			(select count(*) from reports where status = 'open'),
			(select count(*) from users),
			(select count(*) from users u where `+planNow("$1")+` = 'paid'),
			(select count(*) from eval_entries),
			(select coalesce(sum(cost), 0)::float8 from ai_calls where at >= $2), -- from ai_calls_at_index alone
			(select count(*) from ai_calls where at >= $2 and cost is null and error is null),
			(select count(*) from billing_duplicates where refund_error is not null),
			(select count(*) from billing_duplicates where kind = 'subscription' and created_at >= $3),
			(select count(*) from digest_sends where status = 'failed' and updated_at >= $4)`,
		now, costSince, now.Add(-7*24*time.Hour), today).
		Scan(&c.Sources, &c.FailingSources, &c.ActiveLabels, &c.OpenReports, &c.People, &c.Paid, &c.EvalEntries,
			&c.Cost, &c.Unpriced, &c.FailedRefunds, &c.DuplicateSubscriptions, &c.DigestsFailedToday)

	return c, err
}
