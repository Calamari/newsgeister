package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The phase 7 review's fixes to the morning digest:
//
//   - digest_sends gets an outbox. The job claims a queued digest, renders
//     it once and stores the rendered email (email, with an ID derived
//     from the row) as sending, with the impressions, in one transaction;
//     the delivery happens after the commit, with no transaction open, and
//     marks the row sent. A retry or the scheduler's sweep delivers the
//     stored email again under the same ID, which the provider takes as
//     its idempotency key. delivering_until is the lease of a delivery in
//     progress, so two jobs don't deliver at once. The email is cleared
//     once the row is sent or failed.
//   - digest_sends_open_index: the scheduler's lost-job and outbox sweeps
//     look only at queued and sending rows, a handful, instead of every
//     row of the last 48 hours.
//   - digest_link_hits: the story links' recent hits, so a burst from a
//     mail scanner (several links of one digest within seconds) doesn't
//     count as opens. Pruned after a day.
func addDigestReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table digest_sends drop constraint digest_sends_status_check`,
		`alter table digest_sends add constraint digest_sends_status_check
			check (status in ('queued', 'sending', 'sent', 'skipped', 'failed'))`,
		`alter table digest_sends add column email jsonb, add column delivering_until timestamp(6) without time zone`,
		`create index digest_sends_open_index on digest_sends (due_at) where status in ('queued', 'sending')`,
		`create table digest_link_hits (
			user_id bigint not null references users (id) on delete cascade,
			link bigint not null,
			at timestamp(6) without time zone not null
		)`,
		`create index digest_link_hits_index on digest_link_hits (user_id, link, at)`,
		`create index digest_link_hits_at_index on digest_link_hits (at)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
