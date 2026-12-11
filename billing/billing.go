// Package billing is the paid plan's glue to Mollie (docs/how-to/billing.md,
// ADR 0008): the upgrade through a first payment at Mollie's hosted
// checkout, the subscription the app makes on the mandate that payment
// gives, cancelling, keeping, switching between monthly and yearly and
// changing the payment method on our own pages, the webhook and the jobs
// that keep the paid period in step with the payments, and the receipts.
// The browser never says which plan someone is on: the plan is worked out
// from the period the payments pay for, as Mollie reports them.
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
	gosync "sync"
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
var Jobs = []any{SyncPayment{}, SyncCustomer{}, SyncClosed{}, CheckSubscriptions{}, UpdateCustomerEmail{}}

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
	// ErrCancelled is returned by Keep when the person cancelled at the
	// same moment: the cancellation wins, and what Keep made is ended.
	ErrCancelled = errors.New("the subscription was cancelled at the same moment")
)

// expected are the answers an action gives on purpose; anything else is
// Mollie failing or not answering in time.
var expected = []error{ErrOff, ErrSubscribed, ErrNoSubscription, ErrPaid, ErrPaymentPending, ErrNotPaidThrough,
	ErrSameInterval, ErrNoMandate, ErrCancelled}

// Expected reports whether err is one of the answers an action gives on
// purpose (not Mollie failing).
func Expected(err error) bool {
	return slices.ContainsFunc(expected, func(e error) bool { return errors.Is(err, e) })
}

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

// action is one thing a person asked for in Settings. Mollie is asked
// within the action's deadline (mollie: services.Billing.ActionTimeout,
// 20 seconds, well within the route's 30, so the person always gets the
// app's own answer, "Mollie didn't answer, try again in a moment") with
// the interactive client: one
// attempt per call, a second only if the deadline leaves room. The
// database is read with the request's context and written with stored(),
// so what Mollie changed is stored even if the request ends meanwhile.
type action struct {
	ctx    context.Context
	mollie context.Context
	client billing.Provider
	user   *models.User
}

// begin starts an action; finish must be deferred with the action's
// error. When the action failed other than on purpose (Mollie failed or
// didn't answer in time), the person is synced in the background, so the
// stored rows catch up with whatever Mollie did.
func begin(ctx context.Context, user *models.User) (*action, func(*error), error) {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil, nil, ErrOff
	}
	mollie, cancel := context.WithTimeout(ctx, svc.Billing.ActionTimeout)
	a := &action{ctx: ctx, mollie: mollie, client: svc.Billing.Interactive, user: user}

	return a, func(err *error) {
		cancel()
		if *err != nil && !Expected(*err) {
			storeNow(a.stored(), user.ID)
		}
	}, nil
}

// stored is the context to write what Mollie just changed with: the
// request's values without its end.
func (a *action) stored() context.Context {
	return context.WithoutCancel(a.ctx)
}

// note stores a subscription the action changed at Mollie at once, with
// when the paid plan ends now (store.NoteBillingSubscription).
func (a *action) note(sub billing.Subscription, endedBy string) error {
	return noteSubscription(a.stored(), a.client.Name(), a.user.ID, sub, endedBy)
}

func noteSubscription(ctx context.Context, provider string, userID int64, sub billing.Subscription, endedBy string) error {
	svc := services.From(ctx)

	return db.Transaction(ctx, func(ctx context.Context) error {
		return svc.Store.NoteBillingSubscription(ctx, userID, provider, sub, endedBy, svc.Billing.Grace)
	})
}

// newCustomer makes the person's Mollie customer, under an idempotency key
// of the person's own, and stores it: two first clicks at once get the
// same customer, which the insert keeps once.
func (a *action) newCustomer() (string, error) {
	svc := services.From(a.ctx)
	made, err := a.client.CreateCustomer(a.mollie, billing.NewCustomer{UserID: a.user.ID, Email: a.user.Email,
		IdempotencyKey: key(a.ctx, "customer:%d:%s", a.user.ID, a.user.Email)})
	if err != nil {
		return "", err
	}
	id, err := svc.Store.AddBillingCustomer(a.stored(), a.user.ID, a.client.Name(), made)
	if err == nil && id != made.ID {
		// Only when the email changed between two first clicks at once.
		slog.WarnContext(a.ctx, "A second Mollie customer was made for a person and isn't used.", "user", a.user.ID, "customer", made.ID, "kept", id)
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

// read asks Mollie for the customer's subscriptions, payments and
// mandates, the three at once.
func read(ctx context.Context, client billing.Provider, customerID string) (account, error) {
	var a account
	var errs [3]error
	var wg gosync.WaitGroup
	wg.Go(func() { a.subs, errs[0] = client.Subscriptions(ctx, customerID) })
	wg.Go(func() { a.payments, errs[1] = client.CustomerPayments(ctx, customerID, paymentsRead) })
	wg.Go(func() { a.mandates, errs[2] = client.Mandates(ctx, customerID) })
	wg.Wait()

	return a, errors.Join(errs[:]...)
}

func (a account) live() []billing.Subscription {
	return liveOf(a.subs)
}

// liveOf returns the subscriptions that still charge, oldest first.
func liveOf(subs []billing.Subscription) []billing.Subscription {
	live := []billing.Subscription{}
	for _, s := range subs {
		if s.Live() {
			live = append(live, s)
		}
	}
	slices.SortFunc(live, older)

	return live
}

func older(x, y billing.Subscription) int {
	return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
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
	return madeFor(a.subs, paymentID)
}

func madeFor(subs []billing.Subscription, paymentID string) bool {
	return slices.ContainsFunc(subs, func(s billing.Subscription) bool { return s.Metadata.FirstPayment == paymentID })
}

// StartUpgrade starts the upgrade of the signed-in person and returns
// Mollie's checkout to send them to: a first payment of the first
// period's price, which gives a mandate; the subscription is made on it
// when the payment is paid (Sync). Someone with a subscription that still
// charges gets ErrSubscribed, someone with a payment on its way
// ErrPaymentPending (checkout).
func StartUpgrade(ctx context.Context, user *models.User, interval string) (url string, err error) {
	a, finish, err := begin(ctx, user)
	if err != nil {
		return "", err
	}
	defer finish(&err)
	if user.CurrentPlan(ctx) == domain.PlanPaid {
		return "", ErrPaid
	}
	i := IntervalOf(interval)
	price := services.From(ctx).Billing.Price(i)

	return a.checkout(func(live []billing.Subscription) (billing.NewFirstPayment, error) {
		if len(live) > 0 {
			storeNow(a.stored(), user.ID)
			return billing.NewFirstPayment{}, ErrSubscribed
		}
		return billing.NewFirstPayment{Amount: price, Description: description(i),
			Metadata: billing.Metadata{UserID: user.ID, Purpose: billing.PurposeUpgrade, Interval: i}}, nil
	})
}

// checkout sends the person to Mollie's checkout for the first payment
// want gives for their live subscriptions, with as few calls as it can.
// For a person without a customer: making the customer, then the payment.
// Otherwise, at the same time, their subscriptions and the payment they
// were last sent to the checkout for (the stored checkout_payment_id says
// all that matters of their payments): one on its way gives
// ErrPaymentPending; an open one of the same choice is reused; another
// open one is cancelled once the new one is made, where Mollie lets it
// (else it expires). Whatever slips through (two checkouts paid at once)
// is refunded by Sync.
func (a *action) checkout(want func(live []billing.Subscription) (billing.NewFirstPayment, error)) (string, error) {
	svc := services.From(a.ctx)
	customerID, known, err := svc.Store.BillingCustomer(a.ctx, a.user.ID)
	if err != nil {
		return "", err
	}
	if !known {
		if customerID, err = a.newCustomer(); err != nil {
			return "", err
		}
	}
	var subs []billing.Subscription
	var last billing.Payment
	lastID := ""
	if known {
		if lastID, err = svc.Store.CheckoutPayment(a.ctx, a.user.ID); err != nil {
			return "", err
		}
		var subsErr, lastErr error
		var wg gosync.WaitGroup
		wg.Go(func() { subs, subsErr = a.client.Subscriptions(a.mollie, customerID) })
		if lastID != "" {
			wg.Go(func() { last, lastErr = a.client.Payment(a.mollie, lastID) })
		}
		wg.Wait()
		if errors.Is(lastErr, billing.ErrNotFound) {
			lastErr, last = nil, billing.Payment{}
		}
		if err := errors.Join(subsErr, lastErr); err != nil {
			return "", err
		}
	}
	first, err := want(liveOf(subs))
	if err != nil {
		return "", err
	}
	cancelOld := ""
	if last.ID != "" && last.SequenceType == "first" {
		switch {
		case last.Status == billing.PaymentPending || last.Status == billing.PaymentAuthorized:
			storeNow(a.stored(), a.user.ID)
			return "", ErrPaymentPending
		case last.Settled() && last.Metadata.Purpose == billing.PurposeUpgrade && !madeFor(subs, last.ID) &&
			date.Now(a.ctx).Sub(last.CreatedAt) < 48*time.Hour:
			// Paid a moment ago; the webhook's job hasn't made the
			// subscription yet.
			storeNow(a.stored(), a.user.ID)
			return "", ErrPaymentPending
		case last.Status == billing.PaymentOpen && last.CheckoutURL != "" && last.Metadata == first.Metadata && last.Amount == first.Amount:
			return last.CheckoutURL, nil
		case last.Status == billing.PaymentOpen && last.Cancelable:
			cancelOld = last.ID
		}
	}
	url, err := a.firstPayment(customerID, lastID, first)
	if err == nil && cancelOld != "" {
		if cerr := a.client.CancelPayment(a.mollie, cancelOld); cerr != nil && !errors.Is(cerr, billing.ErrNotFound) {
			slog.WarnContext(a.ctx, "An earlier checkout couldn't be cancelled; it expires on its own.", "user", a.user.ID,
				"payment", cancelOld, "error", cerr)
		}
	}

	return url, err
}

// firstPayment makes a first payment and returns its checkout page. The
// idempotency key names the checkout before it, so two clicks at once make
// one payment, and a click after a checkout was left makes a new one.
func (a *action) firstPayment(customerID, lastID string, want billing.NewFirstPayment) (string, error) {
	want.CustomerID = customerID
	want.RedirectURL = urls.To(a.ctx, "/settings?payment=return#plan")
	want.WebhookURL = webhookURL(a.ctx)
	md := want.Metadata
	want.IdempotencyKey = key(a.ctx, "first:%d:%s:%s:%s:%d:%s", a.user.ID, md.Purpose, md.Interval, md.Subscription, want.Amount.Cents, lastID)
	p, err := a.client.CreateFirstPayment(a.mollie, want)
	if err != nil {
		return "", err
	}
	if p.CheckoutURL == "" {
		return "", fmt.Errorf("billing: Mollie gave payment %s no checkout page", p.ID)
	}

	return p.CheckoutURL, services.From(a.ctx).Store.NoteCheckoutStarted(a.stored(), a.user.ID, p.ID)
}

// storeNow syncs the person in the background when Mollie has something
// the stored rows may not have yet, so Settings shows it.
func storeNow(ctx context.Context, userID int64) {
	if _, err := queue.Dispatch(ctx, SyncCustomer{UserID: userID}); err != nil {
		slog.ErrorContext(ctx, "Queueing a billing sync failed.", "user", userID, "error", err)
	}
}

// MethodChange is the amount of the first payment that changes the
// payment method while nothing is owed: nothing. Mollie takes a zero
// amount for a first payment by card or PayPal only ("For credit card and
// PayPal payments, you can create a payment with a zero amount"), so the
// checkout offers those (MethodChangeMethods); nothing is charged and
// nothing needs refunding. While a payment is owed, the checkout takes it
// instead, with any method.
var (
	MethodChange        = billing.Money{Cents: 0, Currency: "EUR"}
	MethodChangeMethods = []string{"creditcard", "paypal"}
)

// ChangePaymentMethod sends the person to Mollie's checkout to give a new
// payment method. While a payment is owed (the stored standing says so),
// the checkout takes it (the period left unpaid, at the subscription's
// price, with any method), and the subscription charges the new method
// from then on. Otherwise it is a zero first payment by card or PayPal;
// the new mandate then replaces the subscription's (Sync).
func ChangePaymentMethod(ctx context.Context, user *models.User) (url string, err error) {
	a, finish, err := begin(ctx, user)
	if err != nil {
		return "", err
	}
	defer finish(&err)
	svc := services.From(ctx)
	acct, ok, err := svc.Store.BillingAccountOf(ctx, user.ID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNoSubscription
	}

	return a.checkout(func(live []billing.Subscription) (billing.NewFirstPayment, error) {
		if len(live) == 0 {
			return billing.NewFirstPayment{}, ErrNoSubscription
		}
		sub := live[0]
		if acct.PastDueSince != nil {
			return billing.NewFirstPayment{
				Amount:      sub.Amount,
				Description: description(sub.Interval) + ": the open payment",
				Metadata:    billing.Metadata{UserID: user.ID, Purpose: billing.PurposeMakeUp, Interval: sub.Interval, Subscription: sub.ID},
			}, nil
		}
		return billing.NewFirstPayment{
			Amount:      MethodChange,
			Methods:     MethodChangeMethods,
			Description: "NewsGeister: new payment method (nothing is charged)",
			Metadata:    billing.Metadata{UserID: user.ID, Purpose: billing.PurposeMethod, Subscription: sub.ID},
		}, nil
	})
}

// Cancel ends every live subscription of the person at Mollie, which
// cancels at once: nothing more is charged. The person keeps the paid plan
// until the end of the period they paid for, and can Keep until then.
// The intent version moves first, so a Keep or a sync making a
// subscription at the same moment ends it again (keepUnlessCancelled); a
// switch at the same moment changes the subscription in place, which
// Mollie refuses once it is cancelled. Each cancellation is stored the
// moment Mollie confirms it.
func Cancel(ctx context.Context, user *models.User) (err error) {
	a, finish, err := begin(ctx, user)
	if err != nil {
		return err
	}
	defer finish(&err)
	svc := services.From(ctx)
	customerID, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoSubscription
	}
	if err := svc.Store.BumpBillingIntent(a.stored(), user.ID); err != nil {
		return err
	}
	subs, err := a.client.Subscriptions(a.mollie, customerID)
	if err != nil {
		return err
	}
	var errs []error
	cancelled := false
	for _, sub := range liveOf(subs) {
		ended, err := a.client.CancelSubscription(a.mollie, customerID, sub.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		cancelled = true
		if ended.ID == "" {
			now := date.Now(ctx)
			ended, ended.Status, ended.CanceledAt = sub, billing.SubscriptionCanceled, &now
		}
		errs = append(errs, a.note(ended, store.EndedByPerson))
	}
	if !cancelled && len(errs) == 0 {
		return ErrNoSubscription
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	storeNow(a.stored(), user.ID)

	return nil
}

// Keep takes a cancellation back before the paid period ends: a new
// subscription on the same mandate, at the same price and interval,
// starting when the paid period ends. Nothing is charged now.
func Keep(ctx context.Context, user *models.User) error {
	return resume(ctx, user, "")
}

// SwitchInterval changes between monthly and yearly: the live
// subscription is changed in place at Mollie (interval, the configured
// price of the other interval, and the start of its next period: when the
// paid period ends). Nothing is charged now.
func SwitchInterval(ctx context.Context, user *models.User, interval string) error {
	return resume(ctx, user, IntervalOf(interval))
}

func resume(ctx context.Context, user *models.User, to billing.Interval) (err error) {
	a, finish, err := begin(ctx, user)
	if err != nil {
		return err
	}
	defer finish(&err)
	svc := services.From(ctx)
	start, ok, err := svc.Store.StartBillingSync(ctx, user.ID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoSubscription
	}
	customerID := start.CustomerID
	acct, err := read(a.mollie, a.client, customerID)
	if err != nil {
		return err
	}
	if len(acct.subs) == 0 {
		return ErrNoSubscription
	}
	live := acct.live()
	if to == "" && len(live) > 0 {
		// Nothing to take back: it goes on.
		storeNow(a.stored(), user.ID)
		return nil
	}
	if to != "" && len(live) == 0 {
		return ErrNoSubscription
	}
	st := acct.standing(ctx)
	if st.PaidUntil == nil || !st.PaidUntil.After(date.Now(ctx)) || st.PastDueSince != nil {
		return ErrNotPaidThrough
	}
	if acct.pending() {
		return ErrPaymentPending
	}
	from := st.PaidUntil.UTC()
	if to != "" {
		sub := live[0]
		if to == sub.Interval {
			return ErrSameInterval
		}
		updated, err := a.client.UpdateSubscription(a.mollie, customerID, sub.ID, billing.SubscriptionUpdate{
			Amount: svc.Billing.Price(to), Interval: to, StartDate: &from, Description: description(to),
			IdempotencyKey: key(ctx, "switch:%d:%s:%s:%s", user.ID, sub.ID, to, from.Format(time.DateOnly)),
		})
		if err != nil {
			// Mollie refuses to change a cancelled subscription: a Cancel
			// in between wins, and the switch says so.
			if now, ok, ierr := svc.Store.BillingIntent(a.stored(), user.ID); ierr == nil && ok && now != start.Intent {
				return ErrCancelled
			}
			return err
		}
		if err := a.note(updated, ""); err != nil {
			return err
		}
		storeNow(a.stored(), user.ID)
		return nil
	}
	// The subscription to continue: the newest the person had, never a
	// second one the app ended as a duplicate (and refunded).
	dups, err := svc.Store.BillingDuplicateIDs(ctx, user.ID, store.DuplicateSubscription)
	if err != nil {
		return err
	}
	var last billing.Subscription
	for _, s := range acct.subs {
		if !dups[s.ID] && (last.ID == "" || older(last, s) < 0) {
			last = s
		}
	}
	if last.ID == "" {
		return ErrNoSubscription
	}
	mandate, ok := acct.mandate()
	if !ok {
		return ErrNoMandate
	}
	made, err := a.client.CreateSubscription(a.mollie, billing.NewSubscription{
		CustomerID: customerID, MandateID: mandate.ID, Amount: last.Amount, Interval: last.Interval,
		StartDate: from, Description: description(last.Interval), WebhookURL: webhookURL(ctx),
		Metadata:       billing.Metadata{UserID: user.ID},
		IdempotencyKey: key(ctx, "resume:%d:%s:%s", user.ID, last.ID, last.Interval),
	})
	if err != nil {
		return err
	}
	if err := keepUnlessCancelled(a.stored(), a.client, user.ID, customerID, made, start.Intent); err != nil {
		return err
	}
	if err := a.note(made, ""); err != nil {
		return err
	}
	storeNow(a.stored(), user.ID)

	return nil
}

// keepUnlessCancelled is the check after a subscription was made (by Keep,
// or by a sync after a first payment): if the person cancelled since
// intent was read, or closed the account, it is ended again at once and
// ErrCancelled returned. Cancel moves the version before it reads the
// subscriptions, so whichever comes first, nothing is left charging.
func keepUnlessCancelled(ctx context.Context, client billing.Provider, userID int64, customerID string, sub billing.Subscription, intent int64) error {
	svc := services.From(ctx)
	now, ok, err := svc.Store.BillingIntent(ctx, userID)
	if err != nil {
		return err
	}
	if ok && now == intent {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), svc.Billing.ActionTimeout)
	defer cancel()
	ended, err := client.CancelSubscription(ctx, customerID, sub.ID)
	slog.WarnContext(ctx, "A subscription made while the person cancelled was ended again.", "user", userID,
		"subscription", sub.ID, "error", err)
	if err != nil {
		return err
	}
	if ok {
		if err := noteSubscription(ctx, client.Name(), userID, ended, store.EndedByPerson); err != nil {
			return err
		}
	}

	return ErrCancelled
}

// Sync reads the person's subscriptions, payments and mandates from
// Mollie, acts on them (makes the subscription for a paid first payment,
// refunds a payment made twice, ends a second subscription, moves the
// subscription to a new mandate, cancels it after the grace), and stores
// the result: where the person stands, their receipts and when their paid
// period ends. Mollie is read and changed outside any transaction; the
// write happens only if no other sync wrote since this one started, else
// it reads again: whatever order the webhooks come in, what stays is
// Mollie's latest state.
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
		ended := map[string]string{}
		for range settleRounds {
			if a, err = read(ctx, client, start.CustomerID); err != nil {
				return err
			}
			if !settle(ctx, client, userID, start, a, failed, ended) {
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
		mandateInvalid := false
		if live := a.live(); len(live) > 0 {
			mandateInvalid = true
			for _, m := range a.mandates {
				if m.ID == live[0].MandateID {
					method, mandateInvalid = m.Summary, !m.Valid()
				}
			}
		}
		var written, changed bool
		var plan domain.Plan
		var receipts []store.Receipt
		if err := db.Transaction(ctx, func(ctx context.Context) error {
			written, changed, plan, receipts, err = svc.Store.FinishBillingSync(ctx, userID, start, store.BillingSync{
				Provider: client.Name(), Standing: st, Subscriptions: a.subs, Payments: a.payments,
				PaymentMethod: method, MandateInvalid: mandateInvalid, EndedBy: ended, Tax: svc.Billing.Tax,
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
// the sync then reports the failures, and its job tries again later (with
// a growing wait). The subscriptions the app ends are noted in ended.
func settle(ctx context.Context, client billing.Provider, userID int64, start store.BillingSyncStart, a account, failed map[string]error, ended map[string]string) bool {
	customerID := start.CustomerID
	try := func(id string, err error) bool {
		if err != nil {
			failed[id] = err
		}
		return true
	}
	live := a.live()
	if len(live) > 1 && failed[live[1].ID] == nil {
		ended[live[1].ID] = store.EndedByApp
		return try(live[1].ID, endDuplicate(ctx, client, userID, customerID, a, live[0], live[1]))
	}
	// Mollie suspended a subscription after its mandate's payments kept
	// failing: it charges nothing more, and is ended like one Mollie
	// cancelled (Settings says the bank declined).
	for _, s := range a.subs {
		if s.Status == billing.SubscriptionSuspended && failed[s.ID] == nil {
			_, err := client.CancelSubscription(ctx, customerID, s.ID)
			return try(s.ID, err)
		}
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
			// Only there to give the mandate. A method change is a zero
			// payment now; one of the 0.01 EUR ones from before is
			// refunded in full, and the refund recorded.
			if left := p.Amount.Cents - p.Refunded.Cents - p.ChargedBack.Cents; left > 0 {
				return try(p.ID, refund(ctx, client, store.BillingDuplicate{UserID: userID, CustomerID: customerID,
					Kind: store.RefundMethod, ObjectID: p.ID}, p, left, "New payment method: the check amount back", "refund-method:%s"))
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
			from := date.Now(ctx)
			if period, ok := a.standing(ctx).Periods[p.ID]; ok && period.End.After(from) {
				from = period.End
			}
			interval := cmp.Or(p.Metadata.Interval, billing.Monthly)
			made, err := client.CreateSubscription(ctx, billing.NewSubscription{
				CustomerID: customerID, MandateID: p.MandateID, Amount: p.Amount, Interval: interval,
				StartDate: from.UTC(), Description: description(interval), WebhookURL: webhookURL(ctx),
				Metadata:       billing.Metadata{UserID: userID, FirstPayment: p.ID},
				IdempotencyKey: key(ctx, "subscription:%s", p.ID),
			})
			if err == nil {
				slog.InfoContext(ctx, "A subscription was made after the first payment.", "user", userID, "payment", p.ID, "interval", interval)
				if err = keepUnlessCancelled(ctx, client, userID, customerID, made, start.Intent); errors.Is(err, ErrCancelled) {
					err = nil
				}
			}
			return try(p.ID, err)
		}
	}
	// A new payment method replaces the subscription's mandate.
	if p, ok := a.newestFirstPayment(); ok && len(live) == 1 && failed[live[0].ID] == nil && live[0].MandateID != p.MandateID &&
		p.PaidAt != nil && !live[0].CreatedAt.After(*p.PaidAt) && slices.ContainsFunc(a.mandates, func(m billing.Mandate) bool {
		return m.ID == p.MandateID && m.Valid()
	}) {
		_, err := client.UpdateSubscription(ctx, customerID, live[0].ID, billing.SubscriptionUpdate{MandateID: p.MandateID})
		return try(live[0].ID, err)
	}
	if st := a.standing(ctx); st.CancelNow && len(live) > 0 && failed[live[0].ID] == nil {
		slog.WarnContext(ctx, "A payment stayed unpaid beyond the grace: the subscription is cancelled.", "user", userID,
			"subscription", live[0].ID, "past_due_since", st.PastDueSince)
		ended[live[0].ID] = store.EndedByApp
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

// refund refunds left of a payment under an idempotency key of the
// payment's own (format names it) and records it for the admin, with the
// error if Mollie refused: a failed refund shows in /admin/people and is
// tried again by the next sync (the job's retries, then the hourly check,
// backing off).
func refund(ctx context.Context, client billing.Provider, record store.BillingDuplicate, p billing.Payment, left int64, why, format string) error {
	record.Provider = client.Name()
	made, err := client.Refund(ctx, billing.NewRefund{PaymentID: p.ID, Amount: billing.Money{Cents: left, Currency: p.Amount.Currency},
		Description: why, IdempotencyKey: key(ctx, format, p.ID)})
	record.Refund = made
	if err != nil {
		record.RefundError = err.Error()
	}
	if rerr := services.From(ctx).Store.RecordBillingDuplicate(ctx, record); rerr != nil {
		err = errors.Join(err, rerr)
	}

	return err
}

// refundDuplicate refunds a first payment in full that was paid while the
// person already had a subscription (two checkouts paid at once).
func refundDuplicate(ctx context.Context, client billing.Provider, userID int64, customerID string, p billing.Payment, kept string) error {
	left := p.Amount.Cents - p.Refunded.Cents
	err := refund(ctx, client, store.BillingDuplicate{UserID: userID, CustomerID: customerID, Kind: store.DuplicatePayment,
		ObjectID: p.ID, KeptID: kept}, p, left, "Paid twice: refunded in full", "refund-duplicate:%s")
	slog.ErrorContext(ctx, "A person paid twice for the plan: the second payment was refunded in full.",
		"user", userID, "customer", customerID, "kept", kept, "payment", p.ID, "cents", left, "error", err)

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
		made, err := client.Refund(ctx, billing.NewRefund{PaymentID: p.ID, Amount: billing.Money{Cents: left, Currency: p.Amount.Currency},
			Description: "Second subscription: refunded in full", IdempotencyKey: key(ctx, "refund-duplicate:%s", p.ID)})
		record.Refund = made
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

// CloseAccount closes the person's billing for account deletion (phase
// 8), which must call it before deleting the user: the billing tables
// refuse the deletion otherwise. The customer becomes a tombstone at once
// (store.CloseBillingCustomer): it keeps its payments, subscriptions and
// the receipts for the books, without the person. Then Mollie is gone
// through (closedSync): every live subscription is ended, open payments
// are cancelled where Mollie lets them, and a paid payment that gave no
// service is refunded in full. A payment that arrives later (a checkout
// left open in another tab) is refunded the same way by its webhook; the
// hourly check goes through the customer daily for 30 days and retries a
// failed refund. If Mollie doesn't answer now, a job tries again; the
// account can be deleted all the same.
func CloseAccount(ctx context.Context, userID int64) error {
	svc := services.From(ctx)
	var customerID string
	var ok bool
	if err := db.Transaction(ctx, func(ctx context.Context) error {
		if !svc.Billing.Enabled {
			// Mollie can't be reached: a subscription that still looks live
			// (often a "pending" one from a checkout that was left) is ended
			// here only, and an admin checks it at Mollie. The deletion must
			// not wait for that: the person was told their account goes.
			ended, err := svc.Store.EndSubscriptionsLocally(ctx, userID)
			if err != nil {
				return err
			}
			if len(ended) > 0 {
				slog.ErrorContext(ctx, "Billing is off: a deleted account's subscriptions were ended in the database only. "+
					"Check them in the Mollie dashboard and cancel them there.", "user", userID, "subscriptions", ended)
			}
		}
		var err error
		customerID, ok, err = svc.Store.CloseBillingCustomer(ctx, userID)
		return err
	}); err != nil || !ok || !svc.Billing.Enabled {
		return err
	}
	if err := closedSync(ctx, svc.Billing.Provider, customerID); err != nil {
		slog.ErrorContext(ctx, "Going through a closed account's payments at Mollie failed; a job tries again.",
			"customer", customerID, "error", err)
		if _, qerr := queue.Dispatch(ctx, SyncClosed{CustomerID: customerID}); qerr != nil {
			slog.ErrorContext(ctx, "Queueing a closed account's sync failed; the hourly check catches it.", "customer", customerID, "error", qerr)
		}
	}

	return nil
}

// closedSync goes through a closed account's customer at Mollie: it ends
// every live subscription, cancels open payments where Mollie lets it, and
// refunds in full every paid payment that has no receipt, that is, that
// paid for no period the person had (a checkout paid after closing, or
// paid but not yet synced when the account was closed). Payments with a
// receipt stay as they are: those periods were had, and the receipts are
// kept for the books. A refund that fails is recorded for the admin and
// tried again by the hourly check.
func closedSync(ctx context.Context, client billing.Provider, customerID string) error {
	svc := services.From(ctx)
	a, err := read(ctx, client, customerID)
	if err != nil {
		return err
	}
	var errs []error
	for _, sub := range a.live() {
		if _, err := client.CancelSubscription(ctx, customerID, sub.ID); err != nil {
			errs = append(errs, err)
		}
	}
	paid := []string{}
	for _, p := range a.payments {
		switch {
		case p.Status == billing.PaymentOpen && p.Cancelable:
			if err := client.CancelPayment(ctx, p.ID); err != nil && !errors.Is(err, billing.ErrNotFound) {
				errs = append(errs, err)
			}
		case p.Status == billing.PaymentPaid:
			paid = append(paid, p.ID)
		}
	}
	receipted, err := svc.Store.ReceiptedPayments(ctx, client.Name(), paid)
	if err != nil {
		return err
	}
	for _, p := range a.payments {
		left := p.Amount.Cents - p.Refunded.Cents - p.ChargedBack.Cents
		if p.Status != billing.PaymentPaid || left <= 0 || receipted[p.ID] {
			continue
		}
		err := refund(ctx, client, store.BillingDuplicate{CustomerID: customerID, Kind: store.RefundClosed, ObjectID: p.ID},
			p, left, "Account closed: refunded in full", "refund-closed:%s")
		slog.WarnContext(ctx, "A payment of a closed account was refunded in full.", "customer", customerID, "payment", p.ID,
			"cents", left, "error", err)
		if err != nil {
			errs = append(errs, err)
		}
	}
	errs = append(errs, svc.Store.UpdateClosedPayments(ctx, client.Name(), a.payments))
	if err := errors.Join(errs...); err != nil {
		return err
	}

	return svc.Store.NoteClosedSynced(ctx, client.Name(), customerID)
}
