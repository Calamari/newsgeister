package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The fixes of the Mollie build's review.
//
//   - users.plan_paid_through: when the paid plan the payments give ends (a
//     copy of billing_customers.plan_paid_through, written in the sync's
//     transaction). The plan is worked out from it, plan_override and the
//     clock whenever it is read, so it ends on time even when Mollie can't
//     be asked or billing is switched off; users.plan is a cache of it.
//   - billing_customers gets an id of its own, so a customer can outlive
//     the person's link: closing the account sets closed_at and clears
//     user_id (a tombstone). A payment that still arrives for a closed
//     customer is refunded in full. intent_version counts the person's
//     cancellations, so a subscription made while one happened is ended
//     again; return_synced_payment_id is the checkout whose return was
//     already synced; email_sync_needed marks a Mollie customer whose email
//     is behind; mandate_invalid marks a live subscription whose payment
//     method no longer works.
//   - The payments, subscriptions and refund records keep their rows when
//     an account is closed; their user_id is cleared then.
//   - billing_subscriptions.ended_by says who ended a subscription: the
//     person, the app (after the grace, a duplicate, a closed account), or
//     nobody of ours (Mollie, after the bank declined).
//   - billing_duplicates also records the other refunds the app makes (a
//     payment-method check, a payment after the account was closed).
//   - billing_events.queued_at (when a job for the payment was queued and
//     hasn't started) replaces looking for a waiting job in the jobs
//     table; unknown_until remembers ids Mollie doesn't know.
//   - billing_receipts.mail_queued_at: the receipt mail was queued; the
//     hourly check queues the ones that weren't. New receipts default to
//     the small business rule, as the setting does.
func addBillingMollieReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table users add column plan_paid_through timestamp(6) without time zone`,
		`update users u set plan_paid_through = c.plan_paid_through from billing_customers c where c.user_id = u.id`,

		`alter table billing_customers drop constraint billing_customers_pkey`,
		`alter table billing_customers add column id bigserial primary key`,
		`alter table billing_customers alter column user_id drop not null`,
		`alter table billing_customers add constraint billing_customers_user_unique unique (user_id)`,
		`alter table billing_customers
			add column closed_at timestamp(6) without time zone,
			add column intent_version bigint not null default 0,
			add column return_synced_payment_id text,
			add column email_sync_needed boolean not null default false,
			add column mandate_invalid boolean not null default false`,
		`create index billing_customers_email_sync_index on billing_customers (user_id) where email_sync_needed`,

		`alter table billing_payments alter column user_id drop not null`,
		`alter table billing_subscriptions alter column user_id drop not null`,
		`alter table billing_subscriptions add column ended_by text check (ended_by in ('person', 'app'))`,
		// Before this, only the person and the app ended subscriptions as
		// far as the app knew.
		`update billing_subscriptions set ended_by = 'person' where status in ('canceled', 'completed')`,
		`alter table billing_duplicates alter column user_id drop not null`,
		`alter table billing_duplicates drop constraint billing_duplicates_kind_check`,
		`alter table billing_duplicates add constraint billing_duplicates_kind_check
			check (kind in ('payment', 'subscription', 'method', 'closed'))`,
		`alter table billing_duplicates alter column kept_object_id drop not null`,

		`alter table billing_events
			add column queued_at timestamp(6) without time zone,
			add column unknown_until timestamp(6) without time zone`,

		`alter table billing_receipts add column mail_queued_at timestamp(6) without time zone`,
		`update billing_receipts set mail_queued_at = created_at`,
		`create index billing_receipts_unmailed_index on billing_receipts (created_at) where mail_queued_at is null`,
		`alter table billing_receipts alter column tax_mode set default 'small_business'`,
		`create index billing_receipts_paid_index on billing_receipts (paid_at)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
