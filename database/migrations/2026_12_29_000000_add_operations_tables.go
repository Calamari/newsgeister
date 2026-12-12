package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 8b, operations:
//
//   - email_bounces: addresses (their keyed hash only) a provider reported
//     as a hard bounce or a spam complaint. A bounce outranks a complaint.
//   - mail_webhook_deliveries: the IDs of the providers' webhook calls
//     already taken, so a replayed or retried call does nothing twice.
//   - mail_stats_daily: emails handed to the provider, bounces and
//     complaints per UTC day, for the overview's rates and the metrics.
//   - monitor_alerts: the overview warnings monitor:check has seen, and
//     when it last emailed the admins about each.
//   - backup_runs: each backup and restore test, and how it went.
func addOperationsTables(ctx context.Context) error {
	for _, statement := range []string{
		`create table email_bounces (
			email_hmac bytea primary key,
			kind text not null check (kind in ('bounce', 'complaint')),
			provider text not null,
			first_at timestamp(0) without time zone not null,
			last_at timestamp(0) without time zone not null,
			events integer not null default 1
		)`,
		`create table mail_webhook_deliveries (
			provider text not null,
			delivery_id text not null,
			received_at timestamp(0) without time zone not null,
			primary key (provider, delivery_id)
		)`,
		`create index mail_webhook_deliveries_received_index on mail_webhook_deliveries (received_at)`,
		`create table mail_stats_daily (
			day date primary key,
			sent bigint not null default 0,
			bounced bigint not null default 0,
			complained bigint not null default 0
		)`,
		`create table monitor_alerts (
			key text primary key,
			text text not null,
			active boolean not null,
			since timestamp(0) without time zone not null,
			notified_at timestamp(0) without time zone,
			episode_notified boolean not null default false,
			cleared_at timestamp(0) without time zone
		)`,
		`create table backup_runs (
			id bigserial primary key,
			kind text not null check (kind in ('backup', 'restore-test')),
			started_at timestamp(0) without time zone not null,
			finished_at timestamp(0) without time zone,
			ok boolean,
			object text,
			bytes bigint,
			details text,
			error text
		)`,
		`create index backup_runs_kind_index on backup_runs (kind, started_at desc)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
