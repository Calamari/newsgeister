package billing

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/stripe/stripe-go/v87"

	"app/internal/domain"
)

// Config is what the client needs of the Stripe account.
type Config struct {
	// SecretKey is the account's secret (sk_test_… or sk_live_…) or
	// restricted (rk_…) key.
	SecretKey string
	// APIBase replaces https://api.stripe.com, for tests and the local fake
	// (cmd/stripefake); empty in production.
	APIBase string
	// Timeout bounds each request of the background work (syncing a
	// customer), which is retried twice.
	Timeout time.Duration
	// InteractiveTimeout bounds each request made while a person waits
	// (Checkout, the portal, cancelling), which is tried twice at most.
	InteractiveTimeout time.Duration
}

// Client is the app's view of the Stripe API.
type Client struct {
	sc *stripe.Client
	// quick is the same account with the interactive timeout and retries.
	quick *stripe.Client
}

// NewClient returns a client for the account. Background requests are
// retried twice on network errors and on Stripe's 409/429/5xx answers, as
// stripe-go does; Interactive requests once.
func NewClient(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	quick := cfg.InteractiveTimeout
	if quick <= 0 {
		quick = 10 * time.Second
	}
	client := func(timeout time.Duration, retries int64) *stripe.Client {
		backend := &stripe.BackendConfig{
			HTTPClient:        &http.Client{Timeout: timeout},
			MaxNetworkRetries: stripe.Int64(retries),
			LeveledLogger:     &stripe.LeveledLogger{Level: stripe.LevelNull},
		}
		if cfg.APIBase != "" {
			backend.URL = stripe.String(cfg.APIBase)
		}

		return stripe.NewClient(cfg.SecretKey, stripe.WithBackends(stripe.NewBackendsWithConfig(backend)))
	}

	return &Client{sc: client(timeout, 2), quick: client(quick, 1)}
}

// Interactive returns the client for requests a person waits for: a short
// timeout and two attempts at most, so a slow Stripe gives a quick "try
// again" instead of a hanging page.
func (c *Client) Interactive() *Client {
	return &Client{sc: c.quick, quick: c.quick}
}

// Price is a Stripe price as the app shows it: the amount in the smallest
// unit of the currency (cents), per interval.
type Price struct {
	ID string `json:"id"`
	// LookupKey is the price's lookup key, when it was found by one.
	LookupKey     string `json:"lookupKey,omitempty"`
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	Interval      string `json:"interval"`
	IntervalCount int64  `json:"intervalCount"`
	// TaxBehavior is inclusive (the amount includes VAT), exclusive (VAT
	// comes on top) or unspecified.
	TaxBehavior string `json:"taxBehavior"`
}

// ErrUnusablePrice is returned for a price that can't be sold as a plan:
// inactive, not recurring, or without a fixed amount.
var ErrUnusablePrice = errors.New("billing: the price is inactive, not recurring or has no fixed amount")

// ErrNoPrice is returned for a lookup key no active price has.
var ErrNoPrice = errors.New("billing: no active price has the lookup key")

// IsPriceID reports whether ref is a Price id (price_…) rather than a
// lookup key.
func IsPriceID(ref string) bool {
	return strings.HasPrefix(ref, "price_")
}

// Price reads a price from Stripe by its lookup key, or by its id when ref
// is one (price_…). A lookup key lets the price change in the dashboard
// (a new price that takes the key over with transfer_lookup_key) without a
// deploy.
func (c *Client) Price(ctx context.Context, ref string) (Price, error) {
	var p *stripe.Price
	if IsPriceID(ref) {
		var err error
		if p, err = c.sc.V1Prices.Retrieve(ctx, ref, nil); err != nil {
			return Price{}, err
		}
	} else {
		params := &stripe.PriceListParams{LookupKeys: []*string{stripe.String(ref)}, Active: stripe.Bool(true)}
		params.Limit = stripe.Int64(1)
		for price, err := range c.sc.V1Prices.List(ctx, params).All(ctx) {
			if err != nil {
				return Price{}, err
			}
			p = price
			break
		}
		if p == nil {
			return Price{}, ErrNoPrice
		}
	}
	if !p.Active || p.Recurring == nil || p.CustomUnitAmount != nil {
		return Price{}, ErrUnusablePrice
	}

	return Price{
		ID:            p.ID,
		LookupKey:     p.LookupKey,
		Amount:        p.UnitAmount,
		Currency:      string(p.Currency),
		Interval:      string(p.Recurring.Interval),
		IntervalCount: max(p.Recurring.IntervalCount, 1),
		TaxBehavior:   string(p.TaxBehavior),
	}, nil
}

// CreateCustomer makes the Stripe customer of a person. idempotencyKey is
// the person's own (see the app's billing package): Stripe answers a repeat
// within 24 hours with the customer it made the first time, so two clicks
// at once, or a click after a failed one, make one customer.
func (c *Client) CreateCustomer(ctx context.Context, userID int64, email, idempotencyKey string) (string, error) {
	params := &stripe.CustomerCreateParams{Metadata: map[string]string{"user_id": strconv.FormatInt(userID, 10)}}
	if email != "" {
		params.Email = stripe.String(email)
	}
	params.SetIdempotencyKey(idempotencyKey)
	customer, err := c.sc.V1Customers.Create(ctx, params)
	if err != nil {
		return "", err
	}

	return customer.ID, nil
}

// UpdateCustomerEmail sets the customer's email (receipts and invoices go
// there).
func (c *Client) UpdateCustomerEmail(ctx context.Context, customerID, email string) error {
	_, err := c.sc.V1Customers.Update(ctx, customerID, &stripe.CustomerUpdateParams{Email: stripe.String(email)})

	return err
}

// Checkout is a Checkout session to start for a person.
type Checkout struct {
	UserID     int64
	CustomerID string
	PriceID    string
	SuccessURL string
	CancelURL  string
	// SubmitMessage is shown above the pay button: that the service starts
	// at once (the withdrawal right's placeholder until phase 8).
	SubmitMessage string
	// TermsConsent asks for consent to the terms of service, which needs
	// the terms URL in the Stripe account's public details.
	TermsConsent bool
	// ExpiresAt is when the session stops taking a payment (at least 30
	// minutes after Stripe makes it).
	ExpiresAt time.Time
}

// CheckoutURL starts a Checkout session in subscription mode and returns
// the page to send the person to. client_reference_id is the person's id,
// and the customer is theirs, made by CreateCustomer: the webhook finds the
// person by the customer, never by anything the browser sent.
func (c *Client) CheckoutURL(ctx context.Context, co Checkout) (string, error) {
	userID := strconv.FormatInt(co.UserID, 10)
	params := &stripe.CheckoutSessionCreateParams{
		Mode:              stripe.String(string(stripe.CheckoutSessionModeSubscription)),
		Customer:          stripe.String(co.CustomerID),
		ClientReferenceID: stripe.String(userID),
		LineItems:         []*stripe.CheckoutSessionCreateLineItemParams{{Price: stripe.String(co.PriceID), Quantity: stripe.Int64(1)}},
		SuccessURL:        stripe.String(co.SuccessURL),
		CancelURL:         stripe.String(co.CancelURL),
		// Stripe Tax: the VAT of the person's country, from the billing
		// address, which Checkout always asks for; businesses may add a
		// tax ID. Both must be written back to the existing customer.
		AutomaticTax:             &stripe.CheckoutSessionCreateAutomaticTaxParams{Enabled: stripe.Bool(true)},
		BillingAddressCollection: stripe.String("required"),
		TaxIDCollection:          &stripe.CheckoutSessionCreateTaxIDCollectionParams{Enabled: stripe.Bool(true)},
		CustomerUpdate: &stripe.CheckoutSessionCreateCustomerUpdateParams{
			Address: stripe.String("auto"),
			Name:    stripe.String("auto"),
		},
		SubscriptionData: &stripe.CheckoutSessionCreateSubscriptionDataParams{
			Metadata: map[string]string{"user_id": userID},
		},
		Locale: stripe.String("auto"),
	}
	if !co.ExpiresAt.IsZero() {
		params.ExpiresAt = stripe.Int64(co.ExpiresAt.Unix())
	}
	if co.TermsConsent {
		params.ConsentCollection = &stripe.CheckoutSessionCreateConsentCollectionParams{TermsOfService: stripe.String("required")}
	}
	if co.SubmitMessage != "" {
		params.CustomText = &stripe.CheckoutSessionCreateCustomTextParams{
			Submit: &stripe.CheckoutSessionCreateCustomTextSubmitParams{Message: stripe.String(co.SubmitMessage)},
		}
	}
	session, err := c.sc.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return "", err
	}

	return session.URL, nil
}

// OpenCheckoutSessions returns the ids of the customer's Checkout sessions
// that still take a payment.
func (c *Client) OpenCheckoutSessions(ctx context.Context, customerID string) ([]string, error) {
	params := &stripe.CheckoutSessionListParams{Customer: stripe.String(customerID), Status: stripe.String("open")}
	params.Limit = stripe.Int64(100)
	ids := []string{}
	for session, err := range c.sc.V1CheckoutSessions.List(ctx, params).All(ctx) {
		if err != nil {
			return nil, err
		}
		ids = append(ids, session.ID)
	}

	return ids, nil
}

// ErrCheckoutCompleted is returned when a session to expire was paid in the
// meantime.
var ErrCheckoutCompleted = errors.New("billing: the Checkout session was completed")

// ExpireCheckoutSession ends an open Checkout session, so it can't take a
// payment any more. A session that expired meanwhile is fine; one that was
// paid meanwhile gives ErrCheckoutCompleted.
func (c *Client) ExpireCheckoutSession(ctx context.Context, id string) error {
	_, err := c.sc.V1CheckoutSessions.Expire(ctx, id, nil)
	var se *stripe.Error
	if err == nil || !errors.As(err, &se) || se.HTTPStatusCode != http.StatusBadRequest {
		return err
	}
	session, rerr := c.sc.V1CheckoutSessions.Retrieve(ctx, id, nil)
	switch {
	case rerr != nil:
		return err
	case session.Status == stripe.CheckoutSessionStatusExpired:
		return nil
	case session.Status == stripe.CheckoutSessionStatusComplete:
		return ErrCheckoutCompleted
	}

	return err
}

// PortalURL opens the customer portal (payment method, invoices, the
// interval, cancelling) and returns its page.
func (c *Client) PortalURL(ctx context.Context, customerID, returnURL string) (string, error) {
	session, err := c.sc.V1BillingPortalSessions.Create(ctx, &stripe.BillingPortalSessionCreateParams{
		Customer:  stripe.String(customerID),
		ReturnURL: stripe.String(returnURL),
	})
	if err != nil {
		return "", err
	}

	return session.URL, nil
}

// Subscription is a Stripe subscription as the app keeps it.
type Subscription struct {
	ID                string
	CustomerID        string
	Status            domain.SubscriptionStatus
	PriceID           string
	Interval          string
	CurrentPeriodEnd  *time.Time
	CancelAtPeriodEnd bool
	// CancelAt is when Stripe ends the subscription, if it is set to end
	// (by cancel_at_period_end, or a date the dashboard or portal set).
	CancelAt *time.Time
	// Created is when Stripe made the subscription.
	Created time.Time
}

// Cancelling reports whether the subscription is set to end.
func (s Subscription) Cancelling() bool {
	return s.CancelAtPeriodEnd || s.CancelAt != nil
}

// Live reports whether the subscription hasn't ended for good: anything but
// canceled and incomplete_expired.
func (s Subscription) Live() bool {
	return !s.Status.Ended()
}

// CustomerSubscriptions reads every subscription of the customer, ended
// ones included, as Stripe has them now.
func (c *Client) CustomerSubscriptions(ctx context.Context, customerID string) ([]Subscription, error) {
	params := &stripe.SubscriptionListParams{Customer: stripe.String(customerID), Status: stripe.String("all")}
	params.Limit = stripe.Int64(100)
	subs := []Subscription{}
	for sub, err := range c.sc.V1Subscriptions.List(ctx, params).All(ctx) {
		if err != nil {
			return nil, err
		}
		subs = append(subs, fromStripe(sub))
	}

	return subs, nil
}

// CancelAtPeriodEnd sets the subscription to end at the end of the period
// it is in. It returns the subscription as Stripe has it afterwards.
func (c *Client) CancelAtPeriodEnd(ctx context.Context, subscriptionID string) (Subscription, error) {
	sub, err := c.sc.V1Subscriptions.Update(ctx, subscriptionID, &stripe.SubscriptionUpdateParams{CancelAtPeriodEnd: stripe.Bool(true)})
	if err != nil {
		return Subscription{}, err
	}

	return fromStripe(sub), nil
}

// Keep takes a set end back, so the subscription goes on. Stripe takes one
// of cancel_at_period_end and cancel_at per request, never both: an end at
// the period's end is taken back with cancel_at_period_end=false (which
// clears the cancel_at Stripe derived from it), an end on a date set
// elsewhere (the dashboard) by clearing cancel_at.
func (c *Client) Keep(ctx context.Context, sub Subscription) (Subscription, error) {
	params := &stripe.SubscriptionUpdateParams{}
	switch {
	case sub.CancelAtPeriodEnd:
		params.CancelAtPeriodEnd = stripe.Bool(false)
	case sub.CancelAt != nil:
		params.AddUnsetField(stripe.SubscriptionUpdateParamsUnsetFieldCancelAt)
	default:
		return sub, nil
	}
	updated, err := c.sc.V1Subscriptions.Update(ctx, sub.ID, params)
	if err != nil {
		return Subscription{}, err
	}

	return fromStripe(updated), nil
}

// CancelNow ends the subscription at once (account deletion, a duplicate).
// One that has ended already is returned as it is.
func (c *Client) CancelNow(ctx context.Context, subscriptionID string) (Subscription, error) {
	sub, err := c.sc.V1Subscriptions.Cancel(ctx, subscriptionID, nil)
	if err == nil {
		return fromStripe(sub), nil
	}
	if current, rerr := c.sc.V1Subscriptions.Retrieve(ctx, subscriptionID, nil); rerr == nil && domain.SubscriptionStatus(current.Status).Ended() {
		return fromStripe(current), nil
	}

	return Subscription{}, err
}

// Refund is what RefundLatestInvoice gave back.
type Refund struct {
	// Invoice is the refunded invoice; empty when nothing was paid.
	Invoice  string
	Amount   int64
	Currency string
}

// RefundLatestInvoice refunds the subscription's newest paid invoice in
// full (a duplicate subscription the person was charged for because of
// us). Each payment is refunded under an idempotency key of its own, and a
// payment refunded already counts as done, so running it again refunds
// nothing twice.
func (c *Client) RefundLatestInvoice(ctx context.Context, subscriptionID string) (Refund, error) {
	params := &stripe.InvoiceListParams{Subscription: stripe.String(subscriptionID), Status: stripe.String("paid")}
	params.Limit = stripe.Int64(1)
	var invoice *stripe.Invoice
	for in, err := range c.sc.V1Invoices.List(ctx, params).All(ctx) {
		if err != nil {
			return Refund{}, err
		}
		invoice = in
		break
	}
	if invoice == nil {
		return Refund{}, nil
	}
	refund := Refund{Invoice: invoice.ID, Currency: string(invoice.Currency)}
	payments := &stripe.InvoicePaymentListParams{Invoice: stripe.String(invoice.ID), Status: stripe.String("paid")}
	for payment, err := range c.sc.V1InvoicePayments.List(ctx, payments).All(ctx) {
		if err != nil {
			return refund, err
		}
		if payment.Payment == nil {
			continue
		}
		create := &stripe.RefundCreateParams{Reason: stripe.String(string(stripe.RefundReasonDuplicate))}
		switch {
		case payment.Payment.PaymentIntent != nil:
			create.PaymentIntent = stripe.String(payment.Payment.PaymentIntent.ID)
		case payment.Payment.Charge != nil:
			create.Charge = stripe.String(payment.Payment.Charge.ID)
		default:
			continue
		}
		create.SetIdempotencyKey("newsgeister-duplicate-refund-" + payment.ID)
		r, err := c.sc.V1Refunds.Create(ctx, create)
		var se *stripe.Error
		switch {
		case errors.As(err, &se) && se.Code == stripe.ErrorCodeChargeAlreadyRefunded:
			refund.Amount += payment.AmountPaid
		case err != nil:
			return refund, err
		default:
			refund.Amount += r.Amount
		}
	}

	return refund, nil
}

func fromStripe(s *stripe.Subscription) Subscription {
	sub := Subscription{
		ID:                s.ID,
		Status:            domain.SubscriptionStatus(s.Status),
		CancelAtPeriodEnd: s.CancelAtPeriodEnd,
		CancelAt:          unixTime(s.CancelAt),
		Created:           time.Unix(s.Created, 0).UTC(),
	}
	if s.Customer != nil {
		sub.CustomerID = s.Customer.ID
	}
	// The period lives on the subscription's item since Stripe's 2025
	// API versions; the plan's subscriptions have one item.
	if s.Items != nil && len(s.Items.Data) > 0 {
		item := s.Items.Data[0]
		sub.CurrentPeriodEnd = unixTime(item.CurrentPeriodEnd)
		if item.Price != nil {
			sub.PriceID = item.Price.ID
			if item.Price.Recurring != nil {
				sub.Interval = string(item.Price.Recurring.Interval)
			}
		}
	}

	return sub
}

func unixTime(seconds int64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	t := time.Unix(seconds, 0).UTC()

	return &t
}
