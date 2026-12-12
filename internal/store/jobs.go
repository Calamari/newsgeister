package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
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
// It reads no payload, and leaves a worker's updates of a job HOT (no
// B-tree index holds reserved_at): the totals come from
// jobs_queue_id_index; the running jobs from jobs_reserved_brin, a BRIN
// index on reserved_at, which points at the few pages where a worker
// renewed a reservation within the lease; the delayed jobs from
// jobs_delayed_index (a job due later was dispatched with a delay or
// released with a backoff: its available_at is after its created_at, and
// no worker holds it). Waiting is the rest. The oldest waiting job is the
// queue's lowest id that waits, which is the one a worker takes next; its
// age counts from when it became due.
func (s *Store) QueueCounts(ctx context.Context, now time.Time, lease time.Duration) ([]QueueCounts, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with totals as (
			select queue, count(*) as n from jobs group by queue
		), running as (
			select queue, count(*) as n from jobs where reserved_at > $2 group by queue
		), delayed as (
			select queue, count(*) as n from jobs where available_at > created_at and available_at > $1 group by queue
		), j as (
			select t.queue, coalesce(r.n, 0) as running, coalesce(d.n, 0) as delayed,
				t.n - coalesce(r.n, 0) - coalesce(d.n, 0) as waiting,
				-- The range on queue makes the order (queue, id), which only
				-- jobs_queue_id_index gives: with queue = the planner may
				-- walk jobs_pkey instead, through every queue's jobs.
				(select o.available_at from jobs o
					where o.queue >= t.queue and o.queue <= t.queue
						and ((o.reserved_at is null and o.available_at <= $1) or o.reserved_at <= $2)
					order by o.queue, o.id limit 1) as oldest
			from totals t left join running r on r.queue = t.queue left join delayed d on d.queue = t.queue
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

// LastFailedJob is the highest failed_jobs row id of a queue, 0 when it
// has none. "Retry all" retries up to the row that was last when it
// started: a retried job that fails again comes back under a higher id,
// and must wait for the next press.
func (s *Store) LastFailedJob(ctx context.Context, queue string) (int64, error) {
	var last int64
	err := s.db(ctx).QueryRowContext(ctx, `select coalesce(max(id), 0) from failed_jobs where queue = $1`, queue).Scan(&last)

	return last, err
}

// FailedJobRef is a failed job's row id and job ID.
type FailedJobRef struct {
	ID    int64
	JobID string
}

// FailedJobsBetween lists a queue's failed jobs with a row id after after
// and up to upTo, oldest first: one page of "Retry all", which passes the
// last id of the page before as after, so no row is read twice.
func (s *Store) FailedJobsBetween(ctx context.Context, queue string, after, upTo int64, limit int) ([]FailedJobRef, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, job_id from failed_jobs
		where queue = $1 and id > $2 and id <= $3
		order by id limit $4`,
		queue, after, upTo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	refs := []FailedJobRef{}
	for rows.Next() {
		var r FailedJobRef
		if err := rows.Scan(&r.ID, &r.JobID); err != nil {
			return nil, err
		}
		refs = append(refs, r)
	}

	return refs, rows.Err()
}

// ErrOtherConnection is a failed job of a queue connection other than
// the jobs table: RetryFailedJob can't put it back.
var ErrOtherConnection = errors.New("store: the failed job belongs to another queue connection than the jobs table")

// RetriedJob is a failed job that RetryFailedJob put back.
type RetriedJob struct {
	JobID string
	Name  string
	Queue string
}

// RetryFailedJob moves the failed job back into the jobs table, due now,
// with a fresh dispatch time and no attempts, as the queue's own retry
// does. found is false, with no error, when there is no such failed job
// (anymore).
//
// The move is one statement: the failed_jobs row is deleted and the jobs
// row inserted together or not at all, so a job is never lost between
// the two, nor pushed twice when two admins press Retry at once (the
// second delete finds no row). connection is the name of the queue
// connection that uses the jobs table; a job of another connection is
// ErrOtherConnection.
func (s *Store) RetryFailedJob(ctx context.Context, jobID, connection string, now time.Time) (job RetriedJob, found bool, err error) {
	var conn, payload string
	err = s.db(ctx).QueryRowContext(ctx,
		`select connection, queue, payload from failed_jobs where job_id = $1`, jobID).Scan(&conn, &job.Queue, &payload)
	if isNoRows(err) {
		return job, false, nil
	}
	if err != nil {
		return job, false, err
	}
	if conn != connection {
		return job, false, fmt.Errorf("%w: %s", ErrOtherConnection, conn)
	}
	job.JobID = jobID
	redispatched, name, err := Redispatch(payload, now)
	if err != nil {
		return job, false, err
	}
	job.Name = name

	// The payload must still be the one read: a job that ran and failed
	// again in between is a new failure, for the next press. An item job
	// that failed for good had failed its item, which it would then leave
	// alone: the item goes back to the state the job starts from, in the
	// same statement, as with `scoring:backfill --item`.
	itemID, step := failedItemOf(name, payload)
	err = s.db(ctx).QueryRowContext(ctx, `
		with taken as (
			delete from failed_jobs where job_id = $1 and payload = $2 returning queue
		), pushed as (
			insert into jobs (queue, payload, attempts, available_at, created_at)
			select queue, $3, 0, $4, $4 from taken
			returning queue
		), revived as (
			update items i set `+strings.ReplaceAll(runAgainSet, "$2", "$4")+`
			where i.id = $5 and i.state = 'failed' and exists (select from taken)
				and (($6 = 'enrichment' and i.failed_step = 'enrichment') or ($6 = 'fetch' and i.failed_step is null))
			returning i.id
		)
		select queue from pushed`,
		jobID, payload, redispatched, now.UTC(), itemID, step).Scan(&job.Queue)
	if isNoRows(err) {
		return job, false, nil
	}

	return job, err == nil, err
}

// Redispatch sets the dispatch time of a queued job's payload to now and
// returns the job's name. Everything else stays as it was, in its order:
// the payload's own keys first, so that jobName still finds "job" before
// the job's data.
func Redispatch(payload string, now time.Time) (string, string, error) {
	dec := jsontext.NewDecoder(strings.NewReader(payload))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out)
	invalid := func(err error) (string, string, error) {
		return "", "", fmt.Errorf("store: the failed job's payload isn't a queued job: %w", err)
	}
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return invalid(errors.Join(err, errors.New("not an object")))
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return invalid(err)
	}
	name, dispatched := "", false
	for dec.PeekKind() != '}' {
		token, err := dec.ReadToken()
		if err != nil {
			return invalid(err)
		}
		key := token.String()
		value, err := dec.ReadValue()
		if err != nil {
			return invalid(err)
		}
		switch key {
		case "dispatched_at":
			value, dispatched = jsontext.Value(strconv.FormatInt(now.Unix(), 10)), true
		case "job":
			if value.Kind() == '"' {
				var s string
				if err := json.Unmarshal(value, &s); err == nil {
					name = s
				}
			}
		}
		if err := enc.WriteToken(jsontext.String(key)); err != nil {
			return invalid(err)
		}
		if err := enc.WriteValue(value); err != nil {
			return invalid(err)
		}
	}
	if !dispatched {
		if err := errors.Join(enc.WriteToken(jsontext.String("dispatched_at")), enc.WriteToken(jsontext.Int(now.Unix()))); err != nil {
			return invalid(err)
		}
	}
	if _, err := dec.ReadToken(); err != nil {
		return invalid(err)
	}
	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return invalid(err)
	}

	return strings.TrimSuffix(out.String(), "\n"), name, nil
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
	// window), in dollars (the overview fills it from AICost); Unpriced
	// counts calls without a known price.
	Cost     float64 `json:"cost"`
	Unpriced int64   `json:"unpriced"`
	// FailedRefunds are duplicate payments whose refund Mollie refused (the
	// hourly check tries again). DuplicateSubscriptions are second live
	// subscriptions of one person flagged (and ended) in the last 7 days.
	FailedRefunds          int64 `json:"failedRefunds"`
	DuplicateSubscriptions int64 `json:"duplicateSubscriptions"`
	// DigestsFailed24h failed in the last 24 hours.
	DigestsFailed24h int64 `json:"digestsFailed24h"`
	// WaitingDeletions are accounts whose deletion was asked for more
	// than 24 hours ago and that still exist.
	WaitingDeletions int64 `json:"waitingDeletions"`
	// LateReports are reports open for longer than the app's own target
	// for a decision (moderation.DecideWithin, which the overview passes).
	LateReports int64 `json:"lateReports"`
}

// AdminCounts counts what the overview shows, but the cost, in one round
// trip.
func (s *Store) AdminCounts(ctx context.Context, now, costSince time.Time, decideWithin time.Duration) (AdminCounts, error) {
	now = now.UTC()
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
			(select count(*) from ai_calls where at >= $2 and cost is null and error is null),
			(select count(*) from billing_duplicates where refund_error is not null),
			(select count(*) from billing_duplicates where kind = 'subscription' and created_at >= $3),
			(select count(*) from digest_sends where status = 'failed' and updated_at >= $4),
			(select count(*) from users where deletion_requested_at < $4),
			(select count(*) from reports where status = 'open' and created_at < $5)`,
		now, costSince.UTC(), now.Add(-7*24*time.Hour), now.Add(-24*time.Hour), now.Add(-decideWithin)).
		Scan(&c.Sources, &c.FailingSources, &c.ActiveLabels, &c.OpenReports, &c.People, &c.Paid, &c.EvalEntries,
			&c.Unpriced, &c.FailedRefunds, &c.DuplicateSubscriptions, &c.DigestsFailed24h, &c.WaitingDeletions, &c.LateReports)

	return c, err
}

// AICost is what model calls cost since since, in dollars: a sum over
// every call of the window (some 10,000 a day), from ai_calls_at_index
// alone. The overview caches it for a minute.
func (s *Store) AICost(ctx context.Context, since time.Time) (float64, error) {
	var cost float64
	err := s.db(ctx).QueryRowContext(ctx, `select coalesce(sum(cost), 0)::float8 from ai_calls where at >= $1`, since.UTC()).Scan(&cost)

	return cost, err
}
