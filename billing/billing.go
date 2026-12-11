// Package billing is the paid plan's glue to Stripe (docs/how-to/billing.md):
// starting Checkout, the customer portal, cancelling on our own page, the
// webhook events and the jobs that keep users.plan in step with the Stripe
// subscription. The browser never says which plan someone is on: the plan
// is derived from the subscription as Stripe reports it.
package billing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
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
var Jobs = []any{SyncCustomer{}, CheckSubscriptions{}}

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
	// ErrSubscribed is returned for a second subscription.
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

// customer returns the person's Stripe customer, making it on first use.
// Called inside a transaction holding the person's billing lock, so two
// requests at once make one customer.
func customer(ctx context.Context, user *models.User) (string, error) {
	svc := services.From(ctx)
	id, ok, err := svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil || ok {
		return id, err
	}
	id, err = svc.Billing.Stripe.CreateCustomer(ctx, user.ID, user.Email)
	if err != nil {
		return "", err
	}

	return id, svc.Store.AddBillingCustomer(ctx, user.ID, id)
}

// StartCheckout makes a Checkout session for the signed-in person and
// returns the Stripe page to send them to. Someone who already has a
// subscription that hasn't ended gets ErrSubscribed (they change it in the
// portal).
func StartCheckout(ctx context.Context, user *models.User, interval string) (string, error) {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return "", ErrOff
	}
	price := svc.Billing.PriceMonthly
	if interval == Yearly {
		price = svc.Billing.PriceYearly
	}
	var url string
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := svc.Store.LockBilling(ctx, user.ID); err != nil {
			return err
		}
		live, err := svc.Store.HasLiveSubscription(ctx, user.ID)
		if err != nil {
			return err
		}
		if live {
			return ErrSubscribed
		}
		customerID, err := customer(ctx, user)
		if err != nil {
			return err
		}
		url, err = svc.Billing.Stripe.CheckoutURL(ctx, billing.Checkout{
			UserID:        user.ID,
			CustomerID:    customerID,
			PriceID:       price,
			SuccessURL:    urls.To(ctx, "/settings?checkout=done#plan"),
			CancelURL:     urls.To(ctx, "/settings?checkout=cancelled#plan"),
			SubmitMessage: SubmitMessage,
			TermsConsent:  svc.Billing.TermsConsent,
		})
		return err
	})

	return url, err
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

	return svc.Billing.Stripe.PortalURL(ctx, customerID, urls.To(ctx, "/settings#plan"))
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

// Cancel sets the person's subscription to end at the end of the period
// they paid for (cancel true), or takes that back (cancel false). It
// stores what Stripe answers at once; the webhook that follows confirms it.
func Cancel(ctx context.Context, user *models.User, cancel bool) (*store.BillingSubscription, error) {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil, ErrOff
	}
	var result *store.BillingSubscription
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := svc.Store.LockBilling(ctx, user.ID); err != nil {
			return err
		}
		current, err := Current(ctx, user.ID)
		if err != nil {
			return err
		}
		if current == nil || current.Status.Plan() != domain.PlanPaid {
			return ErrNoSubscription
		}
		sub, err := svc.Billing.Stripe.SetCancelAtPeriodEnd(ctx, current.StripeSubscriptionID, cancel)
		if err != nil {
			return err
		}
		if err := save(ctx, user.ID, []billing.Subscription{sub}); err != nil {
			return err
		}
		result, err = Current(ctx, user.ID)
		return err
	})

	return result, err
}

// Sync reads the person's subscriptions from Stripe, stores them and sets
// their plan. It holds the person's billing lock while it reads Stripe, so
// of two syncs at once the later one reads Stripe after the earlier one
// wrote: whatever order events come in, what stays is Stripe's latest.
func Sync(ctx context.Context, userID int64) error {
	svc := services.From(ctx)

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := svc.Store.LockBilling(ctx, userID); err != nil {
			return err
		}
		customerID, ok, err := svc.Store.BillingCustomer(ctx, userID)
		if err != nil || !ok {
			return err
		}
		subs, err := svc.Billing.Stripe.CustomerSubscriptions(ctx, customerID)
		if err != nil {
			return err
		}

		return save(ctx, userID, subs)
	})
}

// save stores subscriptions and derives the plan from what is stored.
func save(ctx context.Context, userID int64, subs []billing.Subscription) error {
	st := services.From(ctx).Store
	if err := st.SaveSubscriptions(ctx, userID, subs); err != nil {
		return err
	}
	stored, err := st.BillingSubscriptions(ctx, userID)
	if err != nil {
		return err
	}
	plan, ok := store.PlanFromSubscriptions(stored)
	if !ok {
		return nil
	}
	changed, err := st.SetPlan(ctx, userID, plan)
	if changed {
		slog.InfoContext(ctx, "The plan changed with the Stripe subscription.", "user", userID, "plan", plan)
	}

	return err
}

// CloseAccount ends the person's Stripe subscriptions at once and removes
// their billing rows. Account deletion (phase 8) must call it before
// deleting the user: the billing tables refuse the deletion otherwise, so
// nobody is charged for an account that no longer exists. Stripe keeps the
// customer and its invoices, as bookkeeping requires.
func CloseAccount(ctx context.Context, userID int64) error {
	svc := services.From(ctx)
	subs, err := svc.Store.BillingSubscriptions(ctx, userID)
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if sub.Status.Ended() {
			continue
		}
		if !svc.Billing.Enabled {
			return fmt.Errorf("billing: subscription %s of user %d is live but billing is off; end it in the Stripe dashboard first", sub.StripeSubscriptionID, userID)
		}
		if _, err := svc.Billing.Stripe.CancelNow(ctx, sub.StripeSubscriptionID); err != nil {
			return err
		}
	}

	return svc.Store.DeleteBilling(ctx, userID)
}

// userIDString is the person's id as client_reference_id carries it.
func userIDString(id int64) string {
	return strconv.FormatInt(id, 10)
}
