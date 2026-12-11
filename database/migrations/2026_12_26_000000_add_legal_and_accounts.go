package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 8a (launch readiness: legal pages, accounts, limits, content rules):
//
//   - users.terms_version and terms_accepted_at: the version of the terms a
//     person accepted, and when (sign-up and the banner after a change);
//     users.deletion_requested_at: set when the person asks for deletion,
//     so nothing signs them in again before the job has run.
//   - data_exports: one row per export ("Download my data"), its ZIP on
//     the exports disk until expires_at.
//   - account_tombstones: what is left of a deleted account: nothing about
//     the person, only when it was deleted and until when its receipts are
//     kept for the books. billing_receipts and billing_customers point to
//     it instead of the person.
//   - handle_reservations.user_id may be null: a deleted account's handle
//     stays blocked for everyone (domain.RetainDeletedHandles).
//   - reports gains what Art. 16 and 17 DSA ask of a notice and a
//     decision, and report_events keeps each report's history; a report
//     may be of a page (target "page") with its location only.
//   - items.tdm_reserved and sources.tdm_reserved_at: a text and data
//     mining reservation (§ 44b UrhG, TDMRep) was found; the item's text
//     isn't stored and no model reads it (ADR 0009).
//   - indexes for the foreign keys to users that deleting an account
//     scanned without one.
func addLegalAndAccounts(ctx context.Context) error {
	for _, statement := range []string{
		`alter table users
			add column terms_version text,
			add column terms_accepted_at timestamp(0) without time zone,
			add column deletion_requested_at timestamp(0) without time zone`,

		`create table data_exports (
			id bigserial primary key,
			user_id bigint not null references users (id) on delete cascade,
			status text not null default 'pending' check (status in ('pending', 'ready', 'failed')),
			path text,
			size bigint,
			error text,
			created_at timestamp(0) without time zone not null,
			ready_at timestamp(0) without time zone,
			expires_at timestamp(0) without time zone
		)`,
		`create index data_exports_user_index on data_exports (user_id, created_at)`,
		`create index data_exports_expires_index on data_exports (expires_at) where expires_at is not null`,

		`create table account_tombstones (
			id bigserial primary key,
			deleted_at timestamp(0) without time zone not null,
			receipts_retained_until timestamp(0) without time zone
		)`,
		`alter table billing_receipts add column tombstone_id bigint references account_tombstones (id) on delete set null`,
		`create index billing_receipts_tombstone_index on billing_receipts (tombstone_id) where tombstone_id is not null`,
		`alter table billing_customers add column tombstone_id bigint references account_tombstones (id) on delete set null`,
		`create index billing_customers_tombstone_index on billing_customers (tombstone_id) where tombstone_id is not null`,

		`alter table handle_reservations alter column user_id drop not null`,
		`create index handle_reservations_user_index on handle_reservations (user_id) where user_id is not null`,
		`create index handle_reservations_until_index on handle_reservations (reserved_until)`,
		`create index label_requests_user_index on label_requests (user_id)`,
		`create index eval_flags_user_index on eval_flags (user_id) where user_id is not null`,

		`alter table reports
			add column location text not null default '',
			add column explanation text not null default '',
			add column reporter_name text,
			add column reporter_email text,
			add column good_faith boolean not null default false,
			add column basis text check (basis in ('law', 'terms')),
			add column ground text,
			add column statement text,
			add column automated boolean not null default false,
			add column author_notified_at timestamp(0) without time zone,
			add column reporter_notified_at timestamp(0) without time zone,
			add column objection text,
			add column objected_at timestamp(0) without time zone,
			add column objection_outcome text check (objection_outcome in ('upheld', 'reversed')),
			add column objection_decided_at timestamp(0) without time zone,
			add column objection_decided_by bigint references users (id) on delete set null`,
		// A notice may name a page only (a guest's report of a public page).
		`alter table reports drop constraint reports_target_check,
			add constraint reports_target_check check (target in ('note', 'comment', 'page'))`,
		`create index reports_objection_decided_by_index on reports (objection_decided_by) where objection_decided_by is not null`,
		`create index reports_objected_index on reports (objected_at) where objected_at is not null and objection_decided_at is null`,
		`create index reports_handled_at_index on reports (handled_at) where handled_at is not null`,
		`create table report_events (
			id bigserial primary key,
			report_id bigint not null references reports (id) on delete cascade,
			kind text not null,
			actor_id bigint references users (id) on delete set null,
			note text not null default '',
			created_at timestamp(0) without time zone not null
		)`,
		`create index report_events_report_index on report_events (report_id, id)`,
		`create index report_events_actor_index on report_events (actor_id) where actor_id is not null`,

		`alter table items add column tdm_reserved boolean not null default false`,
		`alter table sources add column tdm_reserved_at timestamp(0) without time zone, add column tdm_policy text`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
