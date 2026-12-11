package billing

import (
	"context"
	"errors"
	"net/http"
	"strconv"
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
	// Timeout bounds each request to Stripe.
	Timeout time.Duration
}

// Client is the app's view of the Stripe API.
type Client struct {
	sc *stripe.Client
}

// NewClient returns a client for the account. Requests are retried twice on
// network errors and on Stripe's 409/429/5xx answers, as stripe-go does.
func NewClient(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	backend := &stripe.BackendConfig{
		HTTPClient:        &http.Client{Timeout: timeout},
		MaxNetworkRetries: stripe.Int64(2),
		LeveledLogger:     &stripe.LeveledLogger{Level: stripe.LevelNull},
	}
	if cfg.APIBase != "" {
		backend.URL = stripe.String(cfg.APIBase)
	}

	return &Client{sc: stripe.NewClient(cfg.SecretKey, stripe.WithBackends(stripe.NewBackendsWithConfig(backend)))}
}

// Price is a Stripe price as the app shows it: the amount in the smallest
// unit of the currency (cents), per interval.
type Price struct {
	ID            string `json:"id"`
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

// Price reads a price from Stripe.
func (c *Client) Price(ctx context.Context, id string) (Price, error) {
	p, err := c.sc.V1Prices.Retrieve(ctx, id, nil)
	if err != nil {
		return Price{}, err
	}
	if !p.Active || p.Recurring == nil || p.CustomUnitAmount != nil {
		return Price{}, ErrUnusablePrice
	}

	return Price{
		ID:            p.ID,
		Amount:        p.UnitAmount,
		Currency:      string(p.Currency),
		Interval:      string(p.Recurring.Interval),
		IntervalCount: max(p.Recurring.IntervalCount, 1),
		TaxBehavior:   string(p.TaxBehavior),
	}, nil
}

// CreateCustomer makes the Stripe customer of a person. The caller makes
// sure a person gets one customer only (billing_customers, under a lock).
func (c *Client) CreateCustomer(ctx context.Context, userID int64, email string) (string, error) {
	params := &stripe.CustomerCreateParams{Metadata: map[string]string{"user_id": strconv.FormatInt(userID, 10)}}
	if email != "" {
		params.Email = stripe.String(email)
	}
	customer, err := c.sc.V1Customers.Create(ctx, params)
	if err != nil {
		return "", err
	}

	return customer.ID, nil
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
}

// Cancelling reports whether the subscription is set to end.
func (s Subscription) Cancelling() bool {
	return s.CancelAtPeriodEnd || s.CancelAt != nil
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

// SetCancelAtPeriodEnd sets the subscription to end at the end of the
// period it is in (cancel true), or to go on (cancel false, which also
// clears an end date set elsewhere). It returns the subscription as Stripe
// has it afterwards.
func (c *Client) SetCancelAtPeriodEnd(ctx context.Context, subscriptionID string, cancel bool) (Subscription, error) {
	params := &stripe.SubscriptionUpdateParams{CancelAtPeriodEnd: stripe.Bool(cancel)}
	if !cancel {
		params.UnsetFields = append(params.UnsetFields, stripe.SubscriptionUpdateParamsUnsetFieldCancelAt)
	}
	sub, err := c.sc.V1Subscriptions.Update(ctx, subscriptionID, params)
	if err != nil {
		return Subscription{}, err
	}

	return fromStripe(sub), nil
}

// CancelNow ends the subscription at once, without a refund (for account
// deletion).
func (c *Client) CancelNow(ctx context.Context, subscriptionID string) (Subscription, error) {
	sub, err := c.sc.V1Subscriptions.Cancel(ctx, subscriptionID, nil)
	if err != nil {
		return Subscription{}, err
	}

	return fromStripe(sub), nil
}

func fromStripe(s *stripe.Subscription) Subscription {
	sub := Subscription{
		ID:                s.ID,
		Status:            domain.SubscriptionStatus(s.Status),
		CancelAtPeriodEnd: s.CancelAtPeriodEnd,
		CancelAt:          unixTime(s.CancelAt),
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
