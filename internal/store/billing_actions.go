package store

import (
	"context"
	"database/sql"
	"time"

	"app/internal/billing"
)

// BumpBillingIntent records that the person cancelled: a subscription that
// a Keep or a sync is making at the same moment is ended again when it
// sees the version moved (billing.Cancel).
func (s *Store) BumpBillingIntent(ctx context.Context, userID int64) error {
	_, err := s.exec(ctx, `update billing_customers set intent_version = intent_version + 1 where user_id = $1`, userID)

	return err
}

// BillingIntent returns the person's intent version; ok is false when
// they have no customer (any more: the account was closed).
func (s *Store) BillingIntent(ctx context.Context, userID int64) (version int64, ok bool, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `select intent_version from billing_customers where user_id = $1`, userID).Scan(&version)
	if isNoRows(err) {
		return 0, false, nil
	}

	return version, err == nil, err
}

// Who ended a subscription (billing_subscriptions.ended_by); none means
// Mollie did, after the bank declined its payments.
const (
	EndedByPerson = "person"
	EndedByApp    = "app"
)

// NoteBillingSubscription stores a subscription the app just changed at
// the provider (cancelled, made, switched) without waiting for the next
// sync, and works out again when the paid plan ends: what was paid for,
// with the grace after it while a subscription still charges. The sync
// version moves, so a sync that read the provider before the change reads
// again. endedBy is EndedByPerson, EndedByApp or "". In a transaction.
func (s *Store) NoteBillingSubscription(ctx context.Context, userID int64, provider string, sub billing.Subscription, endedBy string, grace time.Duration) error {
	now := s.now(ctx)
	if _, err := s.exec(ctx, `
		insert into billing_subscriptions (user_id, provider, provider_subscription_id, provider_customer_id, status,
			interval, amount_cents, currency, mandate_id, start_date, next_payment_date, canceled_at, first_payment_id,
			ended_by, provider_created_at, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16)
		on conflict (provider, provider_subscription_id) do update set status = excluded.status,
			interval = excluded.interval, amount_cents = excluded.amount_cents, currency = excluded.currency,
			mandate_id = excluded.mandate_id, start_date = excluded.start_date,
			next_payment_date = excluded.next_payment_date, canceled_at = excluded.canceled_at,
			ended_by = coalesce(billing_subscriptions.ended_by, excluded.ended_by), updated_at = excluded.updated_at
		where billing_subscriptions.user_id = excluded.user_id`,
		userID, provider, sub.ID, sub.CustomerID, string(sub.Status), string(sub.Interval), sub.Amount.Cents,
		sub.Amount.Currency, text(sub.MandateID), date(sub.StartDate), date(sub.NextPaymentDate), utc(sub.CanceledAt),
		text(sub.Metadata.FirstPayment), text(endedBy), sub.CreatedAt.UTC(), now); err != nil {
		return err
	}
	if _, err := s.exec(ctx, `
		update billing_customers c set sync_version = sync_version + 1,
			plan_paid_through = case when l.live
				then case when c.grace_ends is not null then greatest(c.grace_ends, c.paid_until)
					else c.paid_until + make_interval(secs => $2) end
				else c.paid_until end,
			past_due_since = case when l.live then c.past_due_since end,
			grace_ends = case when l.live then c.grace_ends end
		from (select exists (select from billing_subscriptions where user_id = $1 and status in ('pending', 'active')) as live) l
		where c.user_id = $1`, userID, grace.Seconds()); err != nil {
		return err
	}
	if _, err := s.exec(ctx, `
		update users u set plan_paid_through = c.plan_paid_through from billing_customers c
		where c.user_id = u.id and u.id = $1`, userID); err != nil {
		return err
	}
	_, _, err := s.RefreshPlan(ctx, userID)

	return err
}

// CheckoutPayment returns the first payment the person was last sent to
// the checkout for; "" without one.
func (s *Store) CheckoutPayment(ctx context.Context, userID int64) (string, error) {
	var id sql.NullString
	err := s.db(ctx).QueryRowContext(ctx, `select checkout_payment_id from billing_customers where user_id = $1`, userID).Scan(&id)
	if isNoRows(err) {
		return "", nil
	}

	return id.String, err
}

// NoteCheckoutReturnOnce records that the person came back from the
// checkout they were last sent to, the first time only: first is true
// once per checkout, so reloading the page doesn't sync them again.
func (s *Store) NoteCheckoutReturnOnce(ctx context.Context, userID int64) (first bool, err error) {
	n, err := s.exec(ctx, `
		update billing_customers set return_synced_payment_id = checkout_payment_id, checkout_returned_at = $2
		where user_id = $1 and checkout_payment_id is not null
			and return_synced_payment_id is distinct from checkout_payment_id`, userID, s.now(ctx))

	return n > 0, err
}

// BillingDuplicateIDs returns the provider ids of the person's objects the
// app recorded as duplicates of kind.
func (s *Store) BillingDuplicateIDs(ctx context.Context, userID int64, kind string) (map[string]bool, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select provider_object_id from billing_duplicates where user_id = $1 and kind = $2`, userID, kind)
	if err != nil {
		return nil, err
	}
	ids, err := scanStrings(rows)
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}

	return out, err
}

func scanStrings(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}

	return out, rows.Err()
}

// UpdateClosedPayments brings the stored payments of a closed account's
// customer up to date with what was refunded or charged back since, so
// the yearly totals stay right.
func (s *Store) UpdateClosedPayments(ctx context.Context, provider string, payments []billing.Payment) error {
	now := s.now(ctx)
	for _, p := range payments {
		if _, err := s.exec(ctx, `
			update billing_payments set status = $3, refunded_cents = $4, charged_back_cents = $5,
				charged_back_at = case when $5 > 0 then coalesce(charged_back_at, $6) end, updated_at = $6
			where provider = $1 and provider_payment_id = $2 and user_id is null
				and (status, refunded_cents, charged_back_cents) is distinct from ($3, $4, $5)`,
			provider, p.ID, string(p.Status), p.Refunded.Cents, p.ChargedBack.Cents, now); err != nil {
			return err
		}
	}

	return nil
}

// NoteClosedSynced records that a closed account's customer was gone
// through at the provider.
func (s *Store) NoteClosedSynced(ctx context.Context, provider, customerID string) error {
	_, err := s.exec(ctx, `
		update billing_customers set synced_at = $3, sync_failures = 0, sync_retry_at = null
		where provider = $1 and provider_customer_id = $2 and closed_at is not null`, provider, customerID, s.now(ctx))

	return err
}

// NoteClosedSyncFailure backs the hourly check off a closed account's
// customer whose sync failed (an hour, doubling, at most a day).
func (s *Store) NoteClosedSyncFailure(ctx context.Context, provider, customerID string) error {
	now := s.now(ctx)
	var failures int
	err := s.db(ctx).QueryRowContext(ctx, `
		update billing_customers set sync_failures = sync_failures + 1
		where provider = $1 and provider_customer_id = $2 and closed_at is not null returning sync_failures`,
		provider, customerID).Scan(&failures)
	if isNoRows(err) || err != nil {
		return err
	}
	_, err = s.exec(ctx, `update billing_customers set sync_retry_at = $3 where provider = $1 and provider_customer_id = $2`,
		provider, customerID, now.Add(min(SyncBackoff(failures), 24*time.Hour)))

	return err
}

// ClosedCustomersDue returns the closed accounts' customers the hourly
// check goes through: once a day for 30 days after closing (a checkout
// left open may still be paid), and while a refund of theirs failed; those
// backing off are left out.
func (s *Store) ClosedCustomersDue(ctx context.Context, now time.Time, limit int) ([]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select c.provider_customer_id from billing_customers c
		where c.closed_at is not null and (c.sync_retry_at is null or c.sync_retry_at <= $1)
			and ((c.closed_at > $1 - interval '30 days' and (c.synced_at is null or c.synced_at < $1 - interval '23 hours'))
				or exists (select from billing_duplicates d where d.provider_customer_id = c.provider_customer_id
					and d.refund_error is not null))
		order by c.synced_at nulls first, c.id
		limit $2`, now.UTC(), limit)
	if err != nil {
		return nil, err
	}

	return scanStrings(rows)
}

// PruneUnusedBillingCustomers forgets the customers made for an upgrade
// that never got to a checkout (Mollie didn't answer in time after the
// customer was made): no checkout, payment or subscription after a day.
// The customer stays at Mollie, unused, which is harmless; the next
// upgrade makes a new one.
func (s *Store) PruneUnusedBillingCustomers(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `
		delete from billing_customers c
		where c.closed_at is null and c.checkout_payment_id is null and c.created_at < $1
			and not exists (select from billing_payments p where p.provider_customer_id = c.provider_customer_id)
			and not exists (select from billing_subscriptions s where s.provider_customer_id = c.provider_customer_id)
			and not exists (select from billing_duplicates d where d.provider_customer_id = c.provider_customer_id)`, before.UTC())
}

// QueueBillingEvent notes a webhook call for an object and reports whether
// a job must be queued for it: not when one is queued and hasn't started
// (it reads the payment's latest state anyway), nor for an id the provider
// said it doesn't know a moment ago. The check is one indexed row, locked
// while it is changed, so two calls at once queue one job.
func (s *Store) QueueBillingEvent(ctx context.Context, provider, id, kind string) (queue bool, err error) {
	now := s.now(ctx)
	for range 2 {
		var wasQueued sql.NullTime
		var unknownUntil sql.NullTime
		err = s.db(ctx).QueryRowContext(ctx, `
			update billing_events e set deliveries = e.deliveries + 1, received_at = $2, attempts = 0, retry_at = null,
				queued_at = case when e.unknown_until > $2 then e.queued_at else coalesce(e.queued_at, $2) end
			from (select id, queued_at from billing_events where id = $1 for update) old
			where e.id = old.id
			returning old.queued_at, e.unknown_until`, id, now).Scan(&wasQueued, &unknownUntil)
		if err == nil {
			unknown := unknownUntil.Valid && unknownUntil.Time.After(now)
			// A job queued long ago and never started was lost: queue again.
			stale := wasQueued.Valid && wasQueued.Time.Before(now.Add(-15*time.Minute))
			if stale {
				_, err = s.exec(ctx, `update billing_events set queued_at = $2 where id = $1`, id, now)
			}
			return !unknown && (!wasQueued.Valid || stale), err
		}
		if !isNoRows(err) {
			return false, err
		}
		n, err := s.exec(ctx, `
			insert into billing_events (id, provider, kind, received_at, queued_at) values ($1, $2, $3, $4, $4)
			on conflict (id) do nothing`, id, provider, kind, now)
		if err != nil || n > 0 {
			return n > 0, err
		}
	}

	return false, nil
}

// UnqueueBillingEvent clears the object's queued job: it started (so a
// call from now on queues another), or queueing it failed.
func (s *Store) UnqueueBillingEvent(ctx context.Context, id string) error {
	_, err := s.exec(ctx, `update billing_events set queued_at = null where id = $1`, id)

	return err
}

// NoteUnknownBillingEvent remembers for a while that the provider doesn't
// know the id, so repeated calls with it don't each ask again.
func (s *Store) NoteUnknownBillingEvent(ctx context.Context, provider, id, kind string, until time.Time) error {
	_, err := s.exec(ctx, `
		insert into billing_events (id, provider, kind, received_at, unknown_until) values ($1, $2, $3, $4, $5)
		on conflict (id) do update set unknown_until = excluded.unknown_until`, id, provider, kind, s.now(ctx), until.UTC())

	return err
}

// UnmailedReceipts returns the receipts written before before whose mail
// wasn't queued (the process stopped between the two): the hourly check
// queues them.
func (s *Store) UnmailedReceipts(ctx context.Context, before time.Time, limit int) ([]Receipt, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select `+receiptColumns+` from billing_receipts
		where mail_queued_at is null and email is not null and created_at < $1 order by number limit $2`, before.UTC(), limit)
	if err != nil {
		return nil, err
	}

	return scanReceipts(rows)
}

// NoteReceiptMailed records that a receipt's mail was queued.
func (s *Store) NoteReceiptMailed(ctx context.Context, number int64) error {
	_, err := s.exec(ctx, `update billing_receipts set mail_queued_at = $2 where number = $1`, number, s.now(ctx))

	return err
}

// NeedEmailSync marks the person's Mollie customer as behind their email;
// the hourly check catches it if the queued update fails for good.
func (s *Store) NeedEmailSync(ctx context.Context, userID int64, needed bool) error {
	_, err := s.exec(ctx, `update billing_customers set email_sync_needed = $2 where user_id = $1`, userID, needed)

	return err
}

// EmailSyncsNeeded returns the people whose Mollie customer is behind
// their email.
func (s *Store) EmailSyncsNeeded(ctx context.Context, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select user_id from billing_customers where email_sync_needed and user_id is not null order by user_id limit $1`, limit)
	if err != nil {
		return nil, err
	}

	return scanIDs(rows)
}

// FailedRefund is a refund the app made that Mollie refused; the app
// tries it again (the person's sync, or the hourly check for a closed
// account) until it goes through.
type FailedRefund struct {
	CustomerID   string    `json:"customerId"`
	DashboardURL string    `json:"dashboardUrl"`
	Kind         string    `json:"kind"`
	PaymentID    string    `json:"paymentId"`
	Closed       bool      `json:"closed"`
	Error        string    `json:"error"`
	Since        time.Time `json:"since"`
}

// FailedRefunds lists the refunds that haven't gone through, oldest
// first: also those of closed accounts, which no person's row shows.
func (s *Store) FailedRefunds(ctx context.Context, limit int) ([]FailedRefund, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select d.provider_customer_id, coalesce(c.dashboard_url, ''), d.kind, d.provider_object_id, c.closed_at is not null,
			d.refund_error, d.created_at
		from billing_duplicates d left join billing_customers c on c.provider_customer_id = d.provider_customer_id
		where d.refund_error is not null
		order by d.created_at, d.id limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FailedRefund{}
	for rows.Next() {
		var f FailedRefund
		if err := rows.Scan(&f.CustomerID, &f.DashboardURL, &f.Kind, &f.PaymentID, &f.Closed, &f.Error, &f.Since); err != nil {
			return nil, err
		}
		f.Since = f.Since.UTC()
		out = append(out, f)
	}

	return out, rows.Err()
}
