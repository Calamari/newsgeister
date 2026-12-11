package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"app/internal/billing"
	"app/internal/domain"
)

// BillingCustomer returns the person's Stripe customer id.
func (s *Store) BillingCustomer(ctx context.Context, userID int64) (string, bool, error) {
	var id string
	err := s.db(ctx).QueryRowContext(ctx, `select stripe_customer_id from billing_customers where user_id = $1`, userID).Scan(&id)
	if isNoRows(err) {
		return "", false, nil
	}

	return id, err == nil, err
}

// AddBillingCustomer links a Stripe customer to the person unless they have
// one, and returns the one they have: a person keeps their first customer
// for good. (Two requests at once make the same customer anyway: its
// idempotency key is the person's.)
func (s *Store) AddBillingCustomer(ctx context.Context, userID int64, customerID string) (string, error) {
	if _, err := s.exec(ctx, `
		insert into billing_customers (user_id, stripe_customer_id, created_at) values ($1, $2, $3)
		on conflict do nothing`,
		userID, customerID, s.now(ctx)); err != nil {
		return "", err
	}
	id, _, err := s.BillingCustomer(ctx, userID)

	return id, err
}

// BillingSyncStart is what a sync needs before it reads Stripe: the
// customer and the version of what is stored.
type BillingSyncStart struct {
	CustomerID string
	Version    int64
}

// StartBillingSync returns the person's customer and the version of their
// stored subscriptions; ok is false for a person without a customer.
func (s *Store) StartBillingSync(ctx context.Context, userID int64) (start BillingSyncStart, ok bool, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `select stripe_customer_id, sync_version from billing_customers where user_id = $1`, userID).
		Scan(&start.CustomerID, &start.Version)
	if isNoRows(err) {
		return start, false, nil
	}

	return start, err == nil, err
}

// FinishBillingSync stores the subscriptions a sync read from Stripe, if no
// other sync wrote since start (ok false: read Stripe again), and sets the
// plan. It must run in a transaction: the version's row stays locked until
// it ends, so two syncs write one after the other, each only over what it
// had seen.
func (s *Store) FinishBillingSync(ctx context.Context, userID int64, start BillingSyncStart, subs []billing.Subscription) (ok bool, changed bool, plan domain.Plan, err error) {
	now := s.now(ctx)
	n, err := s.exec(ctx, `
		update billing_customers set sync_version = sync_version + 1, synced_at = $3, sync_failures = 0, sync_retry_at = null
		where user_id = $1 and sync_version = $2`, userID, start.Version, now)
	if err != nil || n == 0 {
		return false, false, "", err
	}
	if err := s.SaveSubscriptions(ctx, userID, subs); err != nil {
		return false, false, "", err
	}
	changed, plan, err = s.RefreshPlan(ctx, userID)

	return err == nil, changed, plan, err
}

// SyncBackoff is how long a customer (or an event) whose sync failed
// failures times in a row is left alone by the hourly sweeps: an hour,
// doubling, at most a day.
func SyncBackoff(failures int) time.Duration {
	return time.Hour << min(max(failures-1, 0), 5)
}

// NoteBillingSyncFailure counts a failed sync of the person and backs the
// sweeps off them.
func (s *Store) NoteBillingSyncFailure(ctx context.Context, userID int64) (failures int, err error) {
	now := s.now(ctx)
	err = s.db(ctx).QueryRowContext(ctx, `
		update billing_customers set sync_failures = sync_failures + 1 where user_id = $1 returning sync_failures`, userID).
		Scan(&failures)
	if isNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	_, err = s.exec(ctx, `update billing_customers set sync_retry_at = $2 where user_id = $1`,
		userID, now.Add(min(SyncBackoff(failures), 24*time.Hour)))

	return failures, err
}

// NoteCheckoutReturn records that the person came back from a paid
// Checkout; until their subscription is stored, the Upgrade buttons stay
// hidden for a while.
func (s *Store) NoteCheckoutReturn(ctx context.Context, userID int64) error {
	_, err := s.exec(ctx, `update billing_customers set checkout_returned_at = $2 where user_id = $1`, userID, s.now(ctx))

	return err
}

// CheckoutPendingFor is how long after coming back from Checkout the
// Upgrade buttons wait for the subscription.
const CheckoutPendingFor = 2 * time.Minute

// BillingState is what the Upgrade buttons need to know.
type BillingState struct {
	// Live: a subscription that hasn't ended (paid, or waiting for a
	// payment).
	Live bool
	// Pending: a Checkout was paid and its subscription isn't stored yet.
	Pending bool
}

// BillingStateOf returns whether the person has a live subscription or a
// Checkout being processed: a Checkout event that wasn't processed yet, or
// a return from Checkout in the last two minutes.
func (s *Store) BillingStateOf(ctx context.Context, userID int64) (BillingState, error) {
	var st BillingState
	now := s.now(ctx)
	err := s.db(ctx).QueryRowContext(ctx, `
		select
			exists (select from billing_subscriptions
				where user_id = $1 and status not in ('canceled', 'incomplete_expired')),
			coalesce((select c.checkout_returned_at > $2 or exists (select from stripe_events e
				where e.stripe_customer_id = c.stripe_customer_id and e.processed_at is null
					and e.type = 'checkout.session.completed' and e.received_at > $3)
			from billing_customers c where c.user_id = $1), false)`,
		userID, now.Add(-CheckoutPendingFor), now.Add(-24*time.Hour)).Scan(&st.Live, &st.Pending)

	return st, err
}

// BillingCustomerUser returns the person a Stripe customer belongs to.
func (s *Store) BillingCustomerUser(ctx context.Context, customerID string) (int64, bool, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `select user_id from billing_customers where stripe_customer_id = $1`, customerID).Scan(&id)
	if isNoRows(err) {
		return 0, false, nil
	}

	return id, err == nil, err
}

// BillingSubscription is a stored Stripe subscription.
type BillingSubscription struct {
	ID                   string                    `json:"id"`
	Status               domain.SubscriptionStatus `json:"status"`
	PriceID              string                    `json:"priceId"`
	Interval             string                    `json:"interval"`
	CurrentPeriodEnd     *time.Time                `json:"currentPeriodEnd"`
	CancelAtPeriodEnd    bool                      `json:"cancelAtPeriodEnd"`
	CancelAt             *time.Time                `json:"cancelAt"`
	UpdatedAt            time.Time                 `json:"updatedAt"`
	StripeSubscriptionID string                    `json:"-"`
}

// Cancelling reports whether the subscription is set to end.
func (b BillingSubscription) Cancelling() bool {
	return b.CancelAtPeriodEnd || b.CancelAt != nil
}

// EndsAt is when a cancelling subscription ends: the date Stripe set, or
// the period end.
func (b BillingSubscription) EndsAt() *time.Time {
	if b.CancelAt != nil {
		return b.CancelAt
	}
	if b.CancelAtPeriodEnd {
		return b.CurrentPeriodEnd
	}

	return nil
}

// SaveSubscriptions stores the person's subscriptions as Stripe reported
// them, replacing what was stored for each.
func (s *Store) SaveSubscriptions(ctx context.Context, userID int64, subs []billing.Subscription) error {
	now := s.now(ctx)
	for _, sub := range subs {
		if _, err := s.exec(ctx, `
			insert into billing_subscriptions (user_id, stripe_subscription_id, stripe_customer_id, status, price_id,
				interval, current_period_end, cancel_at_period_end, cancel_at, created_at, updated_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)
			on conflict (stripe_subscription_id) do update set status = excluded.status,
				price_id = excluded.price_id, interval = excluded.interval,
				current_period_end = excluded.current_period_end,
				cancel_at_period_end = excluded.cancel_at_period_end, cancel_at = excluded.cancel_at,
				updated_at = excluded.updated_at
			where billing_subscriptions.user_id = excluded.user_id`,
			userID, sub.ID, sub.CustomerID, string(sub.Status), text(sub.PriceID), text(sub.Interval),
			utc(sub.CurrentPeriodEnd), sub.CancelAtPeriodEnd, utc(sub.CancelAt), now); err != nil {
			return err
		}
	}

	return nil
}

func utc(t *time.Time) any {
	if t == nil {
		return nil
	}

	return t.UTC()
}

// BillingSubscriptions returns the person's subscriptions, the one that
// matters first: those not ended before those ended, newest first.
func (s *Store) BillingSubscriptions(ctx context.Context, userID int64) ([]BillingSubscription, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select stripe_subscription_id, status, coalesce(price_id, ''), coalesce(interval, ''), current_period_end,
			cancel_at_period_end, cancel_at, updated_at
		from billing_subscriptions where user_id = $1
		order by status in ('canceled', 'incomplete_expired'), created_at desc, id desc`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subs := []BillingSubscription{}
	for rows.Next() {
		var b BillingSubscription
		var status string
		var end, cancelAt sql.NullTime
		if err := rows.Scan(&b.StripeSubscriptionID, &status, &b.PriceID, &b.Interval, &end, &b.CancelAtPeriodEnd,
			&cancelAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		b.ID = b.StripeSubscriptionID
		b.Status = domain.SubscriptionStatus(status)
		b.CurrentPeriodEnd, b.CancelAt = nullTime(end), nullTime(cancelAt)
		b.UpdatedAt = b.UpdatedAt.UTC()
		subs = append(subs, b)
	}

	return subs, rows.Err()
}

// RefreshPlan sets the person's plan from what decides it: a paid plan set
// by hand (plan_override, until its date), else their stored subscriptions
// (paid while one is in a paid status), else free. changed is false when
// the plan already was plan.
func (s *Store) RefreshPlan(ctx context.Context, userID int64) (changed bool, plan domain.Plan, err error) {
	now := s.now(ctx)
	var p string
	err = s.db(ctx).QueryRowContext(ctx, `
		select case
			when plan_override = 'paid' and (plan_override_until is null or plan_override_until > $2) then 'paid'
			when exists (select from billing_subscriptions
				where user_id = $1 and status in ('active', 'trialing', 'past_due')) then 'paid'
			else 'free' end
		from users where id = $1`, userID, now).Scan(&p)
	if err != nil {
		return false, "", err
	}
	plan, _ = domain.ParsePlan(p)
	n, err := s.exec(ctx, `update users set plan = $2, updated_at = $3 where id = $1 and plan is distinct from $2`, userID, p, now)

	return n > 0, plan, err
}

// SetPlanOverride puts the person on the paid plan by hand, until until
// when it isn't nil, or takes that back (paid false), and refreshes their
// plan.
func (s *Store) SetPlanOverride(ctx context.Context, userID int64, paid bool, until *time.Time) (plan domain.Plan, err error) {
	var override any
	if paid {
		override = string(domain.PlanPaid)
	} else {
		until = nil
	}
	if _, err := s.exec(ctx, `update users set plan_override = $2, plan_override_until = $3, updated_at = $4 where id = $1`,
		userID, override, utc(until), s.now(ctx)); err != nil {
		return "", err
	}
	_, plan, err = s.RefreshPlan(ctx, userID)

	return plan, err
}

// ExpirePlanOverrides takes back the hand-set paid plans whose date passed
// and returns the people whose plan was refreshed.
func (s *Store) ExpirePlanOverrides(ctx context.Context) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		update users set plan_override = null, plan_override_until = null
		where plan_override is not null and plan_override_until <= $1
		returning id`, s.now(ctx))
	if err != nil {
		return nil, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, _, err := s.RefreshPlan(ctx, id); err != nil {
			return ids, err
		}
	}

	return ids, nil
}

func scanIDs(rows *sql.Rows) ([]int64, error) {
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// WasPaid reports whether the person ever had a subscription that got as
// far as being paid for (one that started, whatever became of it).
func (s *Store) WasPaid(ctx context.Context, userID int64) (bool, error) {
	var paid bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from billing_subscriptions
			where user_id = $1 and status not in ('incomplete', 'incomplete_expired'))`, userID).Scan(&paid)

	return paid, err
}

// HasLiveSubscription reports whether the person has a Stripe subscription
// that hasn't ended for good.
func (s *Store) HasLiveSubscription(ctx context.Context, userID int64) (bool, error) {
	var live bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from billing_subscriptions
			where user_id = $1 and status not in ('canceled', 'incomplete_expired'))`, userID).Scan(&live)

	return live, err
}

// OverdueSubscriptions returns the people with a subscription in a paid
// status whose period (or set end) passed more than grace ago: Stripe
// should have renewed or ended it, so its events may have been lost. The
// longest overdue come first; people whose sync keeps failing are left
// alone until their back-off passes.
func (s *Store) OverdueSubscriptions(ctx context.Context, now time.Time, grace time.Duration, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select bs.user_id from billing_subscriptions bs
		join billing_customers c on c.user_id = bs.user_id
		where bs.status in ('active', 'trialing', 'past_due') and coalesce(bs.cancel_at, bs.current_period_end) < $1
			and (c.sync_retry_at is null or c.sync_retry_at <= $2)
		group by bs.user_id
		order by min(coalesce(bs.cancel_at, bs.current_period_end)), bs.user_id
		limit $3`, now.Add(-grace).UTC(), now.UTC(), limit)
	if err != nil {
		return nil, err
	}

	return scanIDs(rows)
}

// UnsyncedCustomers returns the people with a Stripe customer not synced
// since before, least recently synced first, leaving out those backing off:
// the daily sweep that catches a subscription the app never heard of.
func (s *Store) UnsyncedCustomers(ctx context.Context, before, now time.Time, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select user_id from billing_customers
		where (synced_at is null or synced_at < $1) and (sync_retry_at is null or sync_retry_at <= $2)
		order by synced_at nulls first, user_id
		limit $3`, before.UTC(), now.UTC(), limit)
	if err != nil {
		return nil, err
	}

	return scanIDs(rows)
}

// CountBillingCustomers counts the people with a Stripe customer.
func (s *Store) CountBillingCustomers(ctx context.Context) (int64, error) {
	var n int64
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from billing_customers`).Scan(&n)

	return n, err
}

// BillingDuplicate is a second live subscription of one person, which the
// app ended at once and refunded.
type BillingDuplicate struct {
	UserID           int64
	SubscriptionID   string
	CustomerID       string
	KeptSubscription string
	Refund           billing.Refund
	// RefundError is why the refund failed; empty when it went through.
	RefundError string
}

// RecordBillingDuplicate notes a duplicate subscription for the admin, or
// updates the note (a refund that failed and later went through).
func (s *Store) RecordBillingDuplicate(ctx context.Context, d BillingDuplicate) error {
	now := s.now(ctx)
	var amount any
	if d.Refund.Invoice != "" {
		amount = d.Refund.Amount
	}
	_, err := s.exec(ctx, `
		insert into billing_duplicates (stripe_subscription_id, user_id, stripe_customer_id, kept_subscription_id,
			refund_invoice_id, refund_amount, refund_currency, refund_error, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
		on conflict (stripe_subscription_id) do update set refund_invoice_id = excluded.refund_invoice_id,
			refund_amount = excluded.refund_amount, refund_currency = excluded.refund_currency,
			refund_error = excluded.refund_error, updated_at = excluded.updated_at`,
		d.SubscriptionID, d.UserID, d.CustomerID, d.KeptSubscription, text(d.Refund.Invoice), amount,
		text(d.Refund.Currency), text(d.RefundError), now)

	return err
}

// BillingDuplicateRefunded reports whether a duplicate subscription was
// recorded and refunded (or had nothing to refund) already.
func (s *Store) BillingDuplicateRefunded(ctx context.Context, subscriptionID string) (bool, error) {
	var done bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from billing_duplicates where stripe_subscription_id = $1 and refund_error is null)`,
		subscriptionID).Scan(&done)

	return done, err
}

// DeleteBilling removes the person's billing rows (after their
// subscriptions were ended at Stripe, for account deletion).
func (s *Store) DeleteBilling(ctx context.Context, userID int64) error {
	if _, err := s.exec(ctx, `delete from billing_duplicates where user_id = $1`, userID); err != nil {
		return err
	}
	if _, err := s.exec(ctx, `delete from billing_subscriptions where user_id = $1`, userID); err != nil {
		return err
	}
	_, err := s.exec(ctx, `delete from billing_customers where user_id = $1`, userID)

	return err
}

// Webhook event states, from RecordStripeEvent.
const (
	// EventNew: first delivery; process it.
	EventNew = "new"
	// EventPending: delivered before but not processed yet; its job may be
	// waiting, or lost.
	EventPending = "pending"
	// EventDone: processed already; nothing to do.
	EventDone = "done"
)

// RecordStripeEvent notes a verified webhook event by Stripe's id and says
// whether it is new, seen but not processed, or done.
func (s *Store) RecordStripeEvent(ctx context.Context, id, kind, customerID string) (string, error) {
	n, err := s.exec(ctx, `
		insert into stripe_events (id, type, stripe_customer_id, received_at) values ($1, $2, $3, $4)
		on conflict (id) do nothing`,
		id, kind, text(customerID), s.now(ctx))
	if err != nil || n == 1 {
		return EventNew, err
	}
	var processed sql.NullTime
	if err := s.db(ctx).QueryRowContext(ctx, `select processed_at from stripe_events where id = $1`, id).Scan(&processed); err != nil {
		return "", err
	}
	if processed.Valid {
		return EventDone, nil
	}

	return EventPending, nil
}

// StripeEventState says whether an event is new to the app, noted but not
// processed, or done, without noting it.
func (s *Store) StripeEventState(ctx context.Context, id string) (string, error) {
	var processed sql.NullTime
	err := s.db(ctx).QueryRowContext(ctx, `select processed_at from stripe_events where id = $1`, id).Scan(&processed)
	switch {
	case isNoRows(err):
		return EventNew, nil
	case err != nil:
		return "", err
	case processed.Valid:
		return EventDone, nil
	}

	return EventPending, nil
}

// MarkStripeEventProcessed records that an event's work is done. The job
// may finish before the request that queued it committed the event's row:
// the upsert then waits for that row and marks it.
func (s *Store) MarkStripeEventProcessed(ctx context.Context, id, kind, customerID string) error {
	now := s.now(ctx)
	_, err := s.exec(ctx, `
		insert into stripe_events (id, type, stripe_customer_id, received_at, processed_at) values ($1, $2, $3, $4, $4)
		on conflict (id) do update set processed_at = coalesce(stripe_events.processed_at, excluded.processed_at)`,
		id, kind, text(customerID), now)

	return err
}

// NoteStripeEventFailure counts a failed attempt at an event in the hourly
// sweep and backs the sweep off it.
func (s *Store) NoteStripeEventFailure(ctx context.Context, id string) error {
	now := s.now(ctx)
	var attempts int
	err := s.db(ctx).QueryRowContext(ctx, `update stripe_events set attempts = attempts + 1 where id = $1 returning attempts`, id).
		Scan(&attempts)
	if isNoRows(err) || err != nil {
		return err
	}
	_, err = s.exec(ctx, `update stripe_events set retry_at = $2 where id = $1`, id, now.Add(min(SyncBackoff(attempts), 24*time.Hour)))

	return err
}

// UnprocessedEvent is a webhook event whose job didn't finish.
type UnprocessedEvent struct {
	ID         string
	Type       string
	CustomerID string
}

// UnprocessedStripeEvents returns the events received between from and
// until that were never processed (a lost or failed job), oldest first,
// leaving out those backing off after failing in the sweep.
func (s *Store) UnprocessedStripeEvents(ctx context.Context, from, until time.Time, limit int) ([]UnprocessedEvent, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, type, coalesce(stripe_customer_id, '') from stripe_events
		where processed_at is null and received_at >= $1 and received_at < $2
			and (retry_at is null or retry_at <= $4)
		order by received_at, id limit $3`, from.UTC(), until.UTC(), limit, s.now(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []UnprocessedEvent{}
	for rows.Next() {
		var e UnprocessedEvent
		if err := rows.Scan(&e.ID, &e.Type, &e.CustomerID); err != nil {
			return nil, err
		}
		events = append(events, e)
	}

	return events, rows.Err()
}

// PruneStripeEvents forgets the processed events received before before.
// Stripe redelivers an event for up to three days, so a month is plenty.
func (s *Store) PruneStripeEvents(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from stripe_events where received_at < $1 and processed_at is not null`, before.UTC())
}

// BillingPerson is a person in the admin's billing list.
type BillingPerson struct {
	ID                 int64      `json:"id"`
	Handle             string     `json:"handle"`
	Plan               string     `json:"plan"`
	PlanOverride       bool       `json:"planOverride"`
	PlanOverrideUntil  *time.Time `json:"planOverrideUntil"`
	CustomerID         string     `json:"customerId"`
	SubscriptionStatus string     `json:"subscriptionStatus"`
	Interval           string     `json:"interval"`
	PeriodEnd          *time.Time `json:"periodEnd"`
	Cancelling         bool       `json:"cancelling"`
	// Duplicates counts the duplicate subscriptions the app refunded;
	// RefundFailed is set when a refund didn't go through (an admin acts).
	Duplicates   int       `json:"duplicates"`
	RefundFailed bool      `json:"refundFailed"`
	CreatedAt    time.Time `json:"createdAt"`
}

// BillingPeople lists people for the admin, newest first, from before the
// person with id after (0: from the newest), optionally only those whose
// handle starts with prefix, and only the paid ones; each with their
// newest subscription.
func (s *Store) BillingPeople(ctx context.Context, prefix string, paidOnly bool, after int64, limit int) ([]BillingPerson, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select u.id, u.handle::text, u.plan, u.plan_override is not null, u.plan_override_until,
			coalesce(c.stripe_customer_id, ''), coalesce(bs.status, ''),
			coalesce(bs.interval, ''), bs.current_period_end, coalesce(bs.cancel_at_period_end or bs.cancel_at is not null, false),
			coalesce(d.n, 0), coalesce(d.failed, false), u.created_at
		from users u
		left join billing_customers c on c.user_id = u.id
		left join lateral (
			select status, interval, current_period_end, cancel_at_period_end, cancel_at from billing_subscriptions
			where user_id = u.id
			order by status in ('canceled', 'incomplete_expired'), created_at desc, id desc limit 1
		) bs on true
		left join lateral (
			select count(*) as n, bool_or(refund_error is not null) as failed from billing_duplicates where user_id = u.id
		) d on true
		where ($1 = '' or u.handle::text like $1 || '%') and (not $2 or u.plan = 'paid') and ($3 = 0 or u.id < $3)
		order by u.id desc limit $4`,
		strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix), paidOnly, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := []BillingPerson{}
	for rows.Next() {
		var p BillingPerson
		var end, until sql.NullTime
		if err := rows.Scan(&p.ID, &p.Handle, &p.Plan, &p.PlanOverride, &until, &p.CustomerID, &p.SubscriptionStatus,
			&p.Interval, &end, &p.Cancelling, &p.Duplicates, &p.RefundFailed, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.PeriodEnd, p.PlanOverrideUntil = nullTime(end), nullTime(until)
		p.CreatedAt = p.CreatedAt.UTC()
		people = append(people, p)
	}

	return people, rows.Err()
}

// CountPlans counts the people on the paid plan and in all.
func (s *Store) CountPlans(ctx context.Context) (paid, all int64, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `
		select (select count(*) from users where plan = 'paid'), (select count(*) from users)`).Scan(&paid, &all)

	return paid, all, err
}
