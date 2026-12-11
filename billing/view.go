package billing

import (
	"context"
	"time"

	"app/internal/domain"
	"app/internal/store"
	"app/models"
	"app/services"
)

// SubscriptionView is a subscription as Settings and the cancel page show
// it.
type SubscriptionView struct {
	Status    domain.SubscriptionStatus `json:"status"`
	Interval  string                    `json:"interval"`
	PeriodEnd *time.Time                `json:"periodEnd"`
	// Cancelling: set to end at EndsAt; paid until then.
	Cancelling bool       `json:"cancelling"`
	EndsAt     *time.Time `json:"endsAt"`
	// PastDue: a payment failed and Stripe retries; the person should
	// update their payment method.
	PastDue bool `json:"pastDue"`
	// Unpaid: Stripe gave up retrying; the plan is free until a payment
	// goes through.
	Unpaid bool `json:"unpaid"`
	// Incomplete: the first payment hasn't gone through (yet).
	Incomplete bool `json:"incomplete"`
}

// ViewOf returns how a stored subscription is shown; nil for none.
func ViewOf(sub *store.BillingSubscription) *SubscriptionView {
	if sub == nil {
		return nil
	}

	return &SubscriptionView{
		Status:     sub.Status,
		Interval:   sub.Interval,
		PeriodEnd:  sub.CurrentPeriodEnd,
		Cancelling: sub.Cancelling(),
		EndsAt:     sub.EndsAt(),
		PastDue:    sub.Status == domain.SubscriptionPastDue,
		Unpaid:     sub.Status == domain.SubscriptionUnpaid,
		Incomplete: sub.Status == domain.SubscriptionIncomplete,
	}
}

// View is the billing part of Settings.
type View struct {
	// Enabled: billing is set up; without it the Upgrade button says
	// "Coming soon".
	Enabled bool `json:"enabled"`
	// Prices come from Stripe; nil amounts when unknown.
	Prices Prices `json:"prices"`
	// Subscription is the person's subscription that hasn't ended, if any.
	Subscription *SubscriptionView `json:"subscription"`
	// CanManage: the person has a Stripe customer, so the portal opens
	// (invoices stay there after a subscription ends).
	CanManage bool `json:"canManage"`
}

// ViewFor returns the billing part of Settings for the person.
func ViewFor(ctx context.Context, user *models.User) (View, error) {
	svc := services.From(ctx)
	v := View{Enabled: svc.Billing.Enabled}
	if !v.Enabled {
		return v, nil
	}
	current, err := Current(ctx, user.ID)
	if err != nil {
		return v, err
	}
	v.Subscription = ViewOf(current)
	_, v.CanManage, err = svc.Store.BillingCustomer(ctx, user.ID)
	if err != nil {
		return v, err
	}
	v.Prices = ReadPrices(ctx)

	return v, nil
}

// Date writes a day the way the app's messages do: "12 January 2027", in
// UTC like the rest of the app's dates on the server.
func Date(t time.Time) string {
	return t.UTC().Format("2 January 2006")
}
