// Package molliefake is a stand-in for the parts of the Mollie API the app
// uses, for tests and for trying billing locally without a Mollie key
// (cmd/molliefake). It keeps customers, payments, mandates and
// subscriptions in memory, serves a pretend hosted checkout, and calls the
// webhooks the way Mollie does: a form post with the object's id only. It
// behaves like Mollie where the app depends on it: a first payment gives a
// mandate, a subscription needs a valid mandate, cancelling a subscription
// ends it at once, payments can fail, expire, be cancelled or charged
// back, idempotency keys replay the first answer. No money moves and
// nothing leaves the machine; the app refuses its address
// (MOLLIE_API_BASE) in production.
package molliefake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/internal/billing"
)

// Fake is the fake Mollie account. Its handler serves the API under /v2/
// and the pretend checkout pages.
type Fake struct {
	// Base is the address the fake is reachable at (set by the caller once
	// the server listens).
	Base string
	// Now is the fake's clock; time.Now when nil.
	Now func() time.Time
	// AutoFlush calls the webhooks right after the API request or page
	// that caused them, as Mollie does.
	AutoFlush bool
	// CancelableOpen makes open payments cancelable (Mollie allows it for
	// some methods only).
	CancelableOpen bool
	// RenewEarly dates a renewal now instead of on the subscription's next
	// payment date: the local server's dashboard charges "the next payment"
	// at once, since the app there runs on the real clock.
	RenewEarly bool

	mu            sync.Mutex
	next          int
	customers     map[string]*customer
	payments      map[string]*payment
	mandates      map[string]*mandate
	subscriptions map[string]*subscription
	refunds       []Refund
	idempotent    map[string]stored
	requests      map[string]int
	fail          int
	failOn        map[string]int
	outbox        []Call
}

// Call is a webhook call: the object's id posted to a URL.
type Call struct {
	URL string
	ID  string
}

type stored struct {
	request string
	status  int
	body    []byte
}

type customer struct {
	ID       string
	Email    string
	Metadata json.RawMessage
}

type payment struct {
	ID             string
	Customer       string
	Subscription   string
	Mandate        string
	SequenceType   string
	Status         string
	Amount         billing.Money
	Refunded       int64
	ChargedBack    int64
	Description    string
	Method         string
	RedirectURL    string
	WebhookURL     string
	Metadata       json.RawMessage
	Created        time.Time
	Paid           time.Time
	Failed         time.Time
	Expires        time.Time
	CardCountry    string
	Account        string
	BillingCountry string
}

type mandate struct {
	ID       string
	Customer string
	Status   string
	Method   string
	Card     string
	Label    string
	Account  string
	Created  time.Time
}

type subscription struct {
	ID          string
	Customer    string
	Status      string
	Amount      billing.Money
	Interval    string
	Mandate     string
	Start       time.Time
	NextPayment time.Time
	Description string
	WebhookURL  string
	Metadata    json.RawMessage
	Created     time.Time
	Canceled    time.Time
}

// Refund is a refund the fake made.
type Refund struct {
	ID          string
	Payment     string
	Amount      billing.Money
	Description string
}

// New returns an empty fake account.
func New() *Fake {
	return &Fake{
		customers:     map[string]*customer{},
		payments:      map[string]*payment{},
		mandates:      map[string]*mandate{},
		subscriptions: map[string]*subscription{},
		idempotent:    map[string]stored{},
		requests:      map[string]int{},
	}
}

func (f *Fake) now() time.Time {
	if f.Now != nil {
		return f.Now().UTC()
	}

	return time.Now().UTC()
}

func (f *Fake) id(prefix string) string {
	f.next++

	return fmt.Sprintf("%s_fake%04d", prefix, f.next)
}

// Requests returns how often "METHOD /path" was asked (the path without
// its query).
func (f *Fake) Requests(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.requests[key]
}

// RequestsLike counts the requests whose "METHOD /path" starts with
// prefix.
func (f *Fake) RequestsLike(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for key, count := range f.requests {
		if strings.HasPrefix(key, prefix) {
			n += count
		}
	}

	return n
}

// FailNext makes the next n API requests fail as Mollie's 500 does.
func (f *Fake) FailNext(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = n
}

// FailNextOn makes the next n requests whose "METHOD /path" starts with
// prefix fail as Mollie's 500 does.
func (f *Fake) FailNextOn(prefix string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failOn == nil {
		f.failOn = map[string]int{}
	}
	f.failOn[prefix] = n
}

// Customers returns the ids of the customers made.
func (f *Fake) Customers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return sortedKeys(f.customers)
}

// CustomerEmail returns a customer's email.
func (f *Fake) CustomerEmail(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.customers[id]; ok {
		return c.Email
	}

	return ""
}

// Payments returns the ids of a customer's payments, oldest first.
func (f *Fake) Payments(customerID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []string{}
	for _, id := range sortedKeys(f.payments) {
		if f.payments[id].Customer == customerID {
			ids = append(ids, id)
		}
	}

	return ids
}

// LastPayment returns the newest payment's id.
func (f *Fake) LastPayment() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := sortedKeys(f.payments)
	if len(ids) == 0 {
		return ""
	}

	return ids[len(ids)-1]
}

// PaymentStatus returns a payment's status.
func (f *Fake) PaymentStatus(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.payments[id]; ok {
		f.expire(p)
		return p.Status
	}

	return ""
}

// PaymentAmount returns a payment's amount and what was refunded of it.
func (f *Fake) PaymentAmount(id string) (amount, refunded int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.payments[id]; ok {
		return p.Amount.Cents, p.Refunded
	}

	return 0, 0
}

// Subscriptions returns the ids of a customer's subscriptions, oldest
// first.
func (f *Fake) Subscriptions(customerID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []string{}
	for _, id := range sortedKeys(f.subscriptions) {
		if f.subscriptions[id].Customer == customerID {
			ids = append(ids, id)
		}
	}

	return ids
}

// LiveSubscriptions returns the ids of a customer's subscriptions that
// still charge.
func (f *Fake) LiveSubscriptions(customerID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []string{}
	for _, id := range sortedKeys(f.subscriptions) {
		if s := f.subscriptions[id]; s.Customer == customerID && (s.Status == "active" || s.Status == "pending" || s.Status == "suspended") {
			ids = append(ids, id)
		}
	}

	return ids
}

// Subscription returns a subscription's status, start date, interval,
// amount and mandate.
func (f *Fake) Subscription(id string) (status string, start time.Time, interval string, amount int64, mandateID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.subscriptions[id]; ok {
		return s.Status, s.Start, s.Interval, s.Amount.Cents, s.Mandate
	}

	return "", time.Time{}, "", 0, ""
}

// Refunds returns the refunds made.
func (f *Fake) Refunds() []Refund {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]Refund(nil), f.refunds...)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

// Handler serves the fake's API and pages.
func (f *Fake) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/customers", f.api(f.createCustomer))
	mux.HandleFunc("PATCH /v2/customers/{id}", f.api(f.updateCustomer))
	mux.HandleFunc("GET /v2/customers/{id}/payments", f.api(f.customerPayments))
	mux.HandleFunc("GET /v2/customers/{id}/mandates", f.api(f.listMandates))
	mux.HandleFunc("POST /v2/customers/{id}/subscriptions", f.api(f.createSubscription))
	mux.HandleFunc("GET /v2/customers/{id}/subscriptions", f.api(f.listSubscriptions))
	mux.HandleFunc("GET /v2/customers/{id}/subscriptions/{sub}", f.api(f.getSubscription))
	mux.HandleFunc("PATCH /v2/customers/{id}/subscriptions/{sub}", f.api(f.updateSubscription))
	mux.HandleFunc("DELETE /v2/customers/{id}/subscriptions/{sub}", f.api(f.cancelSubscription))
	mux.HandleFunc("POST /v2/payments", f.api(f.createPayment))
	mux.HandleFunc("GET /v2/payments/{id}", f.api(f.getPayment))
	mux.HandleFunc("DELETE /v2/payments/{id}", f.api(f.cancelPayment))
	mux.HandleFunc("POST /v2/payments/{id}/refunds", f.api(f.createRefund))
	mux.HandleFunc("GET /checkout/{id}", f.checkoutPage)
	mux.HandleFunc("POST /checkout/{id}", f.checkoutAction)
	mux.HandleFunc("GET /dashboard/customers/{id}", f.dashboardPage)
	mux.HandleFunc("POST /dashboard/customers/{id}", f.dashboardAction)

	return mux
}

type apiError struct {
	status int
	title  string
	detail string
	field  string
}

func (e *apiError) encode() []byte {
	body := map[string]any{"status": e.status, "title": e.title, "detail": e.detail}
	if e.field != "" {
		body["field"] = e.field
	}
	data, _ := json.Marshal(body)

	return data
}

func notFound(kind, id string) *apiError {
	return &apiError{http.StatusNotFound, "Not Found", fmt.Sprintf("No %s exists with token %s.", kind, id), ""}
}

func unprocessable(detail, field string) *apiError {
	return &apiError{http.StatusUnprocessableEntity, "Unprocessable Entity", detail, field}
}

func (f *Fake) api(handle func(r *http.Request, body map[string]any) (any, *apiError)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/hal+json")
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer test_") {
			writeError(w, &apiError{http.StatusUnauthorized, "Unauthorized Request", "Missing authentication, or failed to authenticate", ""})
			return
		}
		raw := new(bytes.Buffer)
		_, _ = raw.ReadFrom(r.Body)
		body := map[string]any{}
		if raw.Len() > 0 {
			if err := json.Unmarshal(raw.Bytes(), &body); err != nil {
				writeError(w, &apiError{http.StatusBadRequest, "Bad Request", "The request body is not valid JSON.", ""})
				return
			}
		}
		f.mu.Lock()
		f.requests[r.Method+" "+r.URL.Path]++
		failing := f.fail > 0
		if failing {
			f.fail--
		}
		for prefix, n := range f.failOn {
			if n > 0 && strings.HasPrefix(r.Method+" "+r.URL.Path, prefix) {
				failing = true
				f.failOn[prefix] = n - 1
			}
		}
		key := r.Header.Get("Idempotency-Key")
		request := r.Method + " " + r.URL.Path + " " + raw.String()
		if earlier, ok := f.idempotent[key]; ok && key != "" && !failing {
			f.mu.Unlock()
			if earlier.request != request {
				writeError(w, &apiError{http.StatusBadRequest, "Bad Request", "The idempotency key was used before with other parameters.", ""})
				return
			}
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(earlier.status)
			_, _ = w.Write(earlier.body)
			return
		}
		var out any
		var apiErr *apiError
		if failing {
			apiErr = &apiError{http.StatusInternalServerError, "Internal Server Error", "Something went wrong at Mollie (fake).", ""}
		} else {
			out, apiErr = handle(r, body)
		}
		status, encoded := http.StatusOK, []byte(nil)
		switch {
		case apiErr != nil:
			status, encoded = apiErr.status, apiErr.encode()
		case out == nil:
			status = http.StatusNoContent
		default:
			encoded, _ = json.Marshal(out)
			if r.Method == http.MethodPost {
				status = http.StatusCreated
			}
		}
		if key != "" && !failing && r.Method == http.MethodPost {
			f.idempotent[key] = stored{request: request, status: status, body: encoded}
		}
		flush := f.AutoFlush && len(f.outbox) > 0
		f.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write(encoded)
		if flush {
			go f.flushSoon()
		}
	}
}

func (f *Fake) flushSoon() {
	time.Sleep(200 * time.Millisecond)
	if _, err := f.Flush(); err != nil {
		fmt.Println("molliefake:", err)
	}
}

func writeError(w http.ResponseWriter, e *apiError) {
	w.WriteHeader(e.status)
	_, _ = w.Write(e.encode())
}

func str(body map[string]any, key string) string {
	s, _ := body[key].(string)

	return s
}

func money(body map[string]any, key string) (billing.Money, *apiError) {
	a, _ := body[key].(map[string]any)
	if a == nil {
		return billing.Money{}, unprocessable("The amount is required.", key)
	}
	m, err := billing.ParseMoney(str(a, "value"), str(a, "currency"))
	if err != nil || str(a, "currency") == "" || !strings.Contains(str(a, "value"), ".") {
		return billing.Money{}, unprocessable("The amount is invalid.", key)
	}

	return m, nil
}

func rawJSON(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	data, _ := json.Marshal(v)

	return data
}

func amountJSON(m billing.Money) map[string]string {
	return map[string]string{"currency": m.Currency, "value": m.Value()}
}

func list(name string, data []any) map[string]any {
	return map[string]any{"count": len(data), "_embedded": map[string]any{name: data}, "_links": map[string]any{"next": nil}}
}

// Customers.

func (f *Fake) createCustomer(r *http.Request, body map[string]any) (any, *apiError) {
	c := &customer{ID: f.id("cst"), Email: str(body, "email"), Metadata: rawJSON(body["metadata"])}
	f.customers[c.ID] = c

	return f.customerJSON(c), nil
}

func (f *Fake) customerJSON(c *customer) map[string]any {
	return map[string]any{"resource": "customer", "id": c.ID, "mode": "test", "email": c.Email, "metadata": c.Metadata,
		"_links": map[string]any{"dashboard": map[string]string{"href": f.Base + "/dashboard/customers/" + c.ID}}}
}

func (f *Fake) updateCustomer(r *http.Request, body map[string]any) (any, *apiError) {
	c, ok := f.customers[r.PathValue("id")]
	if !ok {
		return nil, notFound("customer", r.PathValue("id"))
	}
	if email, ok := body["email"].(string); ok {
		c.Email = email
	}

	return f.customerJSON(c), nil
}

// Payments.

func (f *Fake) createPayment(r *http.Request, body map[string]any) (any, *apiError) {
	amount, apiErr := money(body, "amount")
	if apiErr != nil {
		return nil, apiErr
	}
	seq := str(body, "sequenceType")
	if seq == "" {
		seq = "oneoff"
	}
	c := str(body, "customerId")
	if seq != "oneoff" {
		if _, ok := f.customers[c]; !ok {
			return nil, unprocessable("A customer is required for a first or recurring payment.", "customerId")
		}
	}
	if str(body, "description") == "" {
		return nil, unprocessable("The description is required.", "description")
	}
	if str(body, "redirectUrl") == "" {
		return nil, unprocessable("The redirect URL is required.", "redirectUrl")
	}
	if amount.Cents < 1 && seq != "first" {
		return nil, unprocessable("The amount is lower than the minimum.", "amount")
	}
	now := f.now()
	p := &payment{ID: f.id("tr"), Customer: c, SequenceType: seq, Status: "open", Amount: amount,
		Description: str(body, "description"), RedirectURL: str(body, "redirectUrl"), WebhookURL: str(body, "webhookUrl"),
		Metadata: rawJSON(body["metadata"]), Created: now, Expires: now.Add(15 * time.Minute)}
	f.payments[p.ID] = p

	return f.paymentJSON(p), nil
}

// expire ends an open payment whose time ran out, as Mollie does, and
// calls its webhook.
func (f *Fake) expire(p *payment) {
	if p.Status == "open" && !p.Expires.IsZero() && !f.now().Before(p.Expires) {
		p.Status = "expired"
		f.call(p.WebhookURL, p.ID)
	}
}

func (f *Fake) paymentJSON(p *payment) map[string]any {
	f.expire(p)
	links := map[string]any{"self": map[string]string{"href": f.Base + "/v2/payments/" + p.ID}}
	if p.Status == "open" {
		links["checkout"] = map[string]string{"href": f.Base + "/checkout/" + p.ID}
	}
	out := map[string]any{
		"resource": "payment", "id": p.ID, "mode": "test", "status": p.Status, "sequenceType": p.SequenceType,
		"amount": amountJSON(p.Amount), "description": p.Description, "createdAt": p.Created.Format(time.RFC3339),
		"isCancelable": p.Status == "open" && f.CancelableOpen, "metadata": p.Metadata, "redirectUrl": p.RedirectURL,
		"webhookUrl": p.WebhookURL, "_links": links,
		"amountRefunded":  amountJSON(billing.Money{Cents: p.Refunded, Currency: p.Amount.Currency}),
		"amountRemaining": amountJSON(billing.Money{Cents: p.Amount.Cents - p.Refunded, Currency: p.Amount.Currency}),
	}
	if p.Customer != "" {
		out["customerId"] = p.Customer
	}
	if p.Subscription != "" {
		out["subscriptionId"] = p.Subscription
	}
	if p.Mandate != "" {
		out["mandateId"] = p.Mandate
	}
	if p.Method != "" {
		out["method"] = p.Method
	}
	if p.ChargedBack > 0 {
		out["amountChargedBack"] = amountJSON(billing.Money{Cents: p.ChargedBack, Currency: p.Amount.Currency})
	}
	if !p.Paid.IsZero() {
		out["paidAt"] = p.Paid.Format(time.RFC3339)
	}
	if !p.Failed.IsZero() {
		out["failedAt"] = p.Failed.Format(time.RFC3339)
	}
	if p.Status == "open" {
		out["expiresAt"] = p.Expires.Format(time.RFC3339)
	}
	details := map[string]any{}
	if p.CardCountry != "" {
		details["cardCountryCode"] = p.CardCountry
		details["cardNumber"] = "4242"
		details["cardLabel"] = "Visa"
	}
	if p.Account != "" {
		details["consumerAccount"] = p.Account
		details["consumerName"] = "Test Person"
	}
	if len(details) > 0 {
		out["details"] = details
	}
	if p.BillingCountry != "" {
		out["billingAddress"] = map[string]string{"country": p.BillingCountry}
	}

	return out
}

func (f *Fake) getPayment(r *http.Request, _ map[string]any) (any, *apiError) {
	p, ok := f.payments[r.PathValue("id")]
	if !ok {
		return nil, notFound("payment", r.PathValue("id"))
	}

	return f.paymentJSON(p), nil
}

func (f *Fake) customerPayments(r *http.Request, _ map[string]any) (any, *apiError) {
	c := r.PathValue("id")
	if _, ok := f.customers[c]; !ok {
		return nil, notFound("customer", c)
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	ids := sortedKeys(f.payments)
	slices.Reverse(ids)
	data := []any{}
	for _, id := range ids {
		if p := f.payments[id]; p.Customer == c && len(data) < limit {
			data = append(data, f.paymentJSON(p))
		}
	}

	return list("payments", data), nil
}

func (f *Fake) cancelPayment(r *http.Request, _ map[string]any) (any, *apiError) {
	p, ok := f.payments[r.PathValue("id")]
	if !ok {
		return nil, notFound("payment", r.PathValue("id"))
	}
	f.expire(p)
	if p.Status != "open" || !f.CancelableOpen {
		return nil, unprocessable("The payment cannot be canceled.", "")
	}
	p.Status = "canceled"
	f.call(p.WebhookURL, p.ID)

	return f.paymentJSON(p), nil
}

func (f *Fake) createRefund(r *http.Request, body map[string]any) (any, *apiError) {
	p, ok := f.payments[r.PathValue("id")]
	if !ok {
		return nil, notFound("payment", r.PathValue("id"))
	}
	amount, apiErr := money(body, "amount")
	if apiErr != nil {
		return nil, apiErr
	}
	if p.Status != "paid" {
		return nil, unprocessable("The payment isn't paid and can't be refunded.", "")
	}
	if amount.Cents > p.Amount.Cents-p.Refunded || amount.Cents <= 0 {
		return nil, unprocessable("The amount is higher than the amount that is left to refund.", "amount")
	}
	p.Refunded += amount.Cents
	refund := Refund{ID: f.id("re"), Payment: p.ID, Amount: amount, Description: str(body, "description")}
	f.refunds = append(f.refunds, refund)
	f.call(p.WebhookURL, p.ID)

	return map[string]any{"resource": "refund", "id": refund.ID, "paymentId": p.ID, "amount": amountJSON(amount),
		"status": "refunded", "description": refund.Description, "createdAt": f.now().Format(time.RFC3339)}, nil
}

// Mandates.

func (f *Fake) listMandates(r *http.Request, _ map[string]any) (any, *apiError) {
	c := r.PathValue("id")
	if _, ok := f.customers[c]; !ok {
		return nil, notFound("customer", c)
	}
	data := []any{}
	for _, id := range sortedKeys(f.mandates) {
		if m := f.mandates[id]; m.Customer == c {
			details := map[string]any{}
			switch m.Method {
			case "creditcard":
				details["cardNumber"], details["cardLabel"] = m.Card, m.Label
			case "directdebit":
				details["consumerAccount"], details["consumerName"] = m.Account, "Test Person"
			}
			data = append(data, map[string]any{"resource": "mandate", "id": m.ID, "mode": "test", "status": m.Status,
				"method": m.Method, "details": details, "createdAt": m.Created.Format(time.RFC3339)})
		}
	}

	return list("mandates", data), nil
}

// Subscriptions.

func (f *Fake) validMandate(c, id string) (*mandate, bool) {
	for _, mid := range sortedKeys(f.mandates) {
		m := f.mandates[mid]
		if m.Customer == c && m.Status == "valid" && (id == "" || m.ID == id) {
			return m, true
		}
	}

	return nil, false
}

func (f *Fake) createSubscription(r *http.Request, body map[string]any) (any, *apiError) {
	c := r.PathValue("id")
	if _, ok := f.customers[c]; !ok {
		return nil, notFound("customer", c)
	}
	amount, apiErr := money(body, "amount")
	if apiErr != nil {
		return nil, apiErr
	}
	interval := str(body, "interval")
	if interval != "1 month" && interval != "12 months" && interval != "1 day" {
		return nil, unprocessable("The interval is invalid.", "interval")
	}
	description := str(body, "description")
	if description == "" {
		return nil, unprocessable("The description is required.", "description")
	}
	for _, s := range f.subscriptions {
		if s.Customer == c && s.Status == "active" && s.Description == description {
			return nil, unprocessable("The description of a subscription must be unique among the customer's active subscriptions.", "description")
		}
	}
	m, ok := f.validMandate(c, str(body, "mandateId"))
	if !ok {
		return nil, unprocessable("The customer has no valid mandate.", "mandateId")
	}
	start := f.now().Truncate(24 * time.Hour)
	if v := str(body, "startDate"); v != "" {
		t, err := time.Parse(time.DateOnly, v)
		if err != nil {
			return nil, unprocessable("The start date is invalid.", "startDate")
		}
		start = t
	}
	s := &subscription{ID: f.id("sub"), Customer: c, Status: "active", Amount: amount, Interval: interval, Mandate: m.ID,
		Start: start, NextPayment: start, Description: description, WebhookURL: str(body, "webhookUrl"),
		Metadata: rawJSON(body["metadata"]), Created: f.now()}
	f.subscriptions[s.ID] = s

	return f.subscriptionJSON(s), nil
}

func (f *Fake) subscriptionJSON(s *subscription) map[string]any {
	out := map[string]any{"resource": "subscription", "id": s.ID, "mode": "test", "customerId": s.Customer,
		"status": s.Status, "amount": amountJSON(s.Amount), "interval": s.Interval, "mandateId": s.Mandate,
		"startDate": s.Start.Format(time.DateOnly), "description": s.Description, "webhookUrl": s.WebhookURL,
		"metadata": s.Metadata, "createdAt": s.Created.Format(time.RFC3339)}
	if s.Status == "active" || s.Status == "pending" {
		out["nextPaymentDate"] = s.NextPayment.Format(time.DateOnly)
	}
	if !s.Canceled.IsZero() {
		out["canceledAt"] = s.Canceled.Format(time.RFC3339)
	}

	return out
}

func (f *Fake) subscriptionOf(r *http.Request) (*subscription, *apiError) {
	s, ok := f.subscriptions[r.PathValue("sub")]
	if !ok || s.Customer != r.PathValue("id") {
		return nil, notFound("subscription", r.PathValue("sub"))
	}

	return s, nil
}

func (f *Fake) listSubscriptions(r *http.Request, _ map[string]any) (any, *apiError) {
	c := r.PathValue("id")
	if _, ok := f.customers[c]; !ok {
		return nil, notFound("customer", c)
	}
	ids := sortedKeys(f.subscriptions)
	slices.Reverse(ids)
	data := []any{}
	for _, id := range ids {
		if s := f.subscriptions[id]; s.Customer == c {
			data = append(data, f.subscriptionJSON(s))
		}
	}

	return list("subscriptions", data), nil
}

func (f *Fake) getSubscription(r *http.Request, _ map[string]any) (any, *apiError) {
	s, apiErr := f.subscriptionOf(r)
	if apiErr != nil {
		return nil, apiErr
	}

	return f.subscriptionJSON(s), nil
}

func (f *Fake) updateSubscription(r *http.Request, body map[string]any) (any, *apiError) {
	s, apiErr := f.subscriptionOf(r)
	if apiErr != nil {
		return nil, apiErr
	}
	if s.Status == "canceled" || s.Status == "completed" {
		return nil, unprocessable("Canceled subscriptions cannot be updated.", "")
	}
	if id := str(body, "mandateId"); id != "" {
		m, ok := f.validMandate(s.Customer, id)
		if !ok {
			return nil, unprocessable("The mandate is not valid.", "mandateId")
		}
		s.Mandate = m.ID
		if s.Status == "suspended" {
			s.Status = "active"
		}
	}

	return f.subscriptionJSON(s), nil
}

func (f *Fake) cancelSubscription(r *http.Request, _ map[string]any) (any, *apiError) {
	s, apiErr := f.subscriptionOf(r)
	if apiErr != nil {
		return nil, apiErr
	}
	if s.Status == "canceled" {
		return nil, unprocessable("The subscription has been canceled already.", "")
	}
	s.Status, s.Canceled = "canceled", f.now()

	return f.subscriptionJSON(s), nil
}

// Webhooks.

func (f *Fake) call(url, id string) {
	if url != "" {
		f.outbox = append(f.outbox, Call{URL: url, ID: id})
	}
}

// Flush posts the webhook calls made since the last Flush, in order, and
// returns them. The app must answer 200.
func (f *Fake) Flush() ([]Call, error) {
	f.mu.Lock()
	calls := f.outbox
	f.outbox = nil
	f.mu.Unlock()
	for _, c := range calls {
		res, err := http.PostForm(c.URL, url.Values{"id": {c.ID}})
		if err != nil {
			return calls, fmt.Errorf("calling the webhook for %s: %w", c.ID, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return calls, fmt.Errorf("calling the webhook for %s: the app answered %s", c.ID, res.Status)
		}
	}

	return calls, nil
}

// Pending returns the webhook calls not flushed yet, without posting them.
func (f *Fake) Pending() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.outbox
	f.outbox = nil

	return calls
}

// How the pretend checkout pays.
type How struct {
	// Method is creditcard (default) or directdebit (as iDEAL and others
	// give a SEPA mandate).
	Method string
	// Country is the card's country, or the bank account's (default DE).
	Country string
	// BillingCountry is the billing address's country, if any.
	BillingCountry string
}

// Pay pays an open payment as the person would on the checkout page: paid,
// with a valid mandate for a first payment, and the webhook call.
func (f *Fake) Pay(paymentID string, how How) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[paymentID]
	if !ok {
		return fmt.Errorf("no payment %s", paymentID)
	}
	f.expire(p)
	if p.Status != "open" {
		return fmt.Errorf("payment %s is %s", paymentID, p.Status)
	}
	method := how.Method
	if method == "" {
		method = "creditcard"
	}
	country := how.Country
	if country == "" {
		country = "DE"
	}
	p.Status, p.Paid, p.Method, p.BillingCountry = "paid", f.now(), method, how.BillingCountry
	m := &mandate{ID: f.id("mdt"), Customer: p.Customer, Status: "valid", Method: method, Created: f.now()}
	switch method {
	case "directdebit":
		p.Account = country + "55TEST0" + fmt.Sprintf("%09d", f.next)
		m.Account = p.Account
	default:
		p.CardCountry = country
		m.Card, m.Label = "4242", "Visa"
	}
	if p.SequenceType == "first" {
		f.mandates[m.ID] = m
		p.Mandate = m.ID
	}
	f.call(p.WebhookURL, p.ID)

	return nil
}

// Fail makes an open payment fail (failed, expired or canceled), as the
// person or the bank would, with the webhook call.
func (f *Fake) Fail(paymentID, status string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[paymentID]
	if !ok || p.Status != "open" {
		return fmt.Errorf("payment %s isn't open", paymentID)
	}
	p.Status = status
	if status == "failed" {
		p.Failed = f.now()
	}
	f.call(p.WebhookURL, p.ID)

	return nil
}

// Chargeback reverses a paid payment in full, as a bank does for a SEPA
// return or a card dispute, with the webhook call.
func (f *Fake) Chargeback(paymentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[paymentID]
	if !ok || p.Status != "paid" {
		return fmt.Errorf("payment %s isn't paid", paymentID)
	}
	p.ChargedBack = p.Amount.Cents
	f.call(p.WebhookURL, p.ID)

	return nil
}

// Renew makes the subscription's next payment, as Mollie does on its next
// payment date: paid (paid true) or failed. It returns the payment's id.
func (f *Fake) Renew(subscriptionID string, paid bool) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.subscriptions[subscriptionID]
	if !ok || s.Status != "active" {
		return "", fmt.Errorf("subscription %s isn't active", subscriptionID)
	}
	m := f.mandates[s.Mandate]
	created := s.NextPayment
	if now := f.now(); now.After(created) || f.RenewEarly {
		created = now
	}
	p := &payment{ID: f.id("tr"), Customer: s.Customer, Subscription: s.ID, Mandate: s.Mandate, SequenceType: "recurring",
		Amount: s.Amount, Description: s.Description, WebhookURL: s.WebhookURL, Metadata: s.Metadata, Created: created}
	if m != nil {
		p.Method = m.Method
		if m.Method == "directdebit" {
			p.Account = m.Account
		} else {
			p.CardCountry = "DE"
		}
	}
	if paid {
		p.Status, p.Paid = "paid", created
	} else {
		p.Status, p.Failed = "failed", created
	}
	f.payments[p.ID] = p
	if s.Interval == "12 months" {
		s.NextPayment = s.NextPayment.AddDate(1, 0, 0)
	} else {
		s.NextPayment = s.NextPayment.AddDate(0, 1, 0)
	}
	f.call(p.WebhookURL, p.ID)

	return p.ID, nil
}

// Suspend suspends a subscription (Mollie does after failures on a
// mandate).
func (f *Fake) Suspend(subscriptionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.subscriptions[subscriptionID]
	if !ok {
		return fmt.Errorf("no subscription %s", subscriptionID)
	}
	s.Status = "suspended"

	return nil
}

// Pages.

var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Mollie fake</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:36rem;margin:3rem auto;padding:0 1rem}
.warn{border:2px solid;padding:.75rem 1rem}button{font:inherit;padding:.5rem 1rem;margin:.25rem 0}</style></head>
<body><p class="warn">Mollie fake for local testing. Nothing is charged; no card or account is asked for.</p>
<h1>{{.Title}}</h1>{{range .Lines}}<p>{{.}}</p>{{end}}
{{range .Actions}}<form method="post"><input type="hidden" name="action" value="{{.Value}}"><button>{{.Label}}</button></form>{{end}}
{{if .Back}}<p><a href="{{.Back}}">Back to the app</a></p>{{end}}</body></html>`))

type action struct{ Value, Label string }

type pageData struct {
	Title   string
	Lines   []string
	Actions []action
	Back    string
}

func (f *Fake) checkoutPage(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	p, ok := f.payments[r.PathValue("id")]
	var data pageData
	if ok {
		f.expire(p)
		data = pageData{Title: "Pay (fake)", Back: p.RedirectURL,
			Lines: []string{p.Description, fmt.Sprintf("%s, the amount the app asked for. This is a local fake: nothing is charged. Status: %s.", p.Amount, p.Status)}}
		if p.Status == "open" {
			data.Actions = []action{{"card", "Pay by card (Visa, Germany)"}, {"card-at", "Pay by card (Visa, Austria)"},
				{"sepa", "Pay with iDEAL (SEPA mandate, Netherlands)"}, {"failed", "Fail the payment"}, {"canceled", "Cancel"}}
		}
	}
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = page.Execute(w, data)
}

func (f *Fake) checkoutAction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	_ = r.ParseForm()
	var err error
	switch r.Form.Get("action") {
	case "card":
		err = f.Pay(id, How{Method: "creditcard", Country: "DE"})
	case "card-at":
		err = f.Pay(id, How{Method: "creditcard", Country: "AT"})
	case "sepa":
		err = f.Pay(id, How{Method: "directdebit", Country: "NL"})
	case "failed", "canceled":
		err = f.Fail(id, r.Form.Get("action"))
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := f.Flush(); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	f.mu.Lock()
	redirect := f.payments[id].RedirectURL
	f.mu.Unlock()
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// The pretend dashboard: the customer's subscriptions, with what the test
// clock would do to them.
func (f *Fake) dashboardPage(w http.ResponseWriter, r *http.Request) {
	c := r.PathValue("id")
	f.mu.Lock()
	lines := []string{}
	for _, id := range sortedKeys(f.subscriptions) {
		if s := f.subscriptions[id]; s.Customer == c {
			lines = append(lines, fmt.Sprintf("%s: %s, %s every %s, next payment %s", s.ID, s.Status, s.Amount, s.Interval,
				s.NextPayment.Format(time.DateOnly)))
		}
	}
	for _, id := range sortedKeys(f.payments) {
		if p := f.payments[id]; p.Customer == c {
			lines = append(lines, fmt.Sprintf("%s: %s %s (%s)", p.ID, p.Status, p.Amount, p.SequenceType))
		}
	}
	f.mu.Unlock()
	_ = page.Execute(w, pageData{Title: "Customer " + c + " (fake dashboard)", Lines: lines,
		Actions: []action{{"renew", "Charge the next payment now: paid"}, {"fail", "Charge the next payment now: failed"}, {"chargeback", "Charge back the last paid payment"}}})
}

func (f *Fake) dashboardAction(w http.ResponseWriter, r *http.Request) {
	c := r.PathValue("id")
	_ = r.ParseForm()
	var err error
	switch r.Form.Get("action") {
	case "renew", "fail":
		for _, id := range f.LiveSubscriptions(c) {
			if _, err = f.Renew(id, r.Form.Get("action") == "renew"); err != nil {
				break
			}
		}
	case "chargeback":
		ids := f.Payments(c)
		for i := len(ids) - 1; i >= 0; i-- {
			if f.PaymentStatus(ids[i]) == "paid" {
				err = f.Chargeback(ids[i])
				break
			}
		}
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := f.Flush(); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, r.URL.String(), http.StatusSeeOther)
}
