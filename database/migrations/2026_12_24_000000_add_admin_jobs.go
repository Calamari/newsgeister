package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The admin's jobs panel and overview (/admin/jobs, /admin):
//
//   - jobs.started_at: when the attempt now running began. The worker
//     renews reserved_at every 15 s while a job runs, so reserved_at alone
//     can't say how long it has run. A trigger copies reserved_at when a
//     worker takes the job (the reservation raises attempts); renewals and
//     releases don't fire it. One assignment per attempt, nothing else.
//   - schedule_runs: the last run of each scheduled task, written by a
//     listener when the task finishes (Laravel Go doesn't keep them).
//   - failed_jobs by failed_at, and failed digest sends by when they
//     failed, so "in the last 24 hours" and "today" are index reads.
func addAdminJobs(ctx context.Context) error {
	for _, statement := range []string{
		`alter table jobs add column if not exists started_at timestamp(6) without time zone`,
		`create or replace function jobs_set_started_at() returns trigger language plpgsql as $$
		begin
			new.started_at := new.reserved_at;
			return new;
		end $$`,
		`drop trigger if exists jobs_started_at on jobs`,
		`create trigger jobs_started_at before update of attempts on jobs
			for each row when (new.attempts > old.attempts and new.reserved_at is not null)
			execute function jobs_set_started_at()`,
		`create table if not exists schedule_runs (
			task text primary key,
			expression text not null,
			finished_at timestamp(6) without time zone not null,
			duration_ms bigint not null,
			succeeded boolean not null,
			error text,
			last_failed_at timestamp(6) without time zone
		)`,
		`create index if not exists failed_jobs_failed_at_index on failed_jobs (failed_at)`,
		`create index if not exists digest_sends_failed_index on digest_sends (updated_at) where status = 'failed'`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
