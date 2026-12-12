package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"app/internal/billing"
	"app/internal/domain"
)

// BillingCustomer returns the person's customer id at the payment provider.
func (s *Store) BillingCustomer(ctx context.Context, userID int64) (string, bool, error) {
	var id string
	err := s.db(ctx).QueryRowContext(ctx, `select provider_customer_id from billing_customers where user_id = $1`, userID).Scan(&id)
	if isNoRows(err) {
		return "", false, nil
	}

	return id, err == nil, err
}

// AddBillingCustomer links a provider's customer to the person unless they
// have one, and returns the one they have: a person keeps their first
// customer for good. (Two requests at once make the same customer anyway:
// its idempotency key is the person's.)
func (s *Store) AddBillingCustomer(ctx context.Context, userID int64, provider string, c billing.Customer) (string, error) {
	if _, err := s.exec(ctx, `
		insert into billing_customers (user_id, provider, provider_customer_id, dashboard_url, created_at)
		values ($1, $2, $3, $4, $5)
		on conflict do nothing`,
		userID, provider, c.ID, text(c.DashboardURL), s.now(ctx)); err != nil {
		return "", err
	}
	id, _, err := s.BillingCustomer(ctx, userID)

	return id, err
}

// BillingCustomerUser returns the person a provider's customer belongs to.
// closed is true for the customer of a closed account (a tombstone: no
// person any more); ok is false for a customer the app didn't make.
func (s *Store) BillingCustomerUser(ctx context.Context, provider, customerID string) (userID int64, closed, ok bool, err error) {
	var id sql.NullInt64
	var closedAt sql.NullTime
	err = s.db(ctx).QueryRowContext(ctx, `
		select user_id, closed_at from billing_customers where provider = $1 and provider_customer_id = $2`, provider, customerID).
		Scan(&id, &closedAt)
	if isNoRows(err) {
		return 0, false, false, nil
	}

	return id.Int64, closedAt.Valid, err == nil, err
}

// CloseBillingCustomer turns the person's customer into a tombstone for
// closing the account: closed_at is set and every billing row lets go of
// the person (user_id cleared), so the account can be deleted while the
// customer, its payments and the receipts stay for the books. A payment
// that still arrives for the customer is refunded (billing.CloseAccount).
// It returns the customer; ok is false without one. In a transaction.
func (s *Store) CloseBillingCustomer(ctx context.Context, userID int64) (customerID string, ok bool, err error) {
	now := s.now(ctx)
	err = s.db(ctx).QueryRowContext(ctx, `
		update billing_customers set closed_at = $2, user_id = null, sync_version = sync_version + 1
		where user_id = $1 returning provider_customer_id`, userID, now).Scan(&customerID)
	ok = err == nil
	if isNoRows(err) {
		err = nil
	}
	if err != nil {
		return "", false, err
	}
	// Without a customer row there should be no other billing rows either;
	// should one be left all the same, it lets go of the person too, or
	// it would block the deletion for good.
	for _, table := range []string{"billing_payments", "billing_subscriptions", "billing_duplicates"} {
		if _, err := s.exec(ctx, `update `+table+` set user_id = null where user_id = $1`, userID); err != nil {
			return "", false, err
		}
	}

	return customerID, ok, s.closePlan(ctx, userID)
}

// EndSubscriptionsLocally marks the person's subscriptions that still
// charge (pending or active) as canceled by the app, in the database only,
// and returns their provider IDs. billing.CloseAccount uses it while
// billing is off, when the provider can't be reached: an admin checks them
// at the provider by hand.
func (s *Store) EndSubscriptionsLocally(ctx context.Context, userID int64) ([]string, error) {
	now := s.now(ctx).UTC()
	rows, err := s.db(ctx).QueryContext(ctx, `
		update billing_subscriptions set status = 'canceled', canceled_at = coalesce(canceled_at, $2),
			ended_by = coalesce(ended_by, 'app'), updated_at = $2
		where user_id = $1 and status in ('pending', 'active') returning provider_subscription_id`, userID, now)
	if err != nil {
		return nil, err
	}

	return scanStrings(rows)
}

func (s *Store) closePlan(ctx context.Context, userID int64) error {
	if _, err := s.exec(ctx, `update users set plan_paid_through = null where id = $1`, userID); err != nil {
		return err
	}
	_, _, err := s.RefreshPlan(ctx, userID)

	return err
}

// ReceiptedPayments returns which of the payments have a receipt: they paid
// for a period the person had.
func (s *Store) ReceiptedPayments(ctx context.Context, provider string, ids []string) (map[string]bool, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select provider_payment_id from billing_receipts where provider = $1 and provider_payment_id = any($2)`,
		provider, labelsArg(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}

	return out, rows.Err()
}

// BillingSyncStart is what a sync needs before it reads the provider: the
// customer and the version of what is stored.
type BillingSyncStart struct {
	CustomerID string
	Version    int64
	// Intent is the person's intent version when the sync started: a
	// cancellation since raises it.
	Intent int64
}

// StartBillingSync returns the person's customer and the version of their
// stored billing; ok is false for a person without a customer.
func (s *Store) StartBillingSync(ctx context.Context, userID int64) (start BillingSyncStart, ok bool, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `
		select provider_customer_id, sync_version, intent_version from billing_customers where user_id = $1`, userID).
		Scan(&start.CustomerID, &start.Version, &start.Intent)
	if isNoRows(err) {
		return start, false, nil
	}

	return start, err == nil, err
}

// ChargebacksSeen returns when the app first saw each of the person's
// charged-back payments (the provider doesn't say).
func (s *Store) ChargebacksSeen(ctx context.Context, userID int64) (map[string]time.Time, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select provider_payment_id, charged_back_at from billing_payments where user_id = $1 and charged_back_at is not null`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]time.Time{}
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		seen[id] = at.UTC()
	}

	return seen, rows.Err()
}

// BillingSync is what a sync read from the provider and worked out.
type BillingSync struct {
	Provider      string
	Standing      billing.Standing
	Subscriptions []billing.Subscription
	// Payments carry ChargedBackAt as ChargebacksSeen gave it, or the
	// sync's time for a new chargeback.
	Payments      []billing.Payment
	PaymentMethod string
	// MandateInvalid: the live subscription's payment method no longer
	// works (the bank revoked the mandate).
	MandateInvalid bool
	// EndedBy says which subscriptions the app itself ended in this sync
	// (EndedByApp); the rest that ended were ended by the person (noted
	// when they cancelled) or by Mollie.
	EndedBy map[string]string
	Tax     billing.Tax
}

// Receipt is a receipt of a paid payment.
type Receipt struct {
	Number          int64         `json:"number"`
	UserID          int64         `json:"-"`
	PaymentID       string        `json:"-"`
	Email           string        `json:"-"`
	Amount          billing.Money `json:"amount"`
	Net             billing.Money `json:"net"`
	Tax             billing.Money `json:"tax"`
	RateBasisPoints int64         `json:"rateBasisPoints"`
	// TaxMode is the mode the receipt was written in: under the small
	// business rule it shows no VAT and carries the § 19 UStG note.
	TaxMode     billing.TaxMode `json:"taxMode"`
	Country     string          `json:"country"`
	Evidence    string          `json:"-"`
	Interval    string          `json:"interval"`
	PeriodStart time.Time       `json:"periodStart"`
	PeriodEnd   time.Time       `json:"periodEnd"`
	PaidAt      time.Time       `json:"paidAt"`
	CreatedAt   time.Time       `json:"createdAt"`
	// Refunded and ChargedBack are what became of the payment since (the
	// receipt stays as it was written); filled by BillingReceipts only.
	Refunded    billing.Money `json:"refunded"`
	ChargedBack billing.Money `json:"chargedBack"`
}

// FinishBillingSync stores what a sync read from the provider, if no other
// sync wrote since start (ok false: read the provider again), writes a
// receipt for each newly paid period and sets the plan. It must run in a
// transaction: the version's row stays locked until it ends, so two syncs
// write one after the other, each only over what it had seen; the receipt
// numbers are taken in the same transaction, so they have no gaps.
func (s *Store) FinishBillingSync(ctx context.Context, userID int64, start BillingSyncStart, sync BillingSync) (ok bool, changed bool, plan domain.Plan, receipts []Receipt, err error) {
	now := s.now(ctx)
	st := sync.Standing
	n, err := s.exec(ctx, `
		update billing_customers set sync_version = sync_version + 1, synced_at = $3, sync_failures = 0, sync_retry_at = null,
			paid_until = $4, past_due_since = $5, grace_ends = $6, plan_paid_through = $7, payment_method = $8,
			mandate_invalid = $9
		where user_id = $1 and sync_version = $2`, userID, start.Version, now,
		utc(st.PaidUntil), utc(st.PastDueSince), utc(st.GraceEnds), utc(st.PaidThrough), text(sync.PaymentMethod),
		sync.MandateInvalid)
	if err != nil || n == 0 {
		return false, false, "", nil, err
	}
	subs := make(map[string]billing.Subscription, len(sync.Subscriptions))
	for _, sub := range sync.Subscriptions {
		subs[sub.ID] = sub
		if _, err := s.exec(ctx, `
			insert into billing_subscriptions (user_id, provider, provider_subscription_id, provider_customer_id, status,
				interval, amount_cents, currency, mandate_id, start_date, next_payment_date, canceled_at, first_payment_id,
				provider_created_at, created_at, updated_at, ended_by)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15, $16)
			on conflict (provider, provider_subscription_id) do update set status = excluded.status,
				interval = excluded.interval, amount_cents = excluded.amount_cents, currency = excluded.currency,
				mandate_id = excluded.mandate_id, start_date = excluded.start_date,
				next_payment_date = excluded.next_payment_date, canceled_at = excluded.canceled_at,
				ended_by = coalesce(billing_subscriptions.ended_by, excluded.ended_by), updated_at = excluded.updated_at
			where billing_subscriptions.user_id = excluded.user_id`,
			userID, sync.Provider, sub.ID, sub.CustomerID, string(sub.Status), string(sub.Interval), sub.Amount.Cents,
			sub.Amount.Currency, text(sub.MandateID), date(sub.StartDate), date(sub.NextPaymentDate), utc(sub.CanceledAt),
			text(sub.Metadata.FirstPayment), sub.CreatedAt.UTC(), now, text(sync.EndedBy[sub.ID])); err != nil {
			return false, false, "", nil, err
		}
	}
	for _, p := range sync.Payments {
		period, counted := st.Periods[p.ID]
		var start, end any
		if counted {
			start, end = period.Start.UTC(), period.End.UTC()
		}
		var country, evidence, rate, net, tax, mode any
		if p.Status == billing.PaymentPaid {
			vat := sync.Tax.For(p)
			country, evidence, rate, net, tax, mode = vat.Country, vat.Evidence, vat.RateBasisPoints, vat.Net.Cents, vat.Tax.Cents,
				string(vat.Mode)
		}
		var chargedBackAt any
		if p.ChargedBack.Cents > 0 && p.ChargedBackAt != nil {
			chargedBackAt = p.ChargedBackAt.UTC()
		}
		if _, err := s.exec(ctx, `
			insert into billing_payments (user_id, provider, provider_payment_id, provider_customer_id, provider_subscription_id,
				sequence_type, purpose, interval, status, amount_cents, currency, refunded_cents, charged_back_cents, method,
				mandate_id, provider_created_at, paid_at, failed_at, charged_back_at, period_start, period_end, vat_country,
				vat_evidence, vat_rate_basis_points, net_cents, tax_cents, tax_mode, created_at, updated_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23,
				$24, $25, $26, $28, $27, $27)
			on conflict (provider, provider_payment_id) do update set provider_subscription_id = excluded.provider_subscription_id,
				status = excluded.status, refunded_cents = excluded.refunded_cents,
				charged_back_cents = excluded.charged_back_cents, method = excluded.method, mandate_id = excluded.mandate_id,
				paid_at = excluded.paid_at, failed_at = excluded.failed_at,
				charged_back_at = case when excluded.charged_back_cents > 0
					then coalesce(billing_payments.charged_back_at, excluded.charged_back_at) end,
				-- A charged-back payment keeps the period it paid for, so the
				-- lost period stays visible (receipts, admin).
				period_start = case when excluded.charged_back_cents > 0
					then coalesce(billing_payments.period_start, excluded.period_start) else excluded.period_start end,
				period_end = case when excluded.charged_back_cents > 0
					then coalesce(billing_payments.period_end, excluded.period_end) else excluded.period_end end,
				vat_country = coalesce(billing_payments.vat_country, excluded.vat_country),
				vat_evidence = coalesce(billing_payments.vat_evidence, excluded.vat_evidence),
				vat_rate_basis_points = coalesce(billing_payments.vat_rate_basis_points, excluded.vat_rate_basis_points),
				net_cents = coalesce(billing_payments.net_cents, excluded.net_cents),
				tax_cents = coalesce(billing_payments.tax_cents, excluded.tax_cents),
				tax_mode = coalesce(billing_payments.tax_mode, excluded.tax_mode),
				updated_at = excluded.updated_at
			where billing_payments.user_id = excluded.user_id`,
			userID, sync.Provider, p.ID, p.CustomerID, text(p.SubscriptionID), p.SequenceType, text(string(p.Metadata.Purpose)),
			text(string(billing.PaymentInterval(p, subs))), string(p.Status), p.Amount.Cents,
			p.Amount.Currency, p.Refunded.Cents, p.ChargedBack.Cents, text(p.Method), text(p.MandateID), p.CreatedAt.UTC(),
			utc(p.PaidAt), utc(p.FailedAt), chargedBackAt, start, end, country, evidence, rate, net, tax, now, mode); err != nil {
			return false, false, "", nil, err
		}
		if counted && p.PaidAt != nil {
			receipt, made, err := s.addReceipt(ctx, userID, sync.Provider, p.ID, now)
			if err != nil {
				return false, false, "", nil, err
			}
			if made {
				receipts = append(receipts, receipt)
			}
		}
	}
	if _, err := s.exec(ctx, `update users set plan_paid_through = $2 where id = $1`, userID, utc(st.PaidThrough)); err != nil {
		return false, false, "", nil, err
	}
	changed, plan, err = s.RefreshPlan(ctx, userID)

	return err == nil, changed, plan, receipts, err
}

// addReceipt writes the receipt of a stored payment unless it has one,
// with the next number. The number row stays locked until the transaction
// ends, so receipts written at once are numbered one after the other and a
// rolled-back one leaves no gap.
func (s *Store) addReceipt(ctx context.Context, userID int64, provider, paymentID string, now time.Time) (Receipt, bool, error) {
	var exists bool
	if err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from billing_receipts where provider = $1 and provider_payment_id = $2)`, provider, paymentID).
		Scan(&exists); err != nil || exists {
		return Receipt{}, false, err
	}
	var number int64
	if err := s.db(ctx).QueryRowContext(ctx, `update billing_receipt_numbers set last = last + 1 where id = 1 returning last`).
		Scan(&number); err != nil {
		return Receipt{}, false, err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		insert into billing_receipts (number, user_id, provider, provider_payment_id, email, amount_cents, currency, net_cents,
			tax_cents, vat_rate_basis_points, tax_mode, vat_country, vat_evidence, interval, period_start, period_end, paid_at,
			created_at)
		select $1, p.user_id, p.provider, p.provider_payment_id, u.email, p.amount_cents, p.currency, p.net_cents, p.tax_cents,
			p.vat_rate_basis_points, coalesce(p.tax_mode, 'vat'), p.vat_country, p.vat_evidence, coalesce(p.interval, 'month'),
			p.period_start, p.period_end, p.paid_at, $4
		from billing_payments p join users u on u.id = p.user_id
		where p.provider = $2 and p.provider_payment_id = $3 and p.user_id = $5
		returning `+receiptColumns, number, provider, paymentID, now, userID)
	if err != nil {
		return Receipt{}, false, err
	}
	receipts, err := scanReceipts(rows)
	if err != nil || len(receipts) == 0 {
		return Receipt{}, false, err
	}

	return receipts[0], true, nil
}

const receiptColumns = `number, coalesce(user_id, 0), provider_payment_id, coalesce(email, ''), amount_cents, currency, net_cents, tax_cents,
	vat_rate_basis_points, tax_mode, vat_country, vat_evidence, interval, period_start, period_end, paid_at, created_at`

func scanReceipts(rows *sql.Rows) ([]Receipt, error) {
	return scanReceiptsWith(rows, false)
}

// scanReceiptsWith scans receiptColumns, and with fate the payment's
// refunded and charged-back cents after them.
func scanReceiptsWith(rows *sql.Rows, fate bool) ([]Receipt, error) {
	defer rows.Close()
	receipts := []Receipt{}
	for rows.Next() {
		var r Receipt
		var currency string
		dest := []any{&r.Number, &r.UserID, &r.PaymentID, &r.Email, &r.Amount.Cents, &currency, &r.Net.Cents, &r.Tax.Cents,
			&r.RateBasisPoints, &r.TaxMode, &r.Country, &r.Evidence, &r.Interval, &r.PeriodStart, &r.PeriodEnd, &r.PaidAt, &r.CreatedAt}
		if fate {
			dest = append(dest, &r.Refunded.Cents, &r.ChargedBack.Cents)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		r.Amount.Currency, r.Net.Currency, r.Tax.Currency = currency, currency, currency
		r.Refunded.Currency, r.ChargedBack.Currency = currency, currency
		r.PeriodStart, r.PeriodEnd, r.PaidAt, r.CreatedAt = r.PeriodStart.UTC(), r.PeriodEnd.UTC(), r.PaidAt.UTC(), r.CreatedAt.UTC()
		receipts = append(receipts, r)
	}

	return receipts, rows.Err()
}

// BillingReceipts returns the person's receipts, newest first, each with
// what became of its payment (refunded, charged back): a period lost to a
// chargeback stays listed, marked.
func (s *Store) BillingReceipts(ctx context.Context, userID int64, limit int) ([]Receipt, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select `+receiptColumns+`,
			coalesce(p.refunded_cents, 0), coalesce(p.charged_back_cents, 0)
		from billing_receipts left join lateral (
			select refunded_cents, charged_back_cents from billing_payments p
			where p.provider = billing_receipts.provider and p.provider_payment_id = billing_receipts.provider_payment_id
		) p on true
		where billing_receipts.user_id = $1 order by number desc limit $2`, userID, limit)
	if err != nil {
		return nil, err
	}

	return scanReceiptsWith(rows, true)
}

func utc(t *time.Time) any {
	if t == nil {
		return nil
	}

	return t.UTC()
}

func date(t *time.Time) any {
	if t == nil {
		return nil
	}

	return t.UTC().Format(time.DateOnly)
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

// CheckoutPendingFor is how long after coming back from the checkout the
// Upgrade buttons wait for the payment.
const CheckoutPendingFor = 2 * time.Minute

// BillingState is what the Upgrade buttons need to know.
type BillingState struct {
	// Live: a subscription that still charges.
	Live bool
	// Pending: a first payment is being processed (back from the checkout a
	// moment ago and not read yet, or a payment Mollie hasn't settled).
	Pending bool
	// LastCheckout is the status of the first payment the person was last
	// sent to the checkout for ("open" until stored, "" without one):
	// Settings says "nothing was charged" after a checkout left unpaid.
	LastCheckout string
}

// BillingStateOf returns whether the person has a live subscription or a
// first payment being processed, and the status of the checkout they were
// last sent to.
func (s *Store) BillingStateOf(ctx context.Context, userID int64) (BillingState, error) {
	var st BillingState
	err := s.db(ctx).QueryRowContext(ctx, `
		with c as (
			select checkout_returned_at, checkout_payment_id from billing_customers where user_id = $1
		), last as (
			-- The checkout the person was last sent to: "open" until a sync
			-- has stored it.
			select coalesce(
				(select p.status from billing_payments p, c
					where p.user_id = $1 and p.provider_payment_id = c.checkout_payment_id),
				(select 'open' from c where c.checkout_payment_id is not null),
				'') as status
		)
		select
			exists (select from billing_subscriptions where user_id = $1 and status in ('pending', 'active')),
			-- Back from the checkout a moment ago, while Mollie hasn't
			-- settled it either way.
			coalesce((select c.checkout_returned_at > $2 from c), false)
				and (select status in ('open', 'pending', 'authorized') from last)
			or exists (select from billing_payments where user_id = $1 and sequence_type = 'first'
				and purpose in ('upgrade', 'makeup') and status in ('pending', 'authorized')),
			(select status from last)`,
		userID, s.now(ctx).Add(-CheckoutPendingFor)).Scan(&st.Live, &st.Pending, &st.LastCheckout)

	return st, err
}

// NoteCheckoutStarted records the first payment the person is sent to
// Mollie's checkout for.
func (s *Store) NoteCheckoutStarted(ctx context.Context, userID int64, paymentID string) error {
	_, err := s.exec(ctx, `update billing_customers set checkout_payment_id = $2 where user_id = $1`, userID, paymentID)

	return err
}

// BillingSubscription is a stored subscription.
type BillingSubscription struct {
	ID              string                     `json:"id"`
	Status          billing.SubscriptionStatus `json:"status"`
	Interval        billing.Interval           `json:"interval"`
	Amount          billing.Money              `json:"amount"`
	MandateID       string                     `json:"-"`
	StartDate       *time.Time                 `json:"startDate"`
	NextPaymentDate *time.Time                 `json:"nextPaymentDate"`
	CanceledAt      *time.Time                 `json:"canceledAt"`
	// EndedBy is store.EndedByPerson, EndedByApp, or "" (still live, or
	// ended by Mollie after the bank declined).
	EndedBy string `json:"-"`
}

// Live reports whether the subscription still charges.
func (b BillingSubscription) Live() bool {
	return b.Status.Live()
}

// BillingSubscriptions returns the person's subscriptions, the one that
// matters first: live before ended, newest first.
func (s *Store) BillingSubscriptions(ctx context.Context, userID int64) ([]BillingSubscription, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select provider_subscription_id, status, interval, amount_cents, currency, coalesce(mandate_id, ''), start_date,
			next_payment_date, canceled_at, coalesce(ended_by, '')
		from billing_subscriptions where user_id = $1
		order by status not in ('pending', 'active'), provider_created_at desc, id desc`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subs := []BillingSubscription{}
	for rows.Next() {
		var b BillingSubscription
		var status, interval string
		var start, next, canceled sql.NullTime
		if err := rows.Scan(&b.ID, &status, &interval, &b.Amount.Cents, &b.Amount.Currency, &b.MandateID, &start, &next, &canceled,
			&b.EndedBy); err != nil {
			return nil, err
		}
		b.Status, b.Interval = billing.SubscriptionStatus(status), billing.Interval(interval)
		b.StartDate, b.NextPaymentDate, b.CanceledAt = nullTime(start), nullTime(next), nullTime(canceled)
		subs = append(subs, b)
	}

	return subs, rows.Err()
}

// BillingAccount is where a person stands, as the last sync stored it.
type BillingAccount struct {
	CustomerID    string
	DashboardURL  string
	PaidUntil     *time.Time
	PastDueSince  *time.Time
	GraceEnds     *time.Time
	PaymentMethod string
	// MandateInvalid: the live subscription's payment method no longer
	// works.
	MandateInvalid bool
}

// BillingAccountOf returns the person's stored standing; ok is false
// without a customer.
func (s *Store) BillingAccountOf(ctx context.Context, userID int64) (a BillingAccount, ok bool, err error) {
	var dashboard, method sql.NullString
	var paidUntil, pastDue, graceEnds sql.NullTime
	err = s.db(ctx).QueryRowContext(ctx, `
		select provider_customer_id, dashboard_url, paid_until, past_due_since, grace_ends, payment_method, mandate_invalid
		from billing_customers where user_id = $1`, userID).
		Scan(&a.CustomerID, &dashboard, &paidUntil, &pastDue, &graceEnds, &method, &a.MandateInvalid)
	if isNoRows(err) {
		return a, false, nil
	}
	a.DashboardURL, a.PaymentMethod = dashboard.String, method.String
	a.PaidUntil, a.PastDueSince, a.GraceEnds = nullTime(paidUntil), nullTime(pastDue), nullTime(graceEnds)

	return a, err == nil, err
}

// planNow is the plan as domain.PlanAt works it out, in SQL, for the users
// row u at the time now (a placeholder): what lists and counts use, so they
// agree with the pages whether or not users.plan (a cache) is up to date.
func planNow(now string) string {
	return `case when (u.plan_override = 'paid' and (u.plan_override_until is null or u.plan_override_until > ` + now + `))
		or u.plan_paid_through > ` + now + ` then 'paid' else 'free' end`
}

// RefreshPlan sets the cached plan (users.plan) to what the dates give: a
// paid plan set by hand (plan_override, until its date), else what the
// payments pay for (plan_paid_through), else free. changed is false when
// the cache already said so.
func (s *Store) RefreshPlan(ctx context.Context, userID int64) (changed bool, plan domain.Plan, err error) {
	now := s.now(ctx)
	var p string
	err = s.db(ctx).QueryRowContext(ctx, `select `+planNow("$2")+` from users u where id = $1`, userID, now).Scan(&p)
	if err != nil {
		return false, "", err
	}
	plan, _ = domain.ParsePlan(p)
	n, err := s.exec(ctx, `update users set plan = $2, updated_at = $3 where id = $1 and plan is distinct from $2`, userID, p, now)

	return n > 0, plan, err
}

// RefreshPlans brings every cached plan up to date with the clock, asking
// nobody: the hourly check runs it whether or not billing is on. It returns
// the people whose cached plan changed.
func (s *Store) RefreshPlans(ctx context.Context) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		update users u set plan = `+planNow("$1")+`, updated_at = $1
		where u.plan is distinct from `+planNow("$1")+`
		returning id`, s.now(ctx))
	if err != nil {
		return nil, err
	}

	return scanIDs(rows)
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

// WasPaid reports whether the person ever paid for a period (whatever
// became of it).
func (s *Store) WasPaid(ctx context.Context, userID int64) (bool, error) {
	var paid bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from billing_payments where user_id = $1 and period_start is not null)
			or exists (select from billing_receipts where user_id = $1)`, userID).Scan(&paid)

	return paid, err
}

// DueBillingCustomers returns the people the hourly check syncs first: what
// they paid for ran out in the last week and they weren't synced since (the
// renewal's webhook may have been lost), or past the grace with a
// subscription that still charges (it must be cancelled), or with a
// refund Mollie refused (it is tried again). The longest due come first;
// people whose sync keeps failing are left alone until their back-off
// passes.
func (s *Store) DueBillingCustomers(ctx context.Context, now time.Time, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select c.user_id from billing_customers c join users u on u.id = c.user_id
		where (c.sync_retry_at is null or c.sync_retry_at <= $1)
			and ((c.plan_paid_through <= $1 and c.plan_paid_through > $1 - interval '7 days'
					and (c.synced_at is null or c.synced_at < c.plan_paid_through))
				or (c.grace_ends <= $1 and exists (select from billing_subscriptions s
					where s.user_id = c.user_id and s.status in ('pending', 'active')))
				or exists (select from billing_duplicates d where d.user_id = c.user_id and d.refund_error is not null))
		order by least(c.plan_paid_through, c.grace_ends) nulls first, c.user_id
		limit $2`, now.UTC(), limit)
	if err != nil {
		return nil, err
	}

	return scanIDs(rows)
}

// UnsyncedCustomers returns the people with a customer not synced since
// before, least recently synced first, leaving out those backing off: the
// daily sweep that catches a payment the app never heard of.
func (s *Store) UnsyncedCustomers(ctx context.Context, before, now time.Time, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select user_id from billing_customers
		where user_id is not null and (synced_at is null or synced_at < $1) and (sync_retry_at is null or sync_retry_at <= $2)
		order by synced_at nulls first, user_id
		limit $3`, before.UTC(), now.UTC(), limit)
	if err != nil {
		return nil, err
	}

	return scanIDs(rows)
}

// CountBillingCustomers counts the people with a customer.
func (s *Store) CountBillingCustomers(ctx context.Context) (int64, error) {
	var n int64
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from billing_customers where user_id is not null`).Scan(&n)

	return n, err
}

// Kinds of duplicates.
const (
	DuplicatePayment      = "payment"
	DuplicateSubscription = "subscription"
	// RefundMethod: the check amount of a payment-method change (only the
	// 0.01 EUR ones from before the zero-amount change were charged).
	RefundMethod = "method"
	// RefundClosed: a payment of a closed account, which gave no service.
	RefundClosed = "closed"
)

// BillingDuplicate is a payment the person made twice, or a second live
// subscription, which the app refunded or ended; or another refund the
// app made (RefundMethod, RefundClosed).
type BillingDuplicate struct {
	// UserID is 0 for a closed account.
	UserID     int64
	Provider   string
	CustomerID string
	// Kind is DuplicatePayment, DuplicateSubscription, RefundMethod or
	// RefundClosed.
	Kind     string
	ObjectID string
	KeptID   string
	// Refund is what was refunded (nothing for a subscription that hadn't
	// charged on its own).
	Refund billing.Refund
	// RefundError is why the refund failed; empty when it went through.
	RefundError string
}

// RecordBillingDuplicate notes a duplicate for the admin, or updates the
// note (a refund that failed and later went through).
func (s *Store) RecordBillingDuplicate(ctx context.Context, d BillingDuplicate) error {
	now := s.now(ctx)
	var amount any
	if d.Refund.ID != "" {
		amount = d.Refund.Amount.Cents
	}
	_, err := s.exec(ctx, `
		insert into billing_duplicates (user_id, provider, provider_customer_id, kind, provider_object_id, kept_object_id,
			refund_payment_id, refund_cents, refund_currency, refund_error, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11)
		on conflict (provider, provider_object_id) do update set refund_payment_id = excluded.refund_payment_id,
			refund_cents = excluded.refund_cents, refund_currency = excluded.refund_currency,
			refund_error = excluded.refund_error, updated_at = excluded.updated_at`,
		nullID(d.UserID), d.Provider, d.CustomerID, d.Kind, d.ObjectID, text(d.KeptID), text(d.Refund.PaymentID), amount,
		text(d.Refund.Amount.Currency), text(d.RefundError), now)

	return err
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}

	return id
}

// BillingEventDeliveries returns how often an object's webhook was called
// (0 when not noted yet).
func (s *Store) BillingEventDeliveries(ctx context.Context, id string) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `select deliveries from billing_events where id = $1`, id).Scan(&n)
	if isNoRows(err) {
		return 0, nil
	}

	return n, err
}

// MarkBillingEventProcessed records that the calls up to deliveries were
// processed. The job may finish before the request that queued it noted
// the call: the upsert then makes the row, and the request's note counts
// one more delivery, which the hourly check processes again (harmless: a
// sync only reads the provider's current state).
func (s *Store) MarkBillingEventProcessed(ctx context.Context, provider, id, kind string, deliveries int) error {
	now := s.now(ctx)
	_, err := s.exec(ctx, `
		insert into billing_events (id, provider, kind, received_at, deliveries, processed, processed_at)
		values ($1, $2, $3, $4, greatest($5, 1), greatest($5, 1), $4)
		on conflict (id) do update set processed = greatest(billing_events.processed, excluded.processed),
			processed_at = excluded.processed_at`,
		id, provider, kind, now, deliveries)

	return err
}

// NoteBillingEventFailure counts a failed attempt at an event in the
// hourly sweep and backs the sweep off it.
func (s *Store) NoteBillingEventFailure(ctx context.Context, id string) error {
	now := s.now(ctx)
	var attempts int
	err := s.db(ctx).QueryRowContext(ctx, `update billing_events set attempts = attempts + 1 where id = $1 returning attempts`, id).
		Scan(&attempts)
	if isNoRows(err) || err != nil {
		return err
	}
	_, err = s.exec(ctx, `update billing_events set retry_at = $2 where id = $1`, id, now.Add(min(SyncBackoff(attempts), 24*time.Hour)))

	return err
}

// UnprocessedEvent is a webhook call whose job didn't finish.
type UnprocessedEvent struct {
	ID       string
	Provider string
	Kind     string
}

// UnprocessedBillingEvents returns the calls received between from and
// until that weren't processed (a lost or failed job), oldest first,
// leaving out those backing off after failing in the sweep.
func (s *Store) UnprocessedBillingEvents(ctx context.Context, from, until time.Time, limit int) ([]UnprocessedEvent, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, provider, kind from billing_events
		where processed < deliveries and received_at >= $1 and received_at < $2
			and (retry_at is null or retry_at <= $4)
		order by received_at, id limit $3`, from.UTC(), until.UTC(), limit, s.now(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []UnprocessedEvent{}
	for rows.Next() {
		var e UnprocessedEvent
		if err := rows.Scan(&e.ID, &e.Provider, &e.Kind); err != nil {
			return nil, err
		}
		events = append(events, e)
	}

	return events, rows.Err()
}

// PruneBillingEvents forgets the processed calls received before before.
// Mollie calls again for a day at most, so a month is plenty.
func (s *Store) PruneBillingEvents(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from billing_events where received_at < $1 and processed >= deliveries`, before.UTC())
}

// BillingPerson is a person in the admin's billing list.
type BillingPerson struct {
	ID                 int64      `json:"id"`
	Handle             string     `json:"handle"`
	Plan               string     `json:"plan"`
	PlanOverride       bool       `json:"planOverride"`
	PlanOverrideUntil  *time.Time `json:"planOverrideUntil"`
	CustomerID         string     `json:"customerId"`
	DashboardURL       string     `json:"dashboardUrl"`
	SubscriptionStatus string     `json:"subscriptionStatus"`
	Interval           string     `json:"interval"`
	PaidUntil          *time.Time `json:"paidUntil"`
	PastDueSince       *time.Time `json:"pastDueSince"`
	// Duplicates counts the duplicates the app refunded; RefundFailed is
	// set when a refund didn't go through (it is tried again; an admin
	// looks if it stays).
	Duplicates   int  `json:"duplicates"`
	RefundFailed bool `json:"refundFailed"`
	// ChargedBack is the latest period whose payment the bank took back,
	// also an older one while later renewals are paid.
	ChargedBack *ChargedBackPeriod `json:"chargedBack"`
	// Bounces: a provider reported the address as a hard bounce.
	Bounces   bool      `json:"bounces"`
	CreatedAt time.Time `json:"createdAt"`
}

// ChargedBackPeriod is a paid period whose payment was charged back.
type ChargedBackPeriod struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// At is when the app first saw the chargeback.
	At *time.Time `json:"at"`
}

// BillingPeople lists people for the admin, newest first, from before the
// person with id after (0: from the newest), optionally only those whose
// handle starts with prefix, and only the paid ones; each with their
// subscription that matters.
func (s *Store) BillingPeople(ctx context.Context, prefix string, paidOnly bool, after int64, limit int) ([]BillingPerson, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select u.id, u.handle::text, `+planNow("$5")+`, u.plan_override is not null, u.plan_override_until,
			coalesce(c.provider_customer_id, ''), coalesce(c.dashboard_url, ''), coalesce(bs.status, ''),
			coalesce(bs.interval, ''), c.paid_until, c.past_due_since,
			coalesce(d.n, 0), coalesce(d.failed, false), cb.period_start, cb.period_end, cb.charged_back_at,
			exists (select 1 from email_bounces eb where eb.email_hmac = u.email_hmac and eb.kind = 'bounce'), u.created_at
		from users u
		left join billing_customers c on c.user_id = u.id
		left join lateral (
			select status, interval from billing_subscriptions
			where user_id = u.id
			order by status not in ('pending', 'active'), provider_created_at desc, id desc limit 1
		) bs on true
		left join lateral (
			select count(*) as n, bool_or(refund_error is not null) as failed from billing_duplicates where user_id = u.id
		) d on true
		left join lateral (
			select period_start, period_end, charged_back_at from billing_payments
			where user_id = u.id and charged_back_cents > 0 and period_start is not null
			order by charged_back_at desc nulls last, period_start desc limit 1
		) cb on true
		where ($1 = '' or u.handle::text like $1 || '%') and (not $2 or `+planNow("$5")+` = 'paid') and ($3 = 0 or u.id < $3)
		order by u.id desc limit $4`,
		strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix), paidOnly, after, limit, s.now(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := []BillingPerson{}
	for rows.Next() {
		var p BillingPerson
		var paidUntil, pastDue, until, cbStart, cbEnd, cbAt sql.NullTime
		if err := rows.Scan(&p.ID, &p.Handle, &p.Plan, &p.PlanOverride, &until, &p.CustomerID, &p.DashboardURL,
			&p.SubscriptionStatus, &p.Interval, &paidUntil, &pastDue, &p.Duplicates, &p.RefundFailed, &cbStart, &cbEnd, &cbAt,
			&p.Bounces, &p.CreatedAt); err != nil {
			return nil, err
		}
		if cbStart.Valid && cbEnd.Valid {
			p.ChargedBack = &ChargedBackPeriod{Start: cbStart.Time.UTC(), End: cbEnd.Time.UTC(), At: nullTime(cbAt)}
		}
		p.PaidUntil, p.PastDueSince, p.PlanOverrideUntil = nullTime(paidUntil), nullTime(pastDue), nullTime(until)
		p.CreatedAt = p.CreatedAt.UTC()
		people = append(people, p)
	}

	return people, rows.Err()
}

// CountPlans counts the people on the paid plan and in all.
func (s *Store) CountPlans(ctx context.Context) (paid, all int64, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `
		select count(*) filter (where `+planNow("$1")+` = 'paid'), count(*) from users u`, s.now(ctx)).Scan(&paid, &all)

	return paid, all, err
}

// HasLiveSubscription reports whether the person has a stored subscription
// that still charges.
func (s *Store) HasLiveSubscription(ctx context.Context, userID int64) (bool, error) {
	st, err := s.BillingStateOf(ctx, userID)

	return st.Live, err
}

// BillingYear is what people paid in one calendar year (Europe/Berlin),
// from the receipts (which stay when an account is closed), after
// refunds and chargebacks: in all, to other EU countries by the country
// evidence, and without evidence of a country (the receipt fell back to
// the home country). Under the small business rule the total to other EU
// countries decides when the rule stops working (docs/how-to/billing.md);
// AtMost counts the payments without evidence to it as well, the figure
// to watch.
type BillingYear struct {
	Year    int           `json:"year"`
	All     billing.Money `json:"all"`
	Abroad  billing.Money `json:"abroad"`
	Unknown billing.Money `json:"unknown"`
	AtMost  billing.Money `json:"atMost"`
}

// berlin is where the business's calendar year starts and ends.
var berlin = mustLocation("Europe/Berlin")

func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}

	return loc
}

// BillingYearOf sums the receipts paid in a calendar year in Berlin;
// abroad lists the other EU countries.
func (s *Store) BillingYearOf(ctx context.Context, year int, abroad []string) (BillingYear, error) {
	ys, err := s.BillingYears(ctx, []int{year}, abroad)
	if err != nil {
		return BillingYear{}, err
	}

	return ys[0], nil
}

// BillingYears sums the receipts of each of the given calendar years in
// Berlin, in one pass over the receipts; abroad lists the other EU
// countries. Only the few payments with a refund or a chargeback are
// joined (billing_payments_lost_index).
func (s *Store) BillingYears(ctx context.Context, years []int, abroad []string) ([]BillingYear, error) {
	eur := billing.Money{Currency: "EUR"}
	out := make([]BillingYear, len(years))
	if len(years) == 0 {
		return out, nil
	}
	args := []any{labelsArg(abroad)}
	var which strings.Builder
	which.WriteString("case")
	lo, hi := time.Time{}, time.Time{}
	for i, year := range years {
		out[i] = BillingYear{Year: year, All: eur, Abroad: eur, Unknown: eur, AtMost: eur}
		from := time.Date(year, 1, 1, 0, 0, 0, 0, berlin).UTC()
		to := time.Date(year+1, 1, 1, 0, 0, 0, 0, berlin).UTC()
		args = append(args, from, to)
		fmt.Fprintf(&which, " when r.paid_at >= $%d and r.paid_at < $%d then %d", len(args)-1, len(args), i)
		if lo.IsZero() || from.Before(lo) {
			lo = from
		}
		if to.After(hi) {
			hi = to
		}
	}
	which.WriteString(" end")
	args = append(args, lo, hi)
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i, coalesce(sum(kept), 0),
			coalesce(sum(kept) filter (where vat_country = any($1) and vat_evidence <> 'default'), 0),
			coalesce(sum(kept) filter (where vat_evidence = 'default'), 0)
		from (
			select `+which.String()+` as i,
				greatest(r.amount_cents - coalesce(p.refunded_cents, 0) - coalesce(p.charged_back_cents, 0), 0) as kept,
				r.vat_country, r.vat_evidence
			from billing_receipts r
			left join billing_payments p on p.provider = r.provider and p.provider_payment_id = r.provider_payment_id
				and (p.refunded_cents > 0 or p.charged_back_cents > 0)
			where r.currency = 'EUR' and r.paid_at >= $`+fmt.Sprint(len(args)-1)+` and r.paid_at < $`+fmt.Sprint(len(args))+`
		) x
		where i is not null
		group by i`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		var all, abroad, unknown int64
		if err := rows.Scan(&i, &all, &abroad, &unknown); err != nil {
			return nil, err
		}
		out[i].All.Cents, out[i].Abroad.Cents, out[i].Unknown.Cents = all, abroad, unknown
		out[i].AtMost.Cents = abroad + unknown
	}

	return out, rows.Err()
}

// BerlinYear is the calendar year in Berlin at t.
func BerlinYear(t time.Time) int {
	return t.In(berlin).Year()
}
