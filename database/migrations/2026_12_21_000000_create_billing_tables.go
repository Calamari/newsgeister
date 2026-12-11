package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 6 (plans and billing, architecture §2 and §9):
//
//   - billing_customers: the one Stripe customer of a person, created by
//     the app when they first start Checkout, never from a webhook. A
//     webhook reaches a person only through this table.
//   - billing_subscriptions: each Stripe subscription as Stripe last
//     reported it (the app fetches it from Stripe on every event, so the
//     order events arrive in doesn't matter). users.plan is derived from
//     these rows.
//   - stripe_events: the webhook events already taken, by Stripe's event
//     id, so a redelivered event is processed once; with the customer, so
//     an event whose job was lost is picked up again by the hourly check.
//
// Both billing tables refuse the deletion of their person (on delete
// restrict): deleting an account must go through billing.CloseAccount,
// which ends the subscription at Stripe first (phase 8).
func createBillingTables(ctx context.Context) error {
	for _, statement := range []string{
		`create table billing_customers (
			user_id bigint primary key references users (id) on delete restrict,
			stripe_customer_id text not null unique,
			created_at timestamp(6) without time zone not null
		)`,

		`create table billing_subscriptions (
			id bigserial primary key,
			user_id bigint not null references users (id) on delete restrict,
			stripe_subscription_id text not null unique,
			stripe_customer_id text not null,
			status text not null,
			price_id text,
			interval text,
			current_period_end timestamp(6) without time zone,
			cancel_at_period_end boolean not null default false,
			cancel_at timestamp(6) without time zone,
			created_at timestamp(6) without time zone not null,
			updated_at timestamp(6) without time zone not null
		)`,
		`create index billing_subscriptions_user_index on billing_subscriptions (user_id)`,
		// The hourly check for subscriptions that should have ended.
		`create index billing_subscriptions_paid_end_index on billing_subscriptions
			((coalesce(cancel_at, current_period_end)))
			where status in ('active', 'trialing', 'past_due')`,

		`create table stripe_events (
			id text primary key,
			type text not null,
			stripe_customer_id text,
			received_at timestamp(6) without time zone not null,
			processed_at timestamp(6) without time zone
		)`,
		`create index stripe_events_received_index on stripe_events (received_at)`,
		`create index stripe_events_unprocessed_index on stripe_events (received_at) where processed_at is null`,

		`create index users_plan_paid_index on users (id) where plan = 'paid'`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
