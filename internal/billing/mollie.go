package billing

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// MollieConfig is what the Mollie client needs.
type MollieConfig struct {
	// APIKey is the profile's key: test_… or live_….
	APIKey string
	// APIBase replaces https://api.mollie.com/v2, for tests and the local
	// fake (cmd/molliefake); empty in production.
	APIBase string
	// Timeout bounds each request of the background work, which is tried
	// three times.
	Timeout time.Duration
	// InteractiveTimeout bounds each request made while a person waits,
	// which is tried once, and a second time only if the request's
	// deadline leaves room for it.
	InteractiveTimeout time.Duration
}

// Mollie is a thin client of the Mollie API for the few endpoints the paid
// plan uses. (The community Go client sets idempotency keys through one
// generator per client, so a key of the request's own, which the customer
// and the subscriptions need, can't be given safely under concurrency; it
// also reads its key from the environment and doesn't retry.)
type Mollie struct {
	key      string
	base     string
	http     *http.Client
	attempts int
	quick    *Mollie
}

// MollieAPI is Mollie's API address.
const MollieAPI = "https://api.mollie.com/v2"

// NewMollie returns the client for the key.
func NewMollie(cfg MollieConfig) *Mollie {
	base := strings.TrimSuffix(cfg.APIBase, "/")
	if base == "" {
		base = MollieAPI
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	quick := cfg.InteractiveTimeout
	if quick <= 0 {
		quick = 10 * time.Second
	}
	m := &Mollie{key: cfg.APIKey, base: base, http: &http.Client{Timeout: timeout}, attempts: 3}
	m.quick = &Mollie{key: cfg.APIKey, base: base, http: &http.Client{Timeout: quick}, attempts: 2}
	m.quick.quick = m.quick

	return m
}

// Interactive returns the client for requests a person waits for: a short
// timeout, and a second attempt only if the deadline leaves room for it.
func (m *Mollie) Interactive() *Mollie {
	return m.quick
}

func (m *Mollie) Name() string { return "mollie" }

// APIError is an error answer of the API.
type APIError struct {
	Status int    `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Field  string `json:"field"`
}

func (e *APIError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("mollie: %d %s: %s (%s)", e.Status, e.Title, e.Detail, e.Field)
	}

	return fmt.Sprintf("mollie: %d %s: %s", e.Status, e.Title, e.Detail)
}

func (e *APIError) Is(target error) bool {
	return target == ErrNotFound && e.Status == http.StatusNotFound
}

// retryable reports whether an answer may change when asked again: the
// network, Mollie's 5xx and 429, and 409 (the same idempotency key in
// flight).
func retryable(err error) bool {
	var api *APIError
	if !errors.As(err, &api) {
		return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
	}

	return api.Status >= 500 || api.Status == http.StatusTooManyRequests || api.Status == http.StatusConflict
}

// call sends a request and decodes the answer into out. A POST without an
// idempotency key gets a random one, so its retries can't do it twice.
func (m *Mollie) call(ctx context.Context, method, path, key string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	if method == http.MethodPost && key == "" {
		key = randomKey()
	}
	var err error
	for attempt := range m.attempts {
		if attempt > 0 {
			wait := time.Duration(attempt) * 300 * time.Millisecond
			// A retry only when the caller's deadline leaves room for a
			// whole request: a person waiting gets an answer in time.
			if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < wait+m.http.Timeout {
				return err
			}
			select {
			case <-ctx.Done():
				return err
			case <-time.After(wait):
			}
		}
		if err = m.once(ctx, method, path, key, payload, out); err == nil || !retryable(err) {
			return err
		}
	}

	return err
}

func (m *Mollie) once(ctx context.Context, method, path, key string, payload []byte, out any) error {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.key)
	req.Header.Set("Accept", "application/hal+json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := m.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		api := &APIError{Status: res.StatusCode}
		_ = json.Unmarshal(data, api)
		api.Status = res.StatusCode
		return api
	}
	if out == nil || len(data) == 0 {
		return nil
	}

	return json.Unmarshal(data, out)
}

func randomKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)

	return hex.EncodeToString(b)
}

type amountJSON struct {
	Currency string `json:"currency"`
	Value    string `json:"value"`
}

func toAmount(m Money) amountJSON {
	return amountJSON{Currency: m.Currency, Value: m.Value()}
}

func (a *amountJSON) money() Money {
	if a == nil {
		return Money{}
	}
	m, _ := ParseMoney(a.Value, a.Currency)

	return m
}

type link struct {
	Href string `json:"href"`
}

// metadata reads what the app attached; anything else reads as none.
func metadata(raw json.RawMessage) Metadata {
	var md Metadata
	_ = json.Unmarshal(raw, &md)

	return md
}

func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	t = t.UTC()

	return &t
}

func parseDate(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil
	}

	return &t
}

// Customers.

func (m *Mollie) CreateCustomer(ctx context.Context, c NewCustomer) (Customer, error) {
	var out struct {
		ID    string `json:"id"`
		Links struct {
			Dashboard link `json:"dashboard"`
		} `json:"_links"`
	}
	body := map[string]any{"metadata": Metadata{UserID: c.UserID}}
	if c.Email != "" {
		body["email"] = c.Email
	}
	if err := m.call(ctx, http.MethodPost, "/customers", c.IdempotencyKey, body, &out); err != nil {
		return Customer{}, err
	}

	return Customer{ID: out.ID, DashboardURL: out.Links.Dashboard.Href}, nil
}

func (m *Mollie) UpdateCustomerEmail(ctx context.Context, customerID, email string) error {
	return m.call(ctx, http.MethodPatch, "/customers/"+url.PathEscape(customerID), "", map[string]any{"email": email}, nil)
}

// Payments.

type paymentJSON struct {
	ID                string          `json:"id"`
	Status            string          `json:"status"`
	SequenceType      string          `json:"sequenceType"`
	Amount            *amountJSON     `json:"amount"`
	AmountRefunded    *amountJSON     `json:"amountRefunded"`
	AmountChargedBack *amountJSON     `json:"amountChargedBack"`
	Description       string          `json:"description"`
	Method            string          `json:"method"`
	CustomerID        string          `json:"customerId"`
	MandateID         string          `json:"mandateId"`
	SubscriptionID    string          `json:"subscriptionId"`
	Metadata          json.RawMessage `json:"metadata"`
	CreatedAt         string          `json:"createdAt"`
	PaidAt            string          `json:"paidAt"`
	FailedAt          string          `json:"failedAt"`
	IsCancelable      bool            `json:"isCancelable"`
	CountryCode       string          `json:"countryCode"`
	BillingAddress    *struct {
		Country string `json:"country"`
	} `json:"billingAddress"`
	Details *struct {
		CardCountryCode string `json:"cardCountryCode"`
		ConsumerAccount string `json:"consumerAccount"`
	} `json:"details"`
	Links struct {
		Checkout *link `json:"checkout"`
	} `json:"_links"`
}

func (p paymentJSON) payment() Payment {
	out := Payment{
		ID: p.ID, CustomerID: p.CustomerID, SubscriptionID: p.SubscriptionID, MandateID: p.MandateID,
		SequenceType: p.SequenceType, Status: PaymentStatus(p.Status), Amount: p.Amount.money(),
		Refunded: p.AmountRefunded.money(), ChargedBack: p.AmountChargedBack.money(), Method: p.Method,
		Description: p.Description, Metadata: metadata(p.Metadata), PaidAt: parseTime(p.PaidAt),
		FailedAt: parseTime(p.FailedAt), Cancelable: p.IsCancelable, DetectedCountry: strings.ToUpper(p.CountryCode),
	}
	if t := parseTime(p.CreatedAt); t != nil {
		out.CreatedAt = *t
	}
	if p.Links.Checkout != nil {
		out.CheckoutURL = p.Links.Checkout.Href
	}
	if p.BillingAddress != nil {
		out.BillingCountry = strings.ToUpper(p.BillingAddress.Country)
	}
	if p.Details != nil {
		out.CardCountry = strings.ToUpper(p.Details.CardCountryCode)
		if iban := strings.ReplaceAll(p.Details.ConsumerAccount, " ", ""); len(iban) > 2 && isLetters(iban[:2]) {
			out.AccountCountry = strings.ToUpper(iban[:2])
		}
	}

	return out
}

func isLetters(s string) bool {
	for _, r := range s {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}

	return true
}

func (m *Mollie) CreateFirstPayment(ctx context.Context, p NewFirstPayment) (Payment, error) {
	var out paymentJSON
	body := map[string]any{
		"amount":       toAmount(p.Amount),
		"description":  p.Description,
		"redirectUrl":  p.RedirectURL,
		"webhookUrl":   p.WebhookURL,
		"customerId":   p.CustomerID,
		"sequenceType": "first",
		"metadata":     p.Metadata,
	}
	if len(p.Methods) > 0 {
		body["method"] = p.Methods
	}
	err := m.call(ctx, http.MethodPost, "/payments", p.IdempotencyKey, body, &out)

	return out.payment(), err
}

func (m *Mollie) Payment(ctx context.Context, id string) (Payment, error) {
	var out paymentJSON
	err := m.call(ctx, http.MethodGet, "/payments/"+url.PathEscape(id), "", nil, &out)

	return out.payment(), err
}

func (m *Mollie) CustomerPayments(ctx context.Context, customerID string, limit int) ([]Payment, error) {
	limit = max(limit, 1)
	payments := []Payment{}
	path := "/customers/" + url.PathEscape(customerID) + "/payments?limit=" + strconv.Itoa(min(limit, 250))
	for path != "" && len(payments) < limit {
		var out struct {
			Embedded struct {
				Payments []paymentJSON `json:"payments"`
			} `json:"_embedded"`
			Links pageLinks `json:"_links"`
		}
		if err := m.call(ctx, http.MethodGet, path, "", nil, &out); err != nil {
			return nil, err
		}
		for _, p := range out.Embedded.Payments {
			if len(payments) < limit {
				payments = append(payments, p.payment())
			}
		}
		path = m.next(out.Links)
	}

	return payments, nil
}

// pageLinks are a list page's links: the next page, if any.
type pageLinks struct {
	Next *link `json:"next"`
}

// next is the path of the next page of a list, or "" on the last; a link
// elsewhere than the API is not followed.
func (m *Mollie) next(l pageLinks) string {
	if l.Next == nil || !strings.HasPrefix(l.Next.Href, m.base+"/") {
		return ""
	}

	return strings.TrimPrefix(l.Next.Href, m.base)
}

func (m *Mollie) CancelPayment(ctx context.Context, id string) error {
	return m.call(ctx, http.MethodDelete, "/payments/"+url.PathEscape(id), "", nil, nil)
}

func (m *Mollie) Refund(ctx context.Context, r NewRefund) (Refund, error) {
	var out struct {
		ID        string      `json:"id"`
		PaymentID string      `json:"paymentId"`
		Amount    *amountJSON `json:"amount"`
		Status    string      `json:"status"`
	}
	err := m.call(ctx, http.MethodPost, "/payments/"+url.PathEscape(r.PaymentID)+"/refunds", r.IdempotencyKey,
		map[string]any{"amount": toAmount(r.Amount), "description": r.Description}, &out)

	return Refund{ID: out.ID, PaymentID: out.PaymentID, Amount: out.Amount.money(), Status: out.Status}, err
}

// Mandates.

func (m *Mollie) Mandates(ctx context.Context, customerID string) ([]Mandate, error) {
	mandates := []Mandate{}
	path := "/customers/" + url.PathEscape(customerID) + "/mandates?limit=250"
	for path != "" {
		page, links, err := m.mandatePage(ctx, path)
		if err != nil {
			return nil, err
		}
		mandates = append(mandates, page...)
		path = m.next(links)
	}

	return mandates, nil
}

func (m *Mollie) mandatePage(ctx context.Context, path string) ([]Mandate, pageLinks, error) {
	var out struct {
		Embedded struct {
			Mandates []struct {
				ID        string `json:"id"`
				Status    string `json:"status"`
				Method    string `json:"method"`
				CreatedAt string `json:"createdAt"`
				Details   struct {
					ConsumerAccount string `json:"consumerAccount"`
					CardNumber      string `json:"cardNumber"`
					CardLabel       string `json:"cardLabel"`
				} `json:"details"`
			} `json:"mandates"`
		} `json:"_embedded"`
		Links pageLinks `json:"_links"`
	}
	if err := m.call(ctx, http.MethodGet, path, "", nil, &out); err != nil {
		return nil, pageLinks{}, err
	}
	mandates := []Mandate{}
	for _, md := range out.Embedded.Mandates {
		mandate := Mandate{ID: md.ID, Status: md.Status, Method: md.Method,
			Summary: MandateSummary(md.Method, md.Details.CardLabel, md.Details.CardNumber, md.Details.ConsumerAccount)}
		if t := parseTime(md.CreatedAt); t != nil {
			mandate.CreatedAt = *t
		}
		mandates = append(mandates, mandate)
	}

	return mandates, out.Links, nil
}

// MandateSummary describes a mandate without giving the whole number
// away: "Visa ••4242", "SEPA DE…1234", "PayPal".
func MandateSummary(method, cardLabel, cardNumber, account string) string {
	last := func(s string, n int) string {
		s = strings.ReplaceAll(s, " ", "")
		if len(s) <= n {
			return s
		}
		return s[len(s)-n:]
	}
	switch method {
	case "creditcard":
		label := cardLabel
		if label == "" {
			label = "Card"
		}
		return label + " ••" + last(cardNumber, 4)
	case "directdebit":
		account = strings.ReplaceAll(account, " ", "")
		if len(account) < 6 {
			return "SEPA Direct Debit"
		}
		return "SEPA " + strings.ToUpper(account[:2]) + "…" + last(account, 4)
	case "paypal":
		return "PayPal"
	}

	return method
}

// Subscriptions.

type subscriptionJSON struct {
	ID              string          `json:"id"`
	CustomerID      string          `json:"customerId"`
	Status          string          `json:"status"`
	Amount          *amountJSON     `json:"amount"`
	Interval        string          `json:"interval"`
	MandateID       string          `json:"mandateId"`
	StartDate       string          `json:"startDate"`
	NextPaymentDate string          `json:"nextPaymentDate"`
	Metadata        json.RawMessage `json:"metadata"`
	CreatedAt       string          `json:"createdAt"`
	CanceledAt      string          `json:"canceledAt"`
}

func (s subscriptionJSON) subscription() Subscription {
	out := Subscription{
		ID: s.ID, CustomerID: s.CustomerID, Status: SubscriptionStatus(s.Status), Amount: s.Amount.money(),
		Interval: fromMollieInterval(s.Interval), MandateID: s.MandateID, StartDate: parseDate(s.StartDate),
		NextPaymentDate: parseDate(s.NextPaymentDate), Metadata: metadata(s.Metadata), CanceledAt: parseTime(s.CanceledAt),
	}
	if t := parseTime(s.CreatedAt); t != nil {
		out.CreatedAt = *t
	}

	return out
}

func mollieInterval(i Interval) string {
	if i == Yearly {
		return "12 months"
	}

	return "1 month"
}

func fromMollieInterval(s string) Interval {
	switch s {
	case "12 months", "1 year", "365 days", "52 weeks":
		return Yearly
	}

	return Monthly
}

func (m *Mollie) CreateSubscription(ctx context.Context, s NewSubscription) (Subscription, error) {
	var out subscriptionJSON
	body := map[string]any{
		"amount":      toAmount(s.Amount),
		"interval":    mollieInterval(s.Interval),
		"startDate":   s.StartDate.UTC().Format(time.DateOnly),
		"description": s.Description,
		"webhookUrl":  s.WebhookURL,
		"metadata":    s.Metadata,
	}
	if s.MandateID != "" {
		body["mandateId"] = s.MandateID
	}
	err := m.call(ctx, http.MethodPost, "/customers/"+url.PathEscape(s.CustomerID)+"/subscriptions", s.IdempotencyKey, body, &out)

	return out.subscription(), err
}

func (m *Mollie) Subscriptions(ctx context.Context, customerID string) ([]Subscription, error) {
	subs := []Subscription{}
	path := "/customers/" + url.PathEscape(customerID) + "/subscriptions?limit=250"
	for path != "" {
		var out struct {
			Embedded struct {
				Subscriptions []subscriptionJSON `json:"subscriptions"`
			} `json:"_embedded"`
			Links pageLinks `json:"_links"`
		}
		if err := m.call(ctx, http.MethodGet, path, "", nil, &out); err != nil {
			return nil, err
		}
		for _, s := range out.Embedded.Subscriptions {
			subs = append(subs, s.subscription())
		}
		path = m.next(out.Links)
	}

	return subs, nil
}

func (m *Mollie) subscription(ctx context.Context, customerID, id string) (Subscription, error) {
	var out subscriptionJSON
	err := m.call(ctx, http.MethodGet, "/customers/"+url.PathEscape(customerID)+"/subscriptions/"+url.PathEscape(id), "", nil, &out)

	return out.subscription(), err
}

func (m *Mollie) CancelSubscription(ctx context.Context, customerID, id string) (Subscription, error) {
	var out subscriptionJSON
	err := m.call(ctx, http.MethodDelete, "/customers/"+url.PathEscape(customerID)+"/subscriptions/"+url.PathEscape(id), "", nil, &out)
	if err == nil {
		return out.subscription(), nil
	}
	if current, gerr := m.subscription(ctx, customerID, id); gerr == nil && !current.Live() {
		return current, nil
	}

	return Subscription{}, err
}

func (m *Mollie) UpdateSubscription(ctx context.Context, customerID, id string, u SubscriptionUpdate) (Subscription, error) {
	body := map[string]any{}
	if u.Amount.Cents > 0 {
		body["amount"] = toAmount(u.Amount)
	}
	if u.Interval != "" {
		body["interval"] = mollieInterval(u.Interval)
	}
	if u.StartDate != nil {
		body["startDate"] = u.StartDate.UTC().Format(time.DateOnly)
	}
	if u.Description != "" {
		body["description"] = u.Description
	}
	if u.MandateID != "" {
		body["mandateId"] = u.MandateID
	}
	var out subscriptionJSON
	err := m.call(ctx, http.MethodPatch, "/customers/"+url.PathEscape(customerID)+"/subscriptions/"+url.PathEscape(id), u.IdempotencyKey,
		body, &out)

	return out.subscription(), err
}

var _ Provider = (*Mollie)(nil)
