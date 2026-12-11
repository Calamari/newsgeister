package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The admin's jobs panel counted running jobs from a B-tree index on
// jobs.reserved_at. A worker sets reserved_at when it takes a job and
// renews it every 15 seconds; with reserved_at in a B-tree index none of
// those updates could be HOT, and the worker's throughput fell by about
// a seventh (docs/planning/results/phase-07a-admin-mail.md).
//
// Now reserved_at is only in a BRIN index, which PostgreSQL (16 and
// later) keeps up to date without giving up HOT updates: it points the
// count at the few pages where a reservation was renewed within the
// lease. jobs_delayed_index stays: a job pushed without a delay never
// enters it.
//
// The new index is built before the old one goes, in the migration's
// transaction, which keeps workers from writing to jobs for that moment:
// jobs holds only the jobs not yet done, and the index took 26 ms over
// 105,000 of them. Building it concurrently instead deadlocks with migrate's own
// lock, whose transaction keeps a snapshot that a concurrent build waits
// for.
func reworkAdminJobsIndexes(ctx context.Context) error {
	for _, statement := range []string{
		`create index if not exists jobs_reserved_brin on jobs using brin (reserved_at) with (pages_per_range = 4, autosummarize = on)`,
		`drop index if exists jobs_reserved_index`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
