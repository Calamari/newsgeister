// Package billing is the paid plan's glue to Mollie (docs/how-to/billing.md,
// ADR 0008): the upgrade through a first payment at Mollie's hosted
// checkout, the subscription the app makes on the mandate that payment
// gives, cancelling, keeping, switching between monthly and yearly and
// changing the payment method on our own pages, the webhook and the jobs
// that keep users.plan in step with the payments, and the receipts. The
// browser never says which plan someone is on: the plan is derived from
// the payments as Mollie reports them.
package billing

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/urls"

	"app/internal/billing"
	"app/internal/domain"
	"app/internal/store"
	"app/models"
	"app/services"
)

// Queue is the queue the webhook calls are processed on.
const Queue = "billing"

// Jobs are the queued jobs of this package.
var Jobs = []any{SyncPayment{}, SyncCustomer{}, CheckSubscriptions{}, UpdateCustomerEmail{}}

// Intervals the person can pick in Settings.
const (
	Monthly = "monthly"
	Yearly  = "yearly"
)

// IntervalOf turns a form's interval into the provider's.
func IntervalOf(form string) billing.Interval {
	if form == Yearly {
		return billing.Yearly
	}

	return billing.Monthly
}

// FormInterval turns the provider's interval into the form's.
func FormInterval(i billing.Interval) string {
	if i == billing.Yearly {
		return Yearly
	}

	return Monthly
}

var (
	// ErrOff is returned when billing isn't set up.
	ErrOff = errors.New("billing is off")
	// ErrSubscribed is returned for an upgrade while the person has a
	// subscription at Mollie that still charges.
	ErrSubscribed = errors.New("you already have a subscription")
	// ErrNoSubscription is returned when there is nothing to change.
	ErrNoSubscription = errors.New("there is no subscription to change")
	// ErrPaid is returned for an upgrade when the person is on the paid
	// plan already (a plan set by hand, a period still paid for).
	ErrPaid = errors.New("you are on the paid plan already")
	// ErrPaymentPending is returned while a payment of the person is being
	// processed (a SEPA payment takes days); changing things then could
	// charge twice.
	ErrPaymentPending = errors.New("a payment is being processed")
	// ErrNotPaidThrough is returned for Keep and a switch without a paid
	// period ahead, or while a payment is owed.
	ErrNotPaidThrough = errors.New("there is no paid period to continue from")
	// ErrSameInterval is returned for a switch to the interval the
	// subscription has.
	ErrSameInterval = errors.New("the subscription has that interval already")
	// ErrNoMandate is returned when no payment method can be charged; the
	// person pays again through the checkout.
	ErrNoMandate = errors.New("there is no payment method to charge")
	// ErrBusy is returned when other syncs of the same person kept writing
	// first; the job tries again.
	ErrBusy = errors.New("billing: the person's payments kept changing while being synced")
)

// Enabled reports whether billing is set up.
func Enabled(ctx context.Context) bool {
	return services.From(ctx).Billing.Enabled
}

// Price is a price of the paid plan.
type Price struct {
	// Amount is the gross amount as Mollie writes it: "4.90".
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	Cents    int64  `json:"cents"`
}

func priceOf(m billing.Money) *Price {
	if m.Cents == 0 {
		return nil
	}

	return &Price{Amount: m.Value(), Currency: m.Currency, Cents: m.Cents}
}

// Prices are the plan's prices from the configuration; nil when billing is
// off.
type Prices struct {
	Monthly *Price `json:"monthly"`
	Yearly  *Price `json:"yearly"`
}

// ReadPrices returns the configured prices.
func ReadPrices(ctx context.Context) Prices {
	cfg := services.From(ctx).Billing
	if !cfg.Enabled {
		return Prices{}
	}

	return Prices{Monthly: priceOf(cfg.PriceMonthly), Yearly: priceOf(cfg.PriceYearly)}
}

// key is an idempotency key for Mollie: keyed with the install's secret,
// so two installs on one Mollie account don't share keys. Mollie keeps a
// key for an hour and refuses it with other parameters.
func key(ctx context.Context, format string, args ...any) string {
	mac := hmac.New(sha256.New, services.From(ctx).Billing.CustomerKey)
	fmt.Fprintf(mac, format, args...)

	return "ng-" + hex.EncodeToString(mac.Sum(nil))[:40]
}

// customer returns the person's Mollie customer, making it on first use.
// Mollie is asked outside any transaction; the customer is made under an
// idempotency key of the person's own and stored at once, so two requests
// at once (or a retry after a failed upgrade) get the same customer, which
// the insert keeps once.
func customer(ctx context.Context, client billing.Provider, user *models.User) (string, error) {
	svc := services.From(ctx)
	id, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil || ok {
		return id, err
	}
	made, err := client.CreateCustomer(ctx, billing.NewCustomer{UserID: user.ID, Email: user.Email,
		IdempotencyKey: key(ctx, "customer:%d:%s", user.ID, user.Email)})
	if err != nil {
		return "", err
	}
	id, err = svc.Store.AddBillingCustomer(ctx, user.ID, client.Name(), made)
	if err == nil && id != made.ID {
		// Only when the email changed between two first clicks at once.
		slog.WarnContext(ctx, "A second Mollie customer was made for a person and isn't used.", "user", user.ID, "customer", made.ID, "kept", id)
	}

	return id, err
}

// webhookURL is where Mollie calls about the payments.
func webhookURL(ctx context.Context) string {
	if base := services.From(ctx).Billing.WebhookBase; base != "" {
		return base + "/billing/webhook"
	}

	return urls.To(ctx, "/billing/webhook")
}

// description names the plan on Mollie's checkout, in the dashboard and on
// bank statements. Mollie wants the descriptions of a customer's active
// subscriptions to differ, which refuses a second active subscription of
// the same interval as well.
func description(interval billing.Interval) string {
	if interval == billing.Yearly {
		return "NewsGeister paid plan, yearly"
	}

	return "NewsGeister paid plan, monthly"
}

// account is what Mollie has for a person, read outside any transaction.
type account struct {
	subs     []billing.Subscription
	payments []billing.Payment
	mandates []billing.Mandate
}

// paymentsRead bounds how many payments a sync reads (newest first): about
// twenty years of monthly payments.
const paymentsRead = 250

func read(ctx context.Context, client billing.Provider, customerID string) (account, error) {
	var a account
	var err error
	if a.subs, err = client.Subscriptions(ctx, customerID); err != nil {
		return a, err
	}
	if a.payments, err = client.CustomerPayments(ctx, customerID, paymentsRead); err != nil {
		return a, err
	}
	a.mandates, err = client.Mandates(ctx, customerID)

	return a, err
}

func (a account) live() []billing.Subscription {
	live := []billing.Subscription{}
	for _, s := range a.subs {
		if s.Live() {
			live = append(live, s)
		}
	}
	slices.SortFunc(live, func(x, y billing.Subscription) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
	})

	return live
}

func (a account) standing(ctx context.Context) billing.Standing {
	return billing.StandingOf(a.payments, a.subs, date.Now(ctx), services.From(ctx).Billing.Grace)
}

// pending reports whether a payment is on its way (a SEPA payment takes
// days).
func (a account) pending() bool {
	return slices.ContainsFunc(a.payments, func(p billing.Payment) bool {
		return (p.Status == billing.PaymentPending || p.Status == billing.PaymentAuthorized) && p.Metadata.Purpose != billing.PurposeMethod
	})
}

// mandate returns the mandate to charge: the one the newest paid first
// payment gave, if still valid, else the newest valid one.
func (a account) mandate() (billing.Mandate, bool) {
	valid := map[string]billing.Mandate{}
	var newest billing.Mandate
	for _, m := range a.mandates {
		if m.Valid() {
			valid[m.ID] = m
			if newest.ID == "" || m.CreatedAt.After(newest.CreatedAt) {
				newest = m
			}
		}
	}
	if p, ok := a.newestFirstPayment(); ok {
		if m, ok := valid[p.MandateID]; ok {
			return m, true
		}
	}

	return newest, newest.ID != ""
}

// newestFirstPayment is the newest paid first payment (of any purpose):
// the person's latest choice of payment method.
func (a account) newestFirstPayment() (billing.Payment, bool) {
	var newest billing.Payment
	for _, p := range a.payments {
		if p.SequenceType == "first" && p.Status == billing.PaymentPaid && p.MandateID != "" &&
			(newest.ID == "" || p.CreatedAt.After(newest.CreatedAt)) {
			newest = p
		}
	}

	return newest, newest.ID != ""
}

func (a account) madeFor(paymentID string) bool {
	return slices.ContainsFunc(a.subs, func(s billing.Subscription) bool { return s.Metadata.FirstPayment == paymentID })
}

// StartUpgrade starts the upgrade of the signed-in person and returns
// Mollie's checkout to send them to: a first payment of the first
// period's price, which gives a mandate; the subscription is made on it
// when the payment is paid (Sync). It asks Mollie, not the stored rows:
// someone with a subscription that still charges gets ErrSubscribed, and
// someone with a payment on its way ErrPaymentPending. An open first
// payment of the same choice is reused; another open one is cancelled
// where Mollie lets it be (else it expires). Whatever slips through (two
// checkouts paid at once) is refunded by Sync.
func StartUpgrade(ctx context.Context, user *models.User, interval string) (string, error) {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return "", ErrOff
	}
	if user.CurrentPlan(ctx) == domain.PlanPaid {
		return "", ErrPaid
	}
	client := svc.Billing.Interactive
	customerID, err := customer(ctx, client, user)
	if err != nil {
		return "", err
	}
	subs, err := client.Subscriptions(ctx, customerID)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(subs, billing.Subscription.Live) {
		storeNow(ctx, user.ID)
		return "", ErrSubscribed
	}
	i := IntervalOf(interval)

	return checkout(ctx, client, user, customerID, subs, billing.NewFirstPayment{
		Amount:      svc.Billing.Price(i),
		Description: description(i),
		Metadata:    billing.Metadata{UserID: user.ID, Purpose: billing.PurposeUpgrade, Interval: i},
	})
}

// checkout starts a first payment (or reuses an open one of the same
// choice) and returns its checkout page.
func checkout(ctx context.Context, client billing.Provider, user *models.User, customerID string, subs []billing.Subscription, want billing.NewFirstPayment) (string, error) {
	payments, err := client.CustomerPayments(ctx, customerID, 25)
	if err != nil {
		return "", err
	}
	a := account{subs: subs, payments: payments}
	latest := ""
	if len(payments) > 0 {
		latest = payments[0].ID
	}
	for _, p := range payments {
		if p.SequenceType != "first" || p.Metadata.Purpose == "" {
			continue
		}
		switch {
		case p.Status == billing.PaymentPending || p.Status == billing.PaymentAuthorized:
			storeNow(ctx, user.ID)
			return "", ErrPaymentPending
		case p.Settled() && p.Metadata.Purpose == billing.PurposeUpgrade && !a.madeFor(p.ID) && time.Since(p.CreatedAt) < 48*time.Hour:
			// Paid a moment ago; the webhook's job hasn't made the
			// subscription yet.
			storeNow(ctx, user.ID)
			return "", ErrPaymentPending
		case p.Status == billing.PaymentOpen:
			if p.CheckoutURL != "" && p.Metadata == want.Metadata && p.Amount == want.Amount {
				return p.CheckoutURL, services.From(ctx).Store.NoteCheckoutStarted(ctx, user.ID, p.ID)
			}
			if p.Cancelable {
				if err := client.CancelPayment(ctx, p.ID); err != nil && !errors.Is(err, billing.ErrNotFound) {
					return "", err
				}
			}
		}
	}
	want.CustomerID = customerID
	want.RedirectURL = urls.To(ctx, "/settings?payment=return#plan")
	want.WebhookURL = webhookURL(ctx)
	md := want.Metadata
	want.IdempotencyKey = key(ctx, "first:%d:%s:%s:%s:%d:%s", user.ID, md.Purpose, md.Interval, md.Subscription, want.Amount.Cents, latest)
	p, err := client.CreateFirstPayment(ctx, want)
	if err != nil {
		return "", err
	}
	if p.CheckoutURL == "" {
		return "", fmt.Errorf("billing: Mollie gave payment %s no checkout page", p.ID)
	}

	return p.CheckoutURL, services.From(ctx).Store.NoteCheckoutStarted(ctx, user.ID, p.ID)
}

// storeNow syncs the person in the background when Mollie has something
// the stored rows may not have yet, so Settings shows it.
func storeNow(ctx context.Context, userID int64) {
	if _, err := queue.Dispatch(ctx, SyncCustomer{UserID: userID}); err != nil {
		slog.ErrorContext(ctx, "Queueing a billing sync failed.", "user", userID, "error", err)
	}
}

// MethodChange is the method payment's amount: the smallest Mollie takes
// for a first payment with every method, refunded as soon as it is paid.
var MethodChange = billing.Money{Cents: 1, Currency: "EUR"}

// ChangePaymentMethod sends the person to Mollie's checkout to give a new
// payment method. While a payment is owed, the checkout takes it (the
// period left unpaid, at the subscription's price), and the subscription
// charges the new method from then on. Otherwise it takes 0.01 EUR, which
// is refunded at once; the new mandate then replaces the subscription's.
func ChangePaymentMethod(ctx context.Context, user *models.User) (string, error) {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return "", ErrOff
	}
	customerID, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNoSubscription
	}
	client := svc.Billing.Interactive
	a, err := read(ctx, client, customerID)
	if err != nil {
		return "", err
	}
	live := a.live()
	if len(live) == 0 {
		return "", ErrNoSubscription
	}
	sub := live[0]
	st := a.standing(ctx)
	want := billing.NewFirstPayment{
		Amount:      MethodChange,
		Description: "NewsGeister: new payment method (0.01 EUR, refunded at once)",
		Metadata:    billing.Metadata{UserID: user.ID, Purpose: billing.PurposeMethod, Subscription: sub.ID},
	}
	if st.PastDueSince != nil {
		want = billing.NewFirstPayment{
			Amount:      sub.Amount,
			Description: description(sub.Interval) + ": the open payment",
			Metadata:    billing.Metadata{UserID: user.ID, Purpose: billing.PurposeMakeUp, Interval: sub.Interval, Subscription: sub.ID},
		}
	}

	return checkout(ctx, client, user, customerID, a.subs, want)
}

// Cancel ends every live subscription of the person at Mollie, which
// cancels at once: nothing more is charged. The person keeps the paid plan
// until the end of the period they paid for, and can Keep until then.
func Cancel(ctx context.Context, user *models.User) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return ErrOff
	}
	customerID, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoSubscription
	}
	client := svc.Billing.Interactive
	subs, err := client.Subscriptions(ctx, customerID)
	if err != nil {
		return err
	}
	var errs []error
	cancelled := false
	for _, sub := range subs {
		if !sub.Live() {
			continue
		}
		if _, err := client.CancelSubscription(ctx, customerID, sub.ID); err != nil {
			errs = append(errs, err)
			continue
		}
		cancelled = true
	}
	if !cancelled && len(errs) == 0 {
		return ErrNoSubscription
	}
	if cancelled {
		errs = append(errs, sync(ctx, user.ID, client))
	}

	return errors.Join(errs...)
}

// Keep takes a cancellation back before the paid period ends: a new
// subscription on the same mandate, at the same price and interval,
// starting when the paid period ends. Nothing is charged now.
func Keep(ctx context.Context, user *models.User) error {
	return resume(ctx, user, "")
}

// SwitchInterval changes between monthly and yearly: the subscription is
// cancelled and a new one at the configured price of the other interval
// starts on the same mandate when the paid period ends.
func SwitchInterval(ctx context.Context, user *models.User, interval string) error {
	return resume(ctx, user, IntervalOf(interval))
}

func resume(ctx context.Context, user *models.User, to billing.Interval) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return ErrOff
	}
	customerID, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoSubscription
	}
	client := svc.Billing.Interactive
	a, err := read(ctx, client, customerID)
	if err != nil {
		return err
	}
	if len(a.subs) == 0 {
		return ErrNoSubscription
	}
	live := a.live()
	if to == "" && len(live) > 0 {
		// Nothing to take back: it goes on.
		return sync(ctx, user.ID, client)
	}
	if to != "" && len(live) == 0 {
		return ErrNoSubscription
	}
	st := a.standing(ctx)
	if st.PaidUntil == nil || !st.PaidUntil.After(date.Now(ctx)) || st.PastDueSince != nil {
		return ErrNotPaidThrough
	}
	if a.pending() {
		return ErrPaymentPending
	}
	last := slices.MaxFunc(a.subs, func(x, y billing.Subscription) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
	})
	interval, amount := last.Interval, last.Amount
	if to != "" {
		if to == live[0].Interval {
			return ErrSameInterval
		}
		interval, amount = to, svc.Billing.Price(to)
	}
	mandate, ok := a.mandate()
	if !ok {
		return ErrNoMandate
	}
	for _, sub := range live {
		if _, err := client.CancelSubscription(ctx, customerID, sub.ID); err != nil {
			return err
		}
	}
	_, err = client.CreateSubscription(ctx, billing.NewSubscription{
		CustomerID: customerID, MandateID: mandate.ID, Amount: amount, Interval: interval,
		StartDate: st.PaidUntil.UTC(), Description: description(interval), WebhookURL: webhookURL(ctx),
		Metadata:       billing.Metadata{UserID: user.ID},
		IdempotencyKey: key(ctx, "resume:%d:%s:%s", user.ID, last.ID, interval),
	})
	if err != nil {
		// The old one is cancelled: the person keeps the paid period and
		// can Keep from Settings.
		slog.ErrorContext(ctx, "Making the continuing subscription at Mollie failed.", "user", user.ID, "interval", interval, "error", err)
		return errors.Join(err, sync(ctx, user.ID, client))
	}

	return sync(ctx, user.ID, client)
}

// Sync reads the person's subscriptions, payments and mandates from
// Mollie, acts on them (makes the subscription for a paid first payment,
// refunds a payment made twice, ends a second subscription, moves the
// subscription to a new mandate, cancels it after the grace), and stores
// the result: where the person stands, their receipts and their plan.
// Mollie is read and changed outside any transaction; the write happens
// only if no other sync wrote since this one started, else it reads again:
// whatever order the webhooks come in, what stays is Mollie's latest state.
func Sync(ctx context.Context, userID int64) error {
	return sync(ctx, userID, services.From(ctx).Billing.Provider)
}

// syncAttempts bounds how often a sync reads Mollie again because another
// one wrote first (with a short random wait, so syncs that met don't meet
// again); settleRounds how many changes one sync makes at Mollie (one per
// round, each followed by a fresh read).
const (
	syncAttempts = 6
	settleRounds = 8
)

func sync(ctx context.Context, userID int64, client billing.Provider) error {
	svc := services.From(ctx)
	for attempt := range syncAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(rand.Int64N(int64(50 * time.Millisecond * time.Duration(attempt))))):
			}
		}
		start, ok, err := svc.Store.StartBillingSync(ctx, userID)
		if err != nil || !ok {
			return err
		}
		var a account
		failed := map[string]error{}
		for range settleRounds {
			if a, err = read(ctx, client, start.CustomerID); err != nil {
				return err
			}
			if !settle(ctx, client, userID, start.CustomerID, a, failed) {
				break
			}
		}
		seen, err := svc.Store.ChargebacksSeen(ctx, userID)
		if err != nil {
			return err
		}
		now := date.Now(ctx)
		for i, p := range a.payments {
			if p.ChargedBack.Cents > 0 {
				at, ok := seen[p.ID]
				if !ok {
					at = now
				}
				a.payments[i].ChargedBackAt = &at
			}
		}
		st := a.standing(ctx)
		method := ""
		if m, ok := a.mandate(); ok {
			method = m.Summary
		}
		if live := a.live(); len(live) > 0 {
			for _, m := range a.mandates {
				if m.ID == live[0].MandateID {
					method = m.Summary
				}
			}
		}
		var written, changed bool
		var plan domain.Plan
		var receipts []store.Receipt
		if err := db.Transaction(ctx, func(ctx context.Context) error {
			written, changed, plan, receipts, err = svc.Store.FinishBillingSync(ctx, userID, start, store.BillingSync{
				Provider: client.Name(), Standing: st, Subscriptions: a.subs, Payments: a.payments,
				PaymentMethod: method, Tax: svc.Billing.Tax,
			})
			return err
		}); err != nil {
			return err
		}
		if written {
			if changed {
				slog.InfoContext(ctx, "The plan changed with the payments.", "user", userID, "plan", plan)
			}
			errs := []error{sendReceipts(ctx, receipts)}
			for id, err := range failed {
				errs = append(errs, fmt.Errorf("billing: changing %s at Mollie: %w", id, err))
			}
			return errors.Join(errs...)
		}
	}

	return ErrBusy
}

// settle makes at most one change at Mollie that the person's state calls
// for, and reports whether it tried one (the caller reads again). A change
// that fails is noted in failed by the object's id and left alone for the
// rest of the sync, so one refund Mollie refuses doesn't hold up the rest;
// the sync then reports the failures, and its job tries again later.
func settle(ctx context.Context, client billing.Provider, userID int64, customerID string, a account, failed map[string]error) bool {
	try := func(id string, err error) bool {
		if err != nil {
			failed[id] = err
		}
		return true
	}
	live := a.live()
	if len(live) > 1 && failed[live[1].ID] == nil {
		return try(live[1].ID, endDuplicate(ctx, client, userID, customerID, a, live[0], live[1]))
	}
	firsts := []billing.Payment{}
	for _, p := range a.payments {
		if p.SequenceType == "first" && p.Status == billing.PaymentPaid && p.Metadata.Purpose != "" && failed[p.ID] == nil {
			firsts = append(firsts, p)
		}
	}
	slices.SortFunc(firsts, func(x, y billing.Payment) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
	})
	for _, p := range firsts {
		switch p.Metadata.Purpose {
		case billing.PurposeMethod:
			// Only there to give the mandate: refunded in full.
			if left := p.Amount.Cents - p.Refunded.Cents - p.ChargedBack.Cents; left > 0 {
				_, err := client.Refund(ctx, billing.NewRefund{PaymentID: p.ID, Amount: billing.Money{Cents: left, Currency: p.Amount.Currency},
					Description: "New payment method: the check amount back", IdempotencyKey: key(ctx, "refund-method:%s", p.ID)})
				return try(p.ID, err)
			}
		case billing.PurposeUpgrade, billing.PurposeMakeUp:
			if !p.Settled() || a.madeFor(p.ID) {
				continue
			}
			if p.Metadata.Purpose == billing.PurposeMakeUp && paidFor(a.subs, p) {
				continue
			}
			if len(live) > 0 {
				return try(p.ID, refundDuplicate(ctx, client, userID, customerID, p, live[0].ID))
			}
			if p.MandateID == "" {
				return try(p.ID, fmt.Errorf("billing: paid first payment %s has no mandate; no subscription was made", p.ID))
			}
			start := date.Now(ctx)
			if period, ok := a.standing(ctx).Periods[p.ID]; ok && period.End.After(start) {
				start = period.End
			}
			interval := cmp.Or(p.Metadata.Interval, billing.Monthly)
			_, err := client.CreateSubscription(ctx, billing.NewSubscription{
				CustomerID: customerID, MandateID: p.MandateID, Amount: p.Amount, Interval: interval,
				StartDate: start.UTC(), Description: description(interval), WebhookURL: webhookURL(ctx),
				Metadata:       billing.Metadata{UserID: userID, FirstPayment: p.ID},
				IdempotencyKey: key(ctx, "subscription:%s", p.ID),
			})
			if err == nil {
				slog.InfoContext(ctx, "A subscription was made after the first payment.", "user", userID, "payment", p.ID, "interval", interval)
			}
			return try(p.ID, err)
		}
	}
	// A new payment method replaces the subscription's mandate.
	if p, ok := a.newestFirstPayment(); ok && len(live) == 1 && failed[live[0].ID] == nil && live[0].MandateID != p.MandateID &&
		p.PaidAt != nil && !live[0].CreatedAt.After(*p.PaidAt) && slices.ContainsFunc(a.mandates, func(m billing.Mandate) bool {
		return m.ID == p.MandateID && m.Valid()
	}) {
		_, err := client.UpdateSubscriptionMandate(ctx, customerID, live[0].ID, p.MandateID)
		return try(live[0].ID, err)
	}
	if st := a.standing(ctx); st.CancelNow && len(live) > 0 && failed[live[0].ID] == nil {
		slog.WarnContext(ctx, "A payment stayed unpaid beyond the grace: the subscription is cancelled.", "user", userID,
			"subscription", live[0].ID, "past_due_since", st.PastDueSince)
		_, err := client.CancelSubscription(ctx, customerID, live[0].ID)
		return try(live[0].ID, err)
	}

	return false
}

// paidFor reports whether a make-up payment paid for the subscription it
// was made for: that subscription is live, or ended only after the payment
// (cancelled or switched by the person since). Only a subscription the app
// ended at the grace while the person was paying leaves the payment
// without one, so it then starts a subscription like an upgrade.
func paidFor(subs []billing.Subscription, p billing.Payment) bool {
	return slices.ContainsFunc(subs, func(s billing.Subscription) bool {
		if s.ID != p.Metadata.Subscription {
			return false
		}
		return s.Live() || s.CanceledAt == nil || p.PaidAt == nil || !s.CanceledAt.Before(*p.PaidAt)
	})
}

// refundDuplicate refunds a first payment in full that was paid while the
// person already had a subscription (two checkouts paid at once).
func refundDuplicate(ctx context.Context, client billing.Provider, userID int64, customerID string, p billing.Payment, kept string) error {
	record := store.BillingDuplicate{UserID: userID, Provider: client.Name(), CustomerID: customerID,
		Kind: store.DuplicatePayment, ObjectID: p.ID, KeptID: kept}
	left := billing.Money{Cents: p.Amount.Cents - p.Refunded.Cents, Currency: p.Amount.Currency}
	refund, err := client.Refund(ctx, billing.NewRefund{PaymentID: p.ID, Amount: left,
		Description: "Paid twice: refunded in full", IdempotencyKey: key(ctx, "refund-duplicate:%s", p.ID)})
	record.Refund = refund
	if err != nil {
		record.RefundError = err.Error()
	}
	slog.ErrorContext(ctx, "A person paid twice for the plan: the second payment was refunded in full.",
		"user", userID, "customer", customerID, "kept", kept, "payment", p.ID, "amount", left.String(), "refund_error", record.RefundError)
	if rerr := services.From(ctx).Store.RecordBillingDuplicate(ctx, record); rerr != nil {
		err = errors.Join(err, rerr)
	}

	return err
}

// endDuplicate ends a second live subscription at once (kept is the
// oldest, so every sync picks the same one) and refunds what it charged on
// its own: its first payment, unless it is the kept one's too, and its
// paid renewals.
func endDuplicate(ctx context.Context, client billing.Provider, userID int64, customerID string, a account, kept, dup billing.Subscription) error {
	record := store.BillingDuplicate{UserID: userID, Provider: client.Name(), CustomerID: customerID,
		Kind: store.DuplicateSubscription, ObjectID: dup.ID, KeptID: kept.ID}
	var errs []error
	if _, err := client.CancelSubscription(ctx, customerID, dup.ID); err != nil {
		errs = append(errs, err)
	}
	for _, p := range a.payments {
		own := p.SubscriptionID == dup.ID || (p.ID == dup.Metadata.FirstPayment && p.ID != kept.Metadata.FirstPayment)
		left := p.Amount.Cents - p.Refunded.Cents - p.ChargedBack.Cents
		if !own || p.Status != billing.PaymentPaid || left <= 0 {
			continue
		}
		refund, err := client.Refund(ctx, billing.NewRefund{PaymentID: p.ID, Amount: billing.Money{Cents: left, Currency: p.Amount.Currency},
			Description: "Second subscription: refunded in full", IdempotencyKey: key(ctx, "refund-duplicate:%s", p.ID)})
		record.Refund = refund
		if err != nil {
			record.RefundError = err.Error()
			errs = append(errs, err)
		}
	}
	err := errors.Join(errs...)
	slog.ErrorContext(ctx, "A person had a second live subscription: it was ended and its payments refunded.",
		"user", userID, "customer", customerID, "kept", kept.ID, "duplicate", dup.ID, "error", err)
	if rerr := services.From(ctx).Store.RecordBillingDuplicate(ctx, record); rerr != nil {
		err = errors.Join(err, rerr)
	}

	return err
}

// CloseAccount ends the person's Mollie subscriptions and cancels their
// open payments, then removes their billing rows. Account deletion (phase
// 8) must call it before deleting the user: the billing tables refuse the
// deletion otherwise, so nobody is charged for an account that no longer
// exists. It asks Mollie, not the stored rows, so a subscription the app
// hasn't stored yet is ended too. Mollie keeps the customer and its
// payments, and the app keeps the receipts, as bookkeeping requires.
func CloseAccount(ctx context.Context, userID int64) error {
	svc := services.From(ctx)
	customerID, ok, err := svc.Store.BillingCustomer(ctx, userID)
	if err != nil {
		return err
	}
	if ok && !svc.Billing.Enabled {
		live, err := svc.Store.HasLiveSubscription(ctx, userID)
		if err != nil {
			return err
		}
		if live {
			return fmt.Errorf("billing: user %d has a live subscription but billing is off; end it in the Mollie dashboard first", userID)
		}
	}
	if ok && svc.Billing.Enabled {
		client := svc.Billing.Provider
		a, err := read(ctx, client, customerID)
		if err != nil {
			return err
		}
		for _, sub := range a.live() {
			if _, err := client.CancelSubscription(ctx, customerID, sub.ID); err != nil {
				return err
			}
		}
		for _, p := range a.payments {
			if p.Status == billing.PaymentOpen && p.Cancelable {
				if err := client.CancelPayment(ctx, p.ID); err != nil && !errors.Is(err, billing.ErrNotFound) {
					return err
				}
			}
		}
	}

	return svc.Store.DeleteBilling(ctx, userID)
}
