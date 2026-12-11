package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"app/internal/billing"
	"app/internal/domain"
)

// LockBilling serializes the billing work of one person (making their
// Stripe customer, syncing their subscriptions) until the transaction ends.
// A sync reads Stripe inside the lock, so the last one to write has read
// Stripe last, whatever order the events came in.
func (s *Store) LockBilling(ctx context.Context, userID int64) error {
	return s.Lock(ctx, "billing", userID)
}

// BillingCustomer returns the person's Stripe customer id.
func (s *Store) BillingCustomer(ctx context.Context, userID int64) (string, bool, error) {
	var id string
	err := s.db(ctx).QueryRowContext(ctx, `select stripe_customer_id from billing_customers where user_id = $1`, userID).Scan(&id)
	if isNoRows(err) {
		return "", false, nil
	}

	return id, err == nil, err
}

// AddBillingCustomer links a Stripe customer to the person, once: a person
// keeps their first customer for good.
func (s *Store) AddBillingCustomer(ctx context.Context, userID int64, customerID string) error {
	_, err := s.exec(ctx, `
		insert into billing_customers (user_id, stripe_customer_id, created_at) values ($1, $2, $3)`,
		userID, customerID, s.now(ctx))

	return err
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

// PlanFromSubscriptions is the plan the stored subscriptions give: paid
// when any of them is in a paid status. ok is false for a person without
// a subscription, whose plan billing leaves alone (users:plan sets it).
func PlanFromSubscriptions(subs []BillingSubscription) (plan domain.Plan, ok bool) {
	if len(subs) == 0 {
		return domain.PlanFree, false
	}
	for _, sub := range subs {
		if sub.Status.Plan() == domain.PlanPaid {
			return domain.PlanPaid, true
		}
	}

	return domain.PlanFree, true
}

// SetPlan writes the person's plan; changed is false when it already was.
func (s *Store) SetPlan(ctx context.Context, userID int64, plan domain.Plan) (changed bool, err error) {
	n, err := s.exec(ctx, `update users set plan = $2, updated_at = $3 where id = $1 and plan is distinct from $2`,
		userID, string(plan), s.now(ctx))

	return n > 0, err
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
// should have renewed or ended it, so its events may have been lost.
func (s *Store) OverdueSubscriptions(ctx context.Context, now time.Time, grace time.Duration, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select distinct user_id from billing_subscriptions
		where status in ('active', 'trialing', 'past_due') and coalesce(cancel_at, current_period_end) < $1
		limit $2`, now.Add(-grace).UTC(), limit)
	if err != nil {
		return nil, err
	}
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

// DeleteBilling removes the person's billing rows (after their
// subscriptions were ended at Stripe, for account deletion).
func (s *Store) DeleteBilling(ctx context.Context, userID int64) error {
	if _, err := s.exec(ctx, `delete from billing_subscriptions where user_id = $1`, userID); err != nil {
		return err
	}
	_, err := s.exec(ctx, `delete from billing_customers where user_id = $1`, userID)

	return err
}

// StripeEventRequeueAfter is how long a delivered event's job is given
// before a repeated delivery queues another one.
const StripeEventRequeueAfter = time.Minute

// Webhook event states, from RecordStripeEvent.
const (
	// EventNew: first delivery; process it.
	EventNew = "new"
	// EventPending: delivered more than a minute ago but not processed
	// yet (its job was lost, failed or not queued); processing again is
	// safe.
	EventPending = "pending"
	// EventQueued: delivered less than a minute ago and not processed
	// yet; its job is most likely waiting, so another one isn't queued.
	EventQueued = "queued"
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
	var received time.Time
	if err := s.db(ctx).QueryRowContext(ctx, `select processed_at, received_at from stripe_events where id = $1`, id).
		Scan(&processed, &received); err != nil {
		return "", err
	}
	switch {
	case processed.Valid:
		return EventDone, nil
	case s.now(ctx).Sub(received) < StripeEventRequeueAfter:
		return EventQueued, nil
	}

	return EventPending, nil
}

// MarkStripeEventProcessed records that an event's work is done.
func (s *Store) MarkStripeEventProcessed(ctx context.Context, id string) error {
	_, err := s.exec(ctx, `update stripe_events set processed_at = $2 where id = $1 and processed_at is null`, id, s.now(ctx))

	return err
}

// UnprocessedEvent is a webhook event whose job didn't finish.
type UnprocessedEvent struct {
	ID         string
	CustomerID string
}

// UnprocessedStripeEvents returns the events received between from and
// until that were never processed (a lost or failed job).
func (s *Store) UnprocessedStripeEvents(ctx context.Context, from, until time.Time, limit int) ([]UnprocessedEvent, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, coalesce(stripe_customer_id, '') from stripe_events
		where processed_at is null and received_at >= $1 and received_at < $2
		order by received_at limit $3`, from.UTC(), until.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []UnprocessedEvent{}
	for rows.Next() {
		var e UnprocessedEvent
		if err := rows.Scan(&e.ID, &e.CustomerID); err != nil {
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
	CustomerID         string     `json:"customerId"`
	SubscriptionStatus string     `json:"subscriptionStatus"`
	Interval           string     `json:"interval"`
	PeriodEnd          *time.Time `json:"periodEnd"`
	Cancelling         bool       `json:"cancelling"`
	CreatedAt          time.Time  `json:"createdAt"`
}

// BillingPeople lists people for the admin, newest first, optionally only
// those whose handle starts with prefix, and only the paid ones; each with
// their newest subscription.
func (s *Store) BillingPeople(ctx context.Context, prefix string, paidOnly bool, limit, offset int) ([]BillingPerson, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select u.id, u.handle::text, u.plan, coalesce(c.stripe_customer_id, ''), coalesce(bs.status, ''),
			coalesce(bs.interval, ''), bs.current_period_end, coalesce(bs.cancel_at_period_end or bs.cancel_at is not null, false),
			u.created_at
		from users u
		left join billing_customers c on c.user_id = u.id
		left join lateral (
			select status, interval, current_period_end, cancel_at_period_end, cancel_at from billing_subscriptions
			where user_id = u.id
			order by status in ('canceled', 'incomplete_expired'), created_at desc, id desc limit 1
		) bs on true
		where ($1 = '' or u.handle::text like $1 || '%') and (not $2 or u.plan = 'paid')
		order by u.id desc limit $3 offset $4`,
		strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix), paidOnly, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := []BillingPerson{}
	for rows.Next() {
		var p BillingPerson
		var end sql.NullTime
		if err := rows.Scan(&p.ID, &p.Handle, &p.Plan, &p.CustomerID, &p.SubscriptionStatus, &p.Interval, &end,
			&p.Cancelling, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.PeriodEnd = nullTime(end)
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
