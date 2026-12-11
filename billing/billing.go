// Package billing is the paid plan's glue to Stripe (docs/how-to/billing.md):
// starting Checkout, the customer portal, cancelling on our own page, the
// webhook events and the jobs that keep users.plan in step with the Stripe
// subscription. The browser never says which plan someone is on: the plan
// is derived from the subscription as Stripe reports it.
package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/urls"

	"app/internal/billing"
	"app/internal/domain"
	"app/internal/store"
	"app/models"
	"app/services"
)

// Queue is the queue the webhook events are processed on.
const Queue = "billing"

// Jobs are the queued jobs of this package.
var Jobs = []any{SyncCustomer{}, CheckSubscriptions{}, UpdateCustomerEmail{}}

// Intervals the person can pick in Settings.
const (
	Monthly = "monthly"
	Yearly  = "yearly"
)

// SubmitMessage is shown above Checkout's pay button. Placeholder until
// phase 8 writes the legal texts (withdrawal right: the service starts at
// once, at the person's request).
const SubmitMessage = "Your subscription starts right away. You can cancel it at any time in Settings; it then runs until the end of the period you paid for."

var (
	// ErrOff is returned when billing isn't set up.
	ErrOff = errors.New("billing is off")
	// ErrSubscribed is returned for Checkout while the person has a
	// subscription at Stripe that hasn't ended.
	ErrSubscribed = errors.New("you already have a subscription")
	// ErrNoSubscription is returned when there is nothing to cancel or keep.
	ErrNoSubscription = errors.New("there is no subscription to change")
)

// Enabled reports whether billing is set up.
func Enabled(ctx context.Context) bool {
	return services.From(ctx).Billing.Enabled
}

// Prices are the amounts of the paid plan as Stripe has them; nil when
// unknown (billing off, or Stripe unreachable on the first read).
type Prices struct {
	Monthly *billing.Price `json:"monthly"`
	Yearly  *billing.Price `json:"yearly"`
}

// PriceReadTimeout bounds reading both prices from Stripe, retries
// included, so a slow Stripe doesn't hold Settings up.
const PriceReadTimeout = 5 * time.Second

// ReadPrices returns the prices, from the cache: fresh for PriceTTL, then
// served for up to a day while being read again in the background. A
// failed first read gives no prices, never made-up ones.
func ReadPrices(ctx context.Context) Prices {
	cfg := services.From(ctx).Billing
	if !cfg.Enabled {
		return Prices{}
	}
	key := "billing:prices:" + cfg.PriceMonthly + ":" + cfg.PriceYearly
	// After a failed read, Settings shows no price for a minute instead of
	// waiting for Stripe on every request.
	if failed, _, _ := cache.Get[bool](ctx, key+":failed"); failed {
		return Prices{}
	}
	prices, err := cache.Flexible(ctx, key, cfg.PriceTTL, max(cfg.PriceTTL, 24*time.Hour), func(ctx context.Context) (Prices, error) {
		ctx, cancel := context.WithTimeout(ctx, PriceReadTimeout)
		defer cancel()
		monthly, err := cfg.Stripe.Price(ctx, cfg.PriceMonthly)
		if err != nil {
			return Prices{}, fmt.Errorf("monthly price: %w", err)
		}
		yearly, err := cfg.Stripe.Price(ctx, cfg.PriceYearly)
		if err != nil {
			return Prices{}, fmt.Errorf("yearly price: %w", err)
		}
		return Prices{Monthly: &monthly, Yearly: &yearly}, nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "Reading the plan's prices from Stripe failed.", "error", err)
		if err := cache.Put(ctx, key+":failed", true, time.Minute); err != nil {
			slog.ErrorContext(ctx, "Noting the failed price read failed.", "error", err)
		}
		return Prices{}
	}

	return prices
}

// CheckoutLifetime is how long a Checkout session takes a payment. Stripe
// wants at least 30 minutes from when it makes the session, which is a
// moment after the app asks; the extra minute covers that and clock drift.
const CheckoutLifetime = 31 * time.Minute

var (
	// ErrPaid is returned for Checkout when the person is on the paid plan
	// already (a plan set by hand, say).
	ErrPaid = errors.New("you are on the paid plan already")
	// ErrNoPrice is returned for Checkout while the price can't be read.
	ErrNoPrice = errors.New("the price can't be read from Stripe right now")
	// ErrBusy is returned when other syncs of the same person kept writing
	// first; the job tries again.
	ErrBusy = errors.New("billing: the person's subscriptions kept changing while being synced")
)

// customer returns the person's Stripe customer, making it on first use.
// Stripe is asked outside any transaction; the customer is made under an
// idempotency key of the person's own, so two requests at once (or a retry
// after a failed Checkout) get the same customer, which the insert keeps
// once.
func customer(ctx context.Context, client *billing.Client, user *models.User) (string, error) {
	svc := services.From(ctx)
	id, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil || ok {
		return id, err
	}
	made, err := client.CreateCustomer(ctx, user.ID, user.Email, customerKey(svc.Billing.CustomerKey, user.ID, user.Email))
	if err != nil {
		return "", err
	}
	id, err = svc.Store.AddBillingCustomer(ctx, user.ID, made)
	if err == nil && id != made {
		// Only when the email changed between two first clicks at once.
		slog.WarnContext(ctx, "A second Stripe customer was made for a person and isn't used.", "user", user.ID, "customer", made, "kept", id)
	}

	return id, err
}

// customerKey is the idempotency key of the person's customer: keyed with
// the install's secret (two installs on one Stripe account don't share
// keys) and the email the customer is made with (Stripe refuses a key
// reused with other parameters).
func customerKey(secret []byte, userID int64, email string) string {
	mac := hmac.New(sha256.New, secret)
	fmt.Fprintf(mac, "customer:%d:%s", userID, email)

	return "newsgeister-customer-" + hex.EncodeToString(mac.Sum(nil))[:40]
}

// StartCheckout makes a Checkout session for the signed-in person and
// returns the Stripe page to send them to. It asks Stripe, not the stored
// rows: someone with a subscription that hasn't ended at Stripe (paid,
// waiting for a payment, or just made by a Checkout whose event the app
// hasn't processed yet) gets ErrSubscribed and changes it in Settings. The
// person's other open Checkout sessions are expired first, so only the
// newest can take a payment, and a session takes one for half an hour at
// most. Whatever slips through (two clicks at once, paid in two tabs) is
// ended and refunded by Sync.
func StartCheckout(ctx context.Context, user *models.User, interval string) (string, error) {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return "", ErrOff
	}
	if user.CurrentPlan() == domain.PlanPaid {
		return "", ErrPaid
	}
	prices := ReadPrices(ctx)
	price := prices.Monthly
	if interval == Yearly {
		price = prices.Yearly
	}
	if price == nil {
		return "", ErrNoPrice
	}
	client := svc.Billing.Stripe.Interactive()
	customerID, err := customer(ctx, client, user)
	if err != nil {
		return "", err
	}
	subs, err := client.CustomerSubscriptions(ctx, customerID)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(subs, billing.Subscription.Live) {
		storeNow(ctx, user.ID)
		return "", ErrSubscribed
	}
	open, err := client.OpenCheckoutSessions(ctx, customerID)
	if err != nil {
		return "", err
	}
	for _, id := range open {
		err := client.ExpireCheckoutSession(ctx, id)
		if errors.Is(err, billing.ErrCheckoutCompleted) {
			storeNow(ctx, user.ID)
			return "", ErrSubscribed
		}
		if err != nil {
			return "", err
		}
	}

	return client.CheckoutURL(ctx, billing.Checkout{
		UserID:        user.ID,
		CustomerID:    customerID,
		PriceID:       price.ID,
		SuccessURL:    urls.To(ctx, "/settings?checkout=done#plan"),
		CancelURL:     urls.To(ctx, "/settings?checkout=cancelled#plan"),
		SubmitMessage: SubmitMessage,
		TermsConsent:  svc.Billing.TermsConsent,
		// Stripe's clock, not the app's (which tests move).
		ExpiresAt: time.Now().Add(CheckoutLifetime),
	})
}

// storeNow syncs the person in the background when Checkout found a
// subscription the stored rows may not have yet, so Settings shows it.
func storeNow(ctx context.Context, userID int64) {
	if _, err := queue.Dispatch(ctx, SyncCustomer{UserID: userID}); err != nil {
		slog.ErrorContext(ctx, "Queueing a billing sync failed.", "user", userID, "error", err)
	}
}

// PortalURL opens the Stripe customer portal for the person.
func PortalURL(ctx context.Context, user *models.User) (string, error) {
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

	return svc.Billing.Stripe.Interactive().PortalURL(ctx, customerID, urls.To(ctx, "/settings#plan"))
}

// Current returns the subscription Settings talks about: the person's
// newest that hasn't ended; nil when there is none.
func Current(ctx context.Context, userID int64) (*store.BillingSubscription, error) {
	subs, err := services.From(ctx).Store.BillingSubscriptions(ctx, userID)
	if err != nil || len(subs) == 0 || subs[0].Status.Ended() {
		return nil, err
	}

	return &subs[0], nil
}

// Cancel sets every live subscription of the person to end at the end of
// the period paid for; Keep takes that back. Both read the subscriptions
// from Stripe and change them there, outside any transaction, then store
// what Stripe has (the webhook events that follow confirm it).
func Cancel(ctx context.Context, user *models.User) (*store.BillingSubscription, error) {
	return change(ctx, user, func(sub billing.Subscription) bool {
		return !sub.Cancelling() && sub.Status != domain.SubscriptionIncomplete
	}, func(client *billing.Client, sub billing.Subscription) error {
		_, err := client.CancelAtPeriodEnd(ctx, sub.ID)
		return err
	})
}

// Keep takes back a set end of every live subscription of the person.
func Keep(ctx context.Context, user *models.User) (*store.BillingSubscription, error) {
	return change(ctx, user, billing.Subscription.Cancelling, func(client *billing.Client, sub billing.Subscription) error {
		_, err := client.Keep(ctx, sub)
		return err
	})
}

func change(ctx context.Context, user *models.User, wants func(billing.Subscription) bool, apply func(*billing.Client, billing.Subscription) error) (*store.BillingSubscription, error) {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil, ErrOff
	}
	customerID, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNoSubscription
	}
	client := svc.Billing.Stripe.Interactive()
	subs, err := client.CustomerSubscriptions(ctx, customerID)
	if err != nil {
		return nil, err
	}
	live, changed := false, false
	var errs []error
	for _, sub := range subs {
		if !sub.Live() {
			continue
		}
		live = true
		if !wants(sub) {
			continue
		}
		if err := apply(client, sub); err != nil {
			errs = append(errs, err)
			continue
		}
		changed = true
	}
	if !live {
		return nil, ErrNoSubscription
	}
	if changed {
		if err := sync(ctx, user.ID, client); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	return Current(ctx, user.ID)
}

// Sync reads the person's subscriptions from Stripe, stores them and sets
// their plan. Stripe is read outside any transaction; the write happens
// only if no other sync wrote since this one started, else it reads Stripe
// again: whatever order events come in, what stays is what Stripe had
// last. A second live subscription is ended and refunded first.
func Sync(ctx context.Context, userID int64) error {
	return sync(ctx, userID, services.From(ctx).Billing.Stripe)
}

// syncAttempts bounds how often a sync reads Stripe again because another
// one wrote first.
const syncAttempts = 4

func sync(ctx context.Context, userID int64, client *billing.Client) error {
	svc := services.From(ctx)
	for range syncAttempts {
		start, ok, err := svc.Store.StartBillingSync(ctx, userID)
		if err != nil || !ok {
			return err
		}
		subs, err := client.CustomerSubscriptions(ctx, start.CustomerID)
		if err != nil {
			return err
		}
		if subs, err = endDuplicates(ctx, client, userID, start.CustomerID, subs); err != nil {
			return err
		}
		var written, changed bool
		var plan domain.Plan
		if err := db.Transaction(ctx, func(ctx context.Context) error {
			written, changed, plan, err = svc.Store.FinishBillingSync(ctx, userID, start, subs)
			return err
		}); err != nil {
			return err
		}
		if written {
			if changed {
				slog.InfoContext(ctx, "The plan changed with the Stripe subscription.", "user", userID, "plan", plan)
			}
			return nil
		}
	}

	return ErrBusy
}

// endDuplicates keeps one live subscription of the person and ends the
// others at once, refunding their latest paid invoice in full: the person
// was charged twice because the app let them (two Checkouts at once). It
// keeps the oldest of those in a paid status (else the oldest), so every
// sync picks the same one. It returns the subscriptions as they are
// afterwards.
func endDuplicates(ctx context.Context, client *billing.Client, userID int64, customerID string, subs []billing.Subscription) ([]billing.Subscription, error) {
	live := []int{}
	for i, sub := range subs {
		if sub.Live() {
			live = append(live, i)
		}
	}
	if len(live) < 2 {
		return subs, nil
	}
	slices.SortFunc(live, func(a, b int) int {
		x, y := subs[a], subs[b]
		if px, py := x.Status.Plan() == domain.PlanPaid, y.Status.Plan() == domain.PlanPaid; px != py {
			if px {
				return -1
			}
			return 1
		}
		if c := x.Created.Compare(y.Created); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	st := services.From(ctx).Store
	kept := subs[live[0]]
	var errs []error
	for _, i := range live[1:] {
		dup := subs[i]
		record := store.BillingDuplicate{UserID: userID, SubscriptionID: dup.ID, CustomerID: customerID, KeptSubscription: kept.ID}
		refunded, err := st.BillingDuplicateRefunded(ctx, dup.ID)
		if err != nil {
			return subs, err
		}
		if !refunded {
			record.Refund, err = client.RefundLatestInvoice(ctx, dup.ID)
			if err != nil {
				record.RefundError = err.Error()
			}
		}
		ended, err := client.CancelNow(ctx, dup.ID)
		if err != nil {
			errs = append(errs, err)
		} else {
			subs[i] = ended
		}
		slog.ErrorContext(ctx, "A person had a second live subscription: it was ended and its latest invoice refunded.",
			"user", userID, "customer", customerID, "kept", kept.ID, "duplicate", dup.ID,
			"refund_invoice", record.Refund.Invoice, "refund_amount", record.Refund.Amount, "refund_currency", record.Refund.Currency,
			"refund_error", record.RefundError, "cancel_error", err)
		if !refunded {
			if err := st.RecordBillingDuplicate(ctx, record); err != nil {
				errs = append(errs, err)
			}
		}
	}

	return subs, errors.Join(errs...)
}

// CloseAccount ends the person's Stripe subscriptions at once and removes
// their billing rows. Account deletion (phase 8) must call it before
// deleting the user: the billing tables refuse the deletion otherwise, so
// nobody is charged for an account that no longer exists. It asks Stripe,
// not the stored rows, so a subscription whose events haven't been
// processed yet is ended too, and it expires open Checkout sessions first.
// Stripe keeps the customer and its invoices, as bookkeeping requires.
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
			return fmt.Errorf("billing: user %d has a live subscription but billing is off; end it in the Stripe dashboard first", userID)
		}
	}
	if ok && svc.Billing.Enabled {
		client := svc.Billing.Stripe
		open, err := client.OpenCheckoutSessions(ctx, customerID)
		if err != nil {
			return err
		}
		for _, id := range open {
			if err := client.ExpireCheckoutSession(ctx, id); err != nil && !errors.Is(err, billing.ErrCheckoutCompleted) {
				return err
			}
		}
		subs, err := client.CustomerSubscriptions(ctx, customerID)
		if err != nil {
			return err
		}
		for _, sub := range subs {
			if !sub.Live() {
				continue
			}
			if _, err := client.CancelNow(ctx, sub.ID); err != nil {
				return err
			}
		}
	}

	return svc.Store.DeleteBilling(ctx, userID)
}

// userIDString is the person's id as client_reference_id carries it.
func userIDString(id int64) string {
	return strconv.FormatInt(id, 10)
}
