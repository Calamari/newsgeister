package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 7 (morning digest):
//
//   - digest_settings: one row per person once they answered the stream's
//     offer or saved the Settings section, so no row means "not asked
//     yet". The digest is off unless enabled. minute is the local time
//     (minutes after midnight), timezone an IANA name. next_digest_at (UTC)
//     and next_digest_day (the local day it belongs to) are the next due
//     digest, null while it is off; the scheduler finds due people through
//     the partial index. suppressed_* record why the app turned it off
//     (a hard bounce or complaint, phase 8).
//   - digest_sends: one row per person and local day, whatever became of
//     it (queued for the worker, sent, skipped and why, failed). The
//     scheduler inserts it as queued when it claims the person; the unique
//     key is what makes a second scheduler, a retry or a concurrent job
//     send nothing twice. covers_until is how far the stories it looked at
//     reach: the next digest starts there.
//   - items.ready_at: when the item became ready, the digest's "new since
//     the last one". Items made ready before this migration have none and
//     count from their creation.
func createDigestTables(ctx context.Context) error {
	for _, statement := range []string{
		`create table digest_settings (
			user_id bigint primary key references users (id) on delete cascade,
			enabled boolean not null default false,
			minute smallint not null default 420 check (minute between 0 and 1439),
			weekdays_only boolean not null default false,
			stories smallint not null default 7 check (stories between 1 and 20),
			timezone text not null,
			next_digest_at timestamp(6) without time zone,
			next_digest_day date,
			suppressed_reason text,
			suppressed_at timestamp(0) without time zone,
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null,
			check ((next_digest_at is null) = (next_digest_day is null)),
			check (enabled or next_digest_at is null)
		)`,
		`create index digest_settings_due_index on digest_settings (next_digest_at) where next_digest_at is not null`,

		`create table digest_sends (
			id bigserial primary key,
			user_id bigint not null references users (id) on delete cascade,
			local_date date not null,
			due_at timestamp(6) without time zone not null,
			status text not null check (status in ('queued', 'sent', 'skipped', 'failed')),
			reason text,
			stories smallint not null default 0,
			recommendations smallint not null default 0,
			attempts smallint not null default 0,
			covers_until timestamp(6) without time zone,
			error text,
			created_at timestamp(6) without time zone not null,
			updated_at timestamp(6) without time zone not null,
			sent_at timestamp(6) without time zone,
			unique (user_id, local_date)
		)`,
		`create index digest_sends_created_index on digest_sends (created_at)`,

		`alter table items add column ready_at timestamp(6) without time zone`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
