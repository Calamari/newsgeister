package billing

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Provider is the payment provider as the app uses it. Mollie implements
// it (NewMollie); the fake in molliefake serves the same API for tests.
// Every method is one or a few HTTP requests and is called outside any
// database transaction.
type Provider interface {
	// Name is the provider's name as the tables keep it ("mollie").
	Name() string

	CreateCustomer(ctx context.Context, c NewCustomer) (Customer, error)
	UpdateCustomerEmail(ctx context.Context, customerID, email string) error

	// CreateFirstPayment starts a payment the person pays on the
	// provider's page (CheckoutURL); paying it gives a mandate for later
	// payments.
	CreateFirstPayment(ctx context.Context, p NewFirstPayment) (Payment, error)
	Payment(ctx context.Context, id string) (Payment, error)
	// CustomerPayments returns the customer's payments, newest first, at
	// most limit.
	CustomerPayments(ctx context.Context, customerID string, limit int) ([]Payment, error)
	CancelPayment(ctx context.Context, id string) error
	Refund(ctx context.Context, r NewRefund) (Refund, error)

	Mandates(ctx context.Context, customerID string) ([]Mandate, error)

	CreateSubscription(ctx context.Context, s NewSubscription) (Subscription, error)
	Subscriptions(ctx context.Context, customerID string) ([]Subscription, error)
	// CancelSubscription ends the subscription at once: nothing more is
	// charged. One that ended already is returned as it is.
	CancelSubscription(ctx context.Context, customerID, id string) (Subscription, error)
	// UpdateSubscription changes a live subscription in place (a
	// cancelled one can't be): what u sets, nothing else.
	UpdateSubscription(ctx context.Context, customerID, id string, u SubscriptionUpdate) (Subscription, error)
}

// SubscriptionUpdate is a change to a live subscription; zero fields stay
// as they are.
type SubscriptionUpdate struct {
	Amount      Money
	Interval    Interval
	StartDate   *time.Time
	Description string
	MandateID   string
	// IdempotencyKey makes a repeat give the first answer.
	IdempotencyKey string
}

// ErrNotFound is returned for an object the provider doesn't have (or
// that isn't this account's).
var ErrNotFound = errors.New("billing: the provider has no such object")

// Money is an amount in the smallest unit of its currency (cents).
type Money struct {
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
}

// ParseMoney reads a decimal amount ("9.90") in currency.
func ParseMoney(value, currency string) (Money, error) {
	whole, frac, _ := strings.Cut(strings.TrimSpace(value), ".")
	if whole == "" || len(frac) > 2 || strings.HasPrefix(whole, "-") {
		return Money{}, fmt.Errorf("billing: %q is not an amount like 9.90", value)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return Money{}, fmt.Errorf("billing: %q is not an amount like 9.90", value)
	}
	frac = (frac + "00")[:2]
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return Money{}, fmt.Errorf("billing: %q is not an amount like 9.90", value)
	}

	return Money{Cents: w*100 + f, Currency: strings.ToUpper(currency)}, nil
}

// Value is the amount as a decimal string ("9.90").
func (m Money) Value() string {
	return fmt.Sprintf("%d.%02d", m.Cents/100, m.Cents%100)
}

func (m Money) String() string {
	return m.Currency + " " + m.Value()
}

// Interval is the length of a paid period.
type Interval string

const (
	Monthly Interval = "month"
	Yearly  Interval = "year"
)

// ParseInterval reads month or year.
func ParseInterval(s string) (Interval, bool) {
	switch Interval(s) {
	case Monthly, Yearly:
		return Interval(s), true
	}

	return "", false
}

// After is the end of a period of this length that starts at t.
func (i Interval) After(t time.Time) time.Time {
	if i == Yearly {
		return t.AddDate(1, 0, 0)
	}

	return t.AddDate(0, 1, 0)
}

// NewCustomer is a customer to make for a person.
type NewCustomer struct {
	UserID int64
	Email  string
	// IdempotencyKey makes a repeat (within the provider's window) give
	// the customer made the first time.
	IdempotencyKey string
}

// Customer is a provider's customer.
type Customer struct {
	ID string
	// DashboardURL opens the customer in the provider's dashboard.
	DashboardURL string
}

// Purpose says why the app asked for a first payment.
type Purpose string

const (
	// PurposeUpgrade: the first period of a new subscription.
	PurposeUpgrade Purpose = "upgrade"
	// PurposeMakeUp: the period a failed or charged-back payment left
	// unpaid, with a new payment method.
	PurposeMakeUp Purpose = "makeup"
	// PurposeMethod: a new payment method while nothing is owed: a first
	// payment of 0.00 EUR by card or PayPal (the methods Mollie takes a
	// zero amount with), which charges nothing.
	PurposeMethod Purpose = "method"
)

// Metadata is what the app attaches to a payment or a subscription.
type Metadata struct {
	UserID   int64    `json:"user_id,omitempty"`
	Purpose  Purpose  `json:"purpose,omitempty"`
	Interval Interval `json:"interval,omitempty"`
	// FirstPayment is, on a subscription, the first payment it was made
	// for: a repeated webhook finds it and makes no second one.
	FirstPayment string `json:"first_payment,omitempty"`
	// Subscription is, on a make-up or method payment, the subscription it
	// is for.
	Subscription string `json:"subscription,omitempty"`
}

// NewFirstPayment is a first payment to start.
type NewFirstPayment struct {
	CustomerID string
	Amount     Money
	// Methods limits the methods offered on the checkout (none: every
	// method the profile has).
	Methods        []string
	Description    string
	RedirectURL    string
	WebhookURL     string
	Metadata       Metadata
	IdempotencyKey string
}

// PaymentStatus is a payment's status.
type PaymentStatus string

const (
	PaymentOpen       PaymentStatus = "open"
	PaymentPending    PaymentStatus = "pending"
	PaymentAuthorized PaymentStatus = "authorized"
	PaymentPaid       PaymentStatus = "paid"
	PaymentCanceled   PaymentStatus = "canceled"
	PaymentExpired    PaymentStatus = "expired"
	PaymentFailed     PaymentStatus = "failed"
)

// Unsettled reports whether the payment may still be paid.
func (s PaymentStatus) Unsettled() bool {
	return s == PaymentOpen || s == PaymentPending || s == PaymentAuthorized
}

// Failed reports whether the payment won't be paid.
func (s PaymentStatus) Failed() bool {
	return s == PaymentCanceled || s == PaymentExpired || s == PaymentFailed
}

// Payment is a provider's payment.
type Payment struct {
	ID             string
	CustomerID     string
	SubscriptionID string
	MandateID      string
	// SequenceType is first, recurring or oneoff.
	SequenceType string
	Status       PaymentStatus
	Amount       Money
	Refunded     Money
	ChargedBack  Money
	Method       string
	Description  string
	Metadata     Metadata
	CreatedAt    time.Time
	PaidAt       *time.Time
	FailedAt     *time.Time
	// ChargedBackAt is when the app first saw a chargeback (the payment
	// doesn't say); the store fills it in.
	ChargedBackAt *time.Time
	// CheckoutURL is the page the person pays an open payment on.
	CheckoutURL string
	Cancelable  bool
	// Country evidence for VAT, as the provider gives it: the billing
	// address's country, the card's country, the bank account's country
	// (from the IBAN) and the country the provider detected.
	BillingCountry  string
	CardCountry     string
	AccountCountry  string
	DetectedCountry string
}

// Settled reports whether the payment counts as paid: paid and neither
// refunded nor charged back in full.
func (p Payment) Settled() bool {
	return p.Status == PaymentPaid && p.Refunded.Cents < p.Amount.Cents && p.ChargedBack.Cents == 0
}

// NewRefund is a refund to make.
type NewRefund struct {
	PaymentID      string
	Amount         Money
	Description    string
	IdempotencyKey string
}

// Refund is a refund made.
type Refund struct {
	ID        string
	PaymentID string
	Amount    Money
	Status    string
}

// Mandate is a person's permission for later payments.
type Mandate struct {
	ID string
	// Status is valid, pending or invalid.
	Status    string
	Method    string
	CreatedAt time.Time
	// Summary describes it for the person: "Visa ••4242", "SEPA DE…1234".
	Summary string
}

// Valid reports whether payments can be taken with the mandate.
func (m Mandate) Valid() bool {
	return m.Status == "valid" || m.Status == "pending"
}

// SubscriptionStatus is a subscription's status.
type SubscriptionStatus string

const (
	SubscriptionPending   SubscriptionStatus = "pending"
	SubscriptionActive    SubscriptionStatus = "active"
	SubscriptionSuspended SubscriptionStatus = "suspended"
	SubscriptionCanceled  SubscriptionStatus = "canceled"
	SubscriptionCompleted SubscriptionStatus = "completed"
)

// Live reports whether the subscription still charges (or will). A
// suspended one doesn't: Mollie stopped it after its mandate's payments
// kept failing, and the app ends it like one Mollie cancelled.
func (s SubscriptionStatus) Live() bool {
	return s == SubscriptionPending || s == SubscriptionActive
}

// NewSubscription is a subscription to make on a mandate.
type NewSubscription struct {
	CustomerID     string
	MandateID      string
	Amount         Money
	Interval       Interval
	StartDate      time.Time
	Description    string
	WebhookURL     string
	Metadata       Metadata
	IdempotencyKey string
}

// Subscription is a provider's subscription.
type Subscription struct {
	ID              string
	CustomerID      string
	Status          SubscriptionStatus
	Amount          Money
	Interval        Interval
	MandateID       string
	StartDate       *time.Time
	NextPaymentDate *time.Time
	Metadata        Metadata
	CreatedAt       time.Time
	CanceledAt      *time.Time
}

// Live reports whether the subscription still charges (or will).
func (s Subscription) Live() bool {
	return s.Status.Live()
}
