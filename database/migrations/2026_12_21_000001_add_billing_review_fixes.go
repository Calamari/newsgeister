package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The phase 6 review's fixes (docs/how-to/billing.md):
//
//   - billing_customers.sync_version: each sync reads Stripe outside any
//     transaction and writes only if no other sync wrote in between (it
//     reads Stripe again otherwise), so what stays is Stripe's latest
//     state without holding a lock while Stripe answers. synced_at and the
//     failure count drive the hourly sweeps: the daily re-sync of every
//     customer, and a per-customer back-off for one that keeps failing.
//   - checkout_returned_at: the person came back from Checkout; the Upgrade
//     buttons stay hidden for a while until the subscription is stored.
//   - stripe_events.attempts and retry_at: the same back-off for an event
//     whose job keeps failing.
//   - billing_duplicates: a second live subscription of one person, which
//     the app cancelled and refunded (or failed to refund), for the admin.
//   - users.plan_override: a paid plan set by hand with users:plan,
//     optionally until a date; it wins over Stripe while set. Paid plans set
//     by hand before become overrides, so the next sync keeps them.
func addBillingReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table billing_customers
			add column sync_version bigint not null default 0,
			add column synced_at timestamp(6) without time zone,
			add column sync_failures integer not null default 0,
			add column sync_retry_at timestamp(6) without time zone,
			add column checkout_returned_at timestamp(6) without time zone`,
		`create index billing_customers_synced_index on billing_customers (synced_at nulls first, user_id)`,

		`alter table stripe_events
			add column attempts integer not null default 0,
			add column retry_at timestamp(6) without time zone`,
		// The Upgrade buttons ask whether a person's Checkout is being
		// processed.
		`create index stripe_events_customer_unprocessed_index on stripe_events (stripe_customer_id)
			where processed_at is null`,

		`create table billing_duplicates (
			stripe_subscription_id text primary key,
			user_id bigint not null references users (id) on delete restrict,
			stripe_customer_id text not null,
			kept_subscription_id text not null,
			refund_invoice_id text,
			refund_amount bigint,
			refund_currency text,
			refund_error text,
			created_at timestamp(6) without time zone not null,
			updated_at timestamp(6) without time zone not null
		)`,
		`create index billing_duplicates_user_index on billing_duplicates (user_id)`,

		`alter table users
			add column plan_override text check (plan_override in ('paid')),
			add column plan_override_until timestamp(6) without time zone`,
		`update users set plan_override = 'paid' where plan = 'paid' and not exists (
			select from billing_subscriptions s
			where s.user_id = users.id and s.status in ('active', 'trialing', 'past_due'))`,
		`create index users_plan_override_until_index on users (plan_override_until) where plan_override is not null`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
