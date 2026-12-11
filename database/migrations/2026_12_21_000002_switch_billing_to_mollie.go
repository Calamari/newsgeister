package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Billing moves from Stripe to Mollie (ADR 0008). The tables become
// provider-neutral; there is no production data, so the Stripe rows go.
//
//   - billing_customers: provider and provider_customer_id (was
//     stripe_customer_id), the dashboard link Mollie gave when the
//     customer was made, and where the person stands as the last sync
//     worked it out from the payments: paid_until (the end of the last
//     period paid for), past_due_since and grace_ends (a failed or
//     charged-back payment), plan_paid_through (when the plan stops being
//     paid if nothing else happens), and the payment method's summary.
//   - billing_subscriptions: Mollie's subscriptions (they charge on a
//     mandate; the app makes them after the first payment), with the first
//     payment each was made for.
//   - billing_payments: every payment of a person, with the period it paid
//     for and the VAT worked out once, from the country evidence it had
//     when first counted.
//   - billing_receipts: the receipts the app sends for each paid payment,
//     numbered without gaps from billing_receipt_numbers (one row, taken
//     with a row lock in the transaction that writes the receipt). They
//     outlive the account (bookkeeping), so the person's link is set null
//     on deletion and the receipt keeps the email and amounts it was sent
//     with.
//   - billing_events (was stripe_events): the webhook calls by object id.
//     Mollie calls again for the same payment on each change, so a call is
//     never "done" for good: deliveries counts the calls and processed the
//     ones whose job finished.
//   - billing_duplicates: payments and subscriptions the app refunded or
//     ended because the person paid twice.
func switchBillingToMollie(ctx context.Context) error {
	for _, statement := range []string{
		`delete from billing_duplicates`,
		`delete from billing_subscriptions`,
		`delete from billing_customers`,
		`delete from stripe_events`,

		`alter table billing_customers rename column stripe_customer_id to provider_customer_id`,
		`alter table billing_customers drop constraint billing_customers_stripe_customer_id_key`,
		`alter table billing_customers
			add column provider text not null default 'mollie',
			add column dashboard_url text,
			add column paid_until timestamp(6) without time zone,
			add column past_due_since timestamp(6) without time zone,
			add column grace_ends timestamp(6) without time zone,
			add column plan_paid_through timestamp(6) without time zone,
			add column payment_method text`,
		`alter table billing_customers alter column provider drop default`,
		`alter table billing_customers add constraint billing_customers_provider_customer_unique unique (provider, provider_customer_id)`,
		// The hourly check: people whose paid plan ran out, or whose grace
		// ended with a subscription still charging.
		`create index billing_customers_paid_through_index on billing_customers (plan_paid_through)`,
		`create index billing_customers_grace_ends_index on billing_customers (grace_ends) where grace_ends is not null`,

		`drop index billing_subscriptions_paid_end_index`,
		`alter table billing_subscriptions rename column stripe_subscription_id to provider_subscription_id`,
		`alter table billing_subscriptions rename column stripe_customer_id to provider_customer_id`,
		`alter table billing_subscriptions drop constraint billing_subscriptions_stripe_subscription_id_key`,
		`alter table billing_subscriptions
			drop column price_id,
			drop column current_period_end,
			drop column cancel_at_period_end,
			drop column cancel_at,
			add column provider text not null,
			add column amount_cents bigint not null,
			add column currency text not null,
			add column mandate_id text,
			add column start_date date,
			add column next_payment_date date,
			add column canceled_at timestamp(6) without time zone,
			add column first_payment_id text,
			add column provider_created_at timestamp(6) without time zone not null`,
		`alter table billing_subscriptions add constraint billing_subscriptions_provider_unique unique (provider, provider_subscription_id)`,

		`create table billing_payments (
			id bigserial primary key,
			user_id bigint not null references users (id) on delete restrict,
			provider text not null,
			provider_payment_id text not null,
			provider_customer_id text not null,
			provider_subscription_id text,
			sequence_type text not null,
			purpose text,
			interval text,
			status text not null,
			amount_cents bigint not null,
			currency text not null,
			refunded_cents bigint not null default 0,
			charged_back_cents bigint not null default 0,
			method text,
			mandate_id text,
			provider_created_at timestamp(6) without time zone not null,
			paid_at timestamp(6) without time zone,
			failed_at timestamp(6) without time zone,
			charged_back_at timestamp(6) without time zone,
			period_start timestamp(6) without time zone,
			period_end timestamp(6) without time zone,
			vat_country text,
			vat_evidence text,
			vat_rate_basis_points bigint,
			net_cents bigint,
			tax_cents bigint,
			created_at timestamp(6) without time zone not null,
			updated_at timestamp(6) without time zone not null,
			unique (provider, provider_payment_id)
		)`,
		`create index billing_payments_user_index on billing_payments (user_id, provider_created_at)`,

		`create table billing_receipt_numbers (
			id integer primary key check (id = 1),
			last bigint not null
		)`,
		`insert into billing_receipt_numbers (id, last) values (1, 0)`,
		`create table billing_receipts (
			id bigserial primary key,
			number bigint not null unique,
			user_id bigint references users (id) on delete set null,
			provider text not null,
			provider_payment_id text not null,
			email text not null,
			amount_cents bigint not null,
			currency text not null,
			net_cents bigint not null,
			tax_cents bigint not null,
			vat_rate_basis_points bigint not null,
			vat_country text not null,
			vat_evidence text not null,
			interval text not null,
			period_start timestamp(6) without time zone not null,
			period_end timestamp(6) without time zone not null,
			paid_at timestamp(6) without time zone not null,
			created_at timestamp(6) without time zone not null,
			unique (provider, provider_payment_id)
		)`,
		`create index billing_receipts_user_index on billing_receipts (user_id, number)`,

		`alter table stripe_events rename to billing_events`,
		`alter index stripe_events_pkey rename to billing_events_pkey`,
		`drop index stripe_events_received_index`,
		`drop index stripe_events_unprocessed_index`,
		`drop index stripe_events_customer_unprocessed_index`,
		`alter table billing_events drop column stripe_customer_id`,
		`alter table billing_events rename column type to kind`,
		`alter table billing_events
			add column provider text not null,
			add column deliveries integer not null default 1,
			add column processed integer not null default 0`,
		`create index billing_events_received_index on billing_events (received_at)`,
		`create index billing_events_unprocessed_index on billing_events (received_at) where processed < deliveries`,

		`drop table billing_duplicates`,
		`create table billing_duplicates (
			id bigserial primary key,
			user_id bigint not null references users (id) on delete restrict,
			provider text not null,
			provider_customer_id text not null,
			kind text not null check (kind in ('payment', 'subscription')),
			provider_object_id text not null,
			kept_object_id text not null,
			refund_payment_id text,
			refund_cents bigint,
			refund_currency text,
			refund_error text,
			created_at timestamp(6) without time zone not null,
			updated_at timestamp(6) without time zone not null,
			unique (provider, provider_object_id)
		)`,
		`create index billing_duplicates_user_index on billing_duplicates (user_id)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
