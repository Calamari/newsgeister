// Package stripefake is a stand-in for the parts of the Stripe API the app
// uses, for tests and for trying billing locally without Stripe keys
// (cmd/stripefake). It keeps customers, Checkout sessions and subscriptions
// in memory, serves a pretend Checkout page, and sends signed webhook
// events the way Stripe does. No money moves and nothing leaves the
// machine; the app refuses to talk to it in production (STRIPE_API_BASE).
package stripefake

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

// Price is a price the fake offers.
type Price struct {
	ID          string
	Amount      int64
	Currency    string
	Interval    string // month or year
	TaxBehavior string
	// LookupKey finds the price by its lookup key, as STRIPE_PRICE_MONTHLY
	// may name it.
	LookupKey string
}

// Fake is the fake Stripe account. Its handler serves the API under /v1/
// and the pretend Checkout and portal pages.
type Fake struct {
	// Base is the address the fake is reachable at, for the URLs of its
	// pages (set by the caller once the server listens).
	Base string
	// WebhookURL receives the events, signed with WebhookSecret, when set.
	// Without it, events are only returned to the caller.
	WebhookURL    string
	WebhookSecret string
	// Now is the fake's clock; time.Now when nil.
	Now func() time.Time

	mu            sync.Mutex
	next          int
	prices        map[string]Price
	customers     map[string]customer
	sessions      map[string]*session
	subscriptions map[string]*subscription
	invoices      []*invoice
	refunds       []Refund
	// idempotent holds the answers to POST requests by their
	// Idempotency-Key, which Stripe replays for a repeat.
	idempotent map[string]stored
	// Requests counts the API requests by "METHOD /path".
	requests map[string]int
	// CheckoutParams are the form values of every Checkout session made.
	checkoutParams []url.Values
	// fail makes the next API requests answer with Stripe's 500 error.
	fail int
	// outbox holds the events made since the last Flush.
	outbox []Event
	// AutoFlush delivers the events an API request made (the app cancelling
	// a subscription, say) right after answering it, as Stripe does.
	AutoFlush bool
}

type customer struct {
	ID       string
	Email    string
	Metadata map[string]string
}

type session struct {
	ID                string
	Customer          string
	ClientReferenceID string
	Price             string
	SuccessURL        string
	CancelURL         string
	Completed         bool
	Expired           bool
	ExpiresAt         time.Time
	Subscription      string
}

type invoice struct {
	ID            string
	Subscription  string
	Customer      string
	Amount        int64
	Currency      string
	PaymentIntent string
	Refunded      bool
}

// Refund is a refund the fake made.
type Refund struct {
	ID            string
	PaymentIntent string
	Invoice       string
	Subscription  string
	Amount        int64
	Currency      string
	Reason        string
}

type stored struct {
	request string
	status  int
	body    []byte
}

type subscription struct {
	ID                string
	Customer          string
	Price             string
	Status            string
	PeriodEnd         time.Time
	CancelAtPeriodEnd bool
	CancelAt          time.Time
	Created           time.Time
}

// New returns a fake account that sells the prices.
func New(prices ...Price) *Fake {
	f := &Fake{
		prices:        map[string]Price{},
		customers:     map[string]customer{},
		sessions:      map[string]*session{},
		subscriptions: map[string]*subscription{},
		requests:      map[string]int{},
		idempotent:    map[string]stored{},
	}
	for _, p := range prices {
		f.prices[p.ID] = p
	}

	return f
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

// Requests returns how often "METHOD /path" was asked (paths with their
// ids, e.g. "GET /v1/prices/price_month").
func (f *Fake) Requests(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.requests[key]
}

// CheckoutParams returns the form values of the Checkout sessions made.
func (f *Fake) CheckoutParams() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]url.Values(nil), f.checkoutParams...)
}

// FailNext makes the next n API requests fail as Stripe's 500 does.
func (f *Fake) FailNext(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = n
}

// Customers returns the ids of the customers made.
func (f *Fake) Customers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []string{}
	for id := range f.customers {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	return ids
}

// CustomerEmail returns the email the customer has.
func (f *Fake) CustomerEmail(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.customers[id].Email
}

// Refunds returns the refunds made.
func (f *Fake) Refunds() []Refund {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]Refund(nil), f.refunds...)
}

// OpenSessions returns the ids of the customer's Checkout sessions that
// still take a payment.
func (f *Fake) OpenSessions(customerID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []string{}
	for id, s := range f.sessions {
		if s.Customer == customerID && f.open(s) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	return ids
}

// AddPrice adds a price. One with a lookup key takes the key over from the
// price that had it, as transfer_lookup_key does.
func (f *Fake) AddPrice(p Price) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p.LookupKey != "" {
		for id, other := range f.prices {
			if other.LookupKey == p.LookupKey {
				other.LookupKey = ""
				f.prices[id] = other
			}
		}
	}
	f.prices[p.ID] = p
}

// Handler serves the fake's API and pages.
func (f *Fake) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/prices", f.api(f.listPrices))
	mux.HandleFunc("GET /v1/prices/{id}", f.api(f.getPrice))
	mux.HandleFunc("POST /v1/customers", f.api(f.createCustomer))
	mux.HandleFunc("POST /v1/customers/{id}", f.api(f.updateCustomer))
	mux.HandleFunc("GET /v1/checkout/sessions", f.api(f.listSessions))
	mux.HandleFunc("POST /v1/checkout/sessions", f.api(f.createSession))
	mux.HandleFunc("GET /v1/checkout/sessions/{id}", f.api(f.getSession))
	mux.HandleFunc("POST /v1/checkout/sessions/{id}/expire", f.api(f.expireSession))
	mux.HandleFunc("POST /v1/billing_portal/sessions", f.api(f.createPortal))
	mux.HandleFunc("GET /v1/subscriptions", f.api(f.listSubscriptions))
	mux.HandleFunc("GET /v1/subscriptions/{id}", f.api(f.getSubscription))
	mux.HandleFunc("POST /v1/subscriptions/{id}", f.api(f.updateSubscription))
	mux.HandleFunc("DELETE /v1/subscriptions/{id}", f.api(f.cancelSubscription))
	mux.HandleFunc("GET /v1/invoices", f.api(f.listInvoices))
	mux.HandleFunc("GET /v1/invoice_payments", f.api(f.listInvoicePayments))
	mux.HandleFunc("POST /v1/refunds", f.api(f.createRefund))
	mux.HandleFunc("GET /checkout/{id}", f.checkoutPage)
	mux.HandleFunc("POST /checkout/{id}", f.payPage)
	mux.HandleFunc("GET /portal/{customer}", f.portalPage)
	mux.HandleFunc("POST /portal/{customer}", f.portalAction)

	return mux
}

type apiError struct {
	status  int
	kind    string
	message string
	code    string
}

func (f *Fake) api(handle func(r *http.Request) (any, *apiError)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer sk_test_") {
			writeError(w, &apiError{status: http.StatusUnauthorized, kind: "invalid_request_error", message: "Invalid API Key provided."})
			return
		}
		_ = r.ParseForm()
		f.mu.Lock()
		f.requests[r.Method+" "+r.URL.Path]++
		failing := f.fail > 0
		if failing {
			f.fail--
		}
		key := ""
		if r.Method == http.MethodPost {
			key = r.Header.Get("Idempotency-Key")
		}
		request := r.URL.Path + "?" + r.PostForm.Encode()
		if earlier, ok := f.idempotent[key]; ok && key != "" && !failing {
			f.mu.Unlock()
			if earlier.request != request {
				writeError(w, &apiError{status: http.StatusBadRequest, kind: "idempotency_error",
					message: "Keys for idempotent requests can only be used with the same parameters they were first used with."})
				return
			}
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(earlier.status)
			_, _ = w.Write(earlier.body)
			return
		}
		var body any
		var apiErr *apiError
		if failing {
			apiErr = &apiError{status: http.StatusInternalServerError, kind: "api_error", message: "Something went wrong on Stripe's end (fake)."}
		} else {
			body, apiErr = handle(r)
		}
		status, encoded := http.StatusOK, []byte(nil)
		if apiErr != nil {
			status, encoded = apiErr.status, apiErr.encode()
		} else {
			encoded, _ = json.Marshal(body)
		}
		if key != "" && !failing {
			f.idempotent[key] = stored{request: request, status: status, body: encoded}
		}
		flush := f.AutoFlush && len(f.outbox) > 0
		f.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write(encoded)
		if flush {
			go func() {
				time.Sleep(200 * time.Millisecond)
				if _, err := f.Flush(); err != nil {
					fmt.Println("stripefake:", err)
				}
			}()
		}
	}
}

func (e *apiError) encode() []byte {
	body := map[string]any{"type": e.kind, "message": e.message}
	if e.code != "" {
		body["code"] = e.code
	}
	encoded, _ := json.Marshal(map[string]any{"error": body})

	return encoded
}

func writeError(w http.ResponseWriter, e *apiError) {
	w.WriteHeader(e.status)
	_, _ = w.Write(e.encode())
}

func notFound(kind, id string) *apiError {
	return &apiError{status: http.StatusNotFound, kind: "invalid_request_error", message: fmt.Sprintf("No such %s: '%s'", kind, id), code: "resource_missing"}
}

func invalid(message string) *apiError {
	return &apiError{status: http.StatusBadRequest, kind: "invalid_request_error", message: message}
}

func list(path string, data []any) map[string]any {
	return map[string]any{"object": "list", "url": path, "has_more": false, "data": data}
}

// formList returns the values of a list parameter as stripe-go sends it
// (name[0], name[1], …).
func formList(form url.Values, name string) []string {
	values := []string{}
	for i := 0; ; i++ {
		v, ok := form[fmt.Sprintf("%s[%d]", name, i)]
		if !ok {
			return append(values, form[name]...)
		}
		values = append(values, v...)
	}
}

func (f *Fake) getPrice(r *http.Request) (any, *apiError) {
	p, ok := f.prices[r.PathValue("id")]
	if !ok {
		return nil, notFound("price", r.PathValue("id"))
	}

	return priceJSON(p), nil
}

func (f *Fake) listPrices(r *http.Request) (any, *apiError) {
	keys := formList(r.Form, "lookup_keys")
	data := []any{}
	ids := []string{}
	for id := range f.prices {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := f.prices[id]
		if len(keys) > 0 && (p.LookupKey == "" || !slices.Contains(keys, p.LookupKey)) {
			continue
		}
		data = append(data, priceJSON(p))
	}

	return list("/v1/prices", data), nil
}

func priceJSON(p Price) map[string]any {
	var lookupKey any
	if p.LookupKey != "" {
		lookupKey = p.LookupKey
	}

	return map[string]any{
		"id": p.ID, "object": "price", "active": true, "currency": p.Currency, "unit_amount": p.Amount, "lookup_key": lookupKey,
		"type": "recurring", "tax_behavior": p.TaxBehavior,
		"recurring": map[string]any{"interval": p.Interval, "interval_count": 1},
	}
}

func (f *Fake) createCustomer(r *http.Request) (any, *apiError) {
	c := customer{ID: f.id("cus"), Email: r.Form.Get("email"), Metadata: map[string]string{}}
	for key, values := range r.Form {
		if name, ok := strings.CutPrefix(key, "metadata["); ok {
			c.Metadata[strings.TrimSuffix(name, "]")] = values[0]
		}
	}
	f.customers[c.ID] = c

	return map[string]any{"id": c.ID, "object": "customer", "email": c.Email, "metadata": c.Metadata}, nil
}

func (f *Fake) updateCustomer(r *http.Request) (any, *apiError) {
	c, ok := f.customers[r.PathValue("id")]
	if !ok {
		return nil, notFound("customer", r.PathValue("id"))
	}
	if v, ok := r.Form["email"]; ok {
		c.Email = v[0]
	}
	f.customers[c.ID] = c

	return map[string]any{"id": c.ID, "object": "customer", "email": c.Email, "metadata": c.Metadata}, nil
}

// open reports whether a session still takes a payment; one past its
// expiry expires now.
func (f *Fake) open(s *session) bool {
	if !s.Completed && !s.Expired && !s.ExpiresAt.IsZero() && !f.now().Before(s.ExpiresAt) {
		s.Expired = true
	}

	return !s.Completed && !s.Expired
}

func (f *Fake) sessionJSON(s *session) map[string]any {
	status := "open"
	switch {
	case s.Completed:
		status = "complete"
	case !f.open(s):
		status = "expired"
	}
	var sub any
	if s.Subscription != "" {
		sub = s.Subscription
	}

	return map[string]any{"id": s.ID, "object": "checkout.session", "url": f.Base + "/checkout/" + s.ID,
		"customer": s.Customer, "client_reference_id": s.ClientReferenceID, "mode": "subscription",
		"status": status, "expires_at": s.ExpiresAt.Unix(), "subscription": sub}
}

func (f *Fake) listSessions(r *http.Request) (any, *apiError) {
	ids := []string{}
	for id, s := range f.sessions {
		if c := r.Form.Get("customer"); c != "" && s.Customer != c {
			continue
		}
		ids = append(ids, id)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	data := []any{}
	for _, id := range ids {
		session := f.sessionJSON(f.sessions[id])
		if status := r.Form.Get("status"); status != "" && session["status"] != status {
			continue
		}
		data = append(data, session)
	}

	return list("/v1/checkout/sessions", data), nil
}

func (f *Fake) getSession(r *http.Request) (any, *apiError) {
	s, ok := f.sessions[r.PathValue("id")]
	if !ok {
		return nil, notFound("checkout.session", r.PathValue("id"))
	}

	return f.sessionJSON(s), nil
}

func (f *Fake) expireSession(r *http.Request) (any, *apiError) {
	s, ok := f.sessions[r.PathValue("id")]
	if !ok {
		return nil, notFound("checkout.session", r.PathValue("id"))
	}
	if !f.open(s) {
		return nil, invalid(`Only Checkout Sessions with a status in ["open"] can be expired.`)
	}
	s.Expired = true

	return f.sessionJSON(s), nil
}

func (f *Fake) createSession(r *http.Request) (any, *apiError) {
	form := r.Form
	if form.Get("mode") != "subscription" {
		return nil, invalid("mode must be subscription (fake)")
	}
	if _, ok := f.customers[form.Get("customer")]; !ok {
		return nil, notFound("customer", form.Get("customer"))
	}
	if _, ok := f.prices[form.Get("line_items[0][price]")]; !ok {
		return nil, notFound("price", form.Get("line_items[0][price]"))
	}
	// Stripe takes expires_at from 30 minutes to 24 hours after it makes
	// the session; without one, a session lasts 24 hours.
	expires := f.now().Add(24 * time.Hour)
	if v := form.Get("expires_at"); v != "" {
		seconds, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, invalid("Invalid integer: " + v)
		}
		expires = time.Unix(seconds, 0).UTC()
		if in := expires.Sub(f.now()); in < 30*time.Minute || in > 24*time.Hour {
			return nil, invalid("The `expires_at` timestamp must be between 30 minutes and 24 hours from Checkout Session creation.")
		}
	}
	s := &session{
		ID: f.id("cs_test"), Customer: form.Get("customer"), ClientReferenceID: form.Get("client_reference_id"),
		Price: form.Get("line_items[0][price]"), SuccessURL: form.Get("success_url"), CancelURL: form.Get("cancel_url"),
		ExpiresAt: expires,
	}
	f.sessions[s.ID] = s
	f.checkoutParams = append(f.checkoutParams, form)

	return f.sessionJSON(s), nil
}

func (f *Fake) createPortal(r *http.Request) (any, *apiError) {
	c := r.Form.Get("customer")
	if _, ok := f.customers[c]; !ok {
		return nil, notFound("customer", c)
	}

	return map[string]any{"id": f.id("bps"), "object": "billing_portal.session", "customer": c,
		"url": f.Base + "/portal/" + c + "?return=" + url.QueryEscape(r.Form.Get("return_url"))}, nil
}

func (f *Fake) listSubscriptions(r *http.Request) (any, *apiError) {
	c := r.Form.Get("customer")
	if _, ok := f.customers[c]; !ok {
		return nil, notFound("customer", c)
	}
	data := []any{}
	subs := []*subscription{}
	for _, s := range f.subscriptions {
		if s.Customer == c {
			subs = append(subs, s)
		}
	}
	sort.Slice(subs, func(i, j int) bool { return subs[i].ID > subs[j].ID })
	for _, s := range subs {
		data = append(data, f.subscriptionJSON(s))
	}

	return list("/v1/subscriptions", data), nil
}

func (f *Fake) getSubscription(r *http.Request) (any, *apiError) {
	s, ok := f.subscriptions[r.PathValue("id")]
	if !ok {
		return nil, notFound("subscription", r.PathValue("id"))
	}

	return f.subscriptionJSON(s), nil
}

func (f *Fake) updateSubscription(r *http.Request) (any, *apiError) {
	s, ok := f.subscriptions[r.PathValue("id")]
	if !ok {
		return nil, notFound("subscription", r.PathValue("id"))
	}
	if s.Status == "canceled" {
		return nil, invalid("A canceled subscription can only update its cancellation_details and metadata.")
	}
	// Stripe takes one of the two per request.
	periodEnd, hasPeriodEnd := r.Form["cancel_at_period_end"]
	cancelAt, hasCancelAt := r.Form["cancel_at"]
	if hasPeriodEnd && hasCancelAt {
		return nil, invalid("You may only specify one of these parameters: cancel_at, cancel_at_period_end.")
	}
	switch {
	case hasPeriodEnd:
		s.CancelAtPeriodEnd = periodEnd[0] == "true"
		s.CancelAt = time.Time{}
	case hasCancelAt && cancelAt[0] == "":
		s.CancelAt = time.Time{}
	case hasCancelAt:
		seconds, err := strconv.ParseInt(cancelAt[0], 10, 64)
		if err != nil {
			return nil, invalid("Invalid timestamp: " + cancelAt[0])
		}
		s.CancelAt, s.CancelAtPeriodEnd = time.Unix(seconds, 0).UTC(), false
	}
	f.emit("customer.subscription.updated", f.subscriptionJSON(s))

	return f.subscriptionJSON(s), nil
}

func (f *Fake) cancelSubscription(r *http.Request) (any, *apiError) {
	s, ok := f.subscriptions[r.PathValue("id")]
	if !ok {
		return nil, notFound("subscription", r.PathValue("id"))
	}
	if s.Status == "canceled" {
		return nil, invalid("This subscription has already been canceled.")
	}
	s.Status = "canceled"
	f.emit("customer.subscription.deleted", f.subscriptionJSON(s))

	return f.subscriptionJSON(s), nil
}

func (f *Fake) listInvoices(r *http.Request) (any, *apiError) {
	data := []any{}
	for i := len(f.invoices) - 1; i >= 0; i-- {
		in := f.invoices[i]
		if sub := r.Form.Get("subscription"); sub != "" && in.Subscription != sub {
			continue
		}
		if status := r.Form.Get("status"); status != "" && status != "paid" {
			continue
		}
		data = append(data, f.invoiceJSON(in, "paid"))
	}

	return list("/v1/invoices", data), nil
}

func (f *Fake) listInvoicePayments(r *http.Request) (any, *apiError) {
	data := []any{}
	for _, in := range f.invoices {
		if in.ID != r.Form.Get("invoice") {
			continue
		}
		data = append(data, map[string]any{"id": "inpay_" + in.ID, "object": "invoice_payment", "invoice": in.ID,
			"amount_paid": in.Amount, "currency": in.Currency, "status": "paid", "is_default": true,
			"payment": map[string]any{"type": "payment_intent", "payment_intent": in.PaymentIntent}})
	}

	return list("/v1/invoice_payments", data), nil
}

func (f *Fake) createRefund(r *http.Request) (any, *apiError) {
	pi := r.Form.Get("payment_intent")
	for _, in := range f.invoices {
		if in.PaymentIntent != pi || pi == "" {
			continue
		}
		if in.Refunded {
			return nil, &apiError{status: http.StatusBadRequest, kind: "invalid_request_error", code: "charge_already_refunded",
				message: fmt.Sprintf("Charge for %s has already been refunded.", pi)}
		}
		in.Refunded = true
		refund := Refund{ID: f.id("re"), PaymentIntent: pi, Invoice: in.ID, Subscription: in.Subscription,
			Amount: in.Amount, Currency: in.Currency, Reason: r.Form.Get("reason")}
		f.refunds = append(f.refunds, refund)

		return map[string]any{"id": refund.ID, "object": "refund", "amount": refund.Amount, "currency": refund.Currency,
			"payment_intent": pi, "reason": refund.Reason, "status": "succeeded"}, nil
	}

	return nil, notFound("payment_intent", pi)
}

func (f *Fake) subscriptionJSON(s *subscription) map[string]any {
	p := f.prices[s.Price]
	var cancelAt any
	switch {
	case !s.CancelAt.IsZero():
		cancelAt = s.CancelAt.Unix()
	case s.CancelAtPeriodEnd:
		cancelAt = s.PeriodEnd.Unix()
	}

	return map[string]any{
		"id": s.ID, "object": "subscription", "customer": s.Customer, "status": s.Status,
		"cancel_at_period_end": s.CancelAtPeriodEnd, "cancel_at": cancelAt, "created": s.Created.Unix(),
		"items": map[string]any{"object": "list", "has_more": false, "data": []any{map[string]any{
			"id": "si_" + s.ID, "object": "subscription_item",
			"current_period_start": s.PeriodEnd.AddDate(0, -1, 0).Unix(), "current_period_end": s.PeriodEnd.Unix(),
			"price": priceJSON(p),
		}}},
	}
}

// Event is an event the fake sent (or would have sent).
type Event struct {
	ID      string
	Type    string
	Payload []byte
}

func (f *Fake) emit(kind string, object map[string]any) Event {
	id := f.id("evt")
	payload, _ := json.Marshal(map[string]any{
		"id": id, "object": "event", "type": kind, "api_version": "2026-11-18.endive",
		"created": f.now().Unix(), "livemode": false, "data": map[string]any{"object": object},
	})
	e := Event{ID: id, Type: kind, Payload: payload}
	f.outbox = append(f.outbox, e)

	return e
}

// Sign returns the Stripe-Signature header of an event's payload, signed
// now with the webhook secret.
func (f *Fake) Sign(payload []byte) string {
	return billing.Sign(payload, f.WebhookSecret, time.Now())
}

// Flush returns the events made since the last Flush and, when WebhookURL
// is set, posts each one there, in order.
func (f *Fake) Flush() ([]Event, error) {
	f.mu.Lock()
	events := f.outbox
	f.outbox = nil
	target := f.WebhookURL
	f.mu.Unlock()
	if target == "" {
		return events, nil
	}
	for _, e := range events {
		req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(e.Payload))
		if err != nil {
			return events, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Stripe-Signature", f.Sign(e.Payload))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return events, fmt.Errorf("posting %s: %w", e.Type, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return events, fmt.Errorf("posting %s: the app answered %s", e.Type, res.Status)
		}
	}

	return events, nil
}

// Complete pays a Checkout session as if the person had paid: an active
// subscription with its first period, and the events Stripe sends
// (checkout.session.completed, customer.subscription.created,
// invoice.paid). It returns the subscription's id.
func (f *Fake) Complete(sessionID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[sessionID]
	if !ok {
		return "", fmt.Errorf("no checkout session %s", sessionID)
	}
	if s.Completed {
		return s.Subscription, nil
	}
	if !f.open(s) {
		return "", fmt.Errorf("checkout session %s has expired", sessionID)
	}
	now := f.now()
	sub := &subscription{ID: f.id("sub"), Customer: s.Customer, Price: s.Price, Status: "active", Created: now,
		PeriodEnd: f.periodEnd(s.Price, now)}
	f.subscriptions[sub.ID] = sub
	s.Completed, s.Subscription = true, sub.ID
	f.emit("checkout.session.completed", map[string]any{"id": s.ID, "object": "checkout.session", "mode": "subscription",
		"customer": s.Customer, "client_reference_id": s.ClientReferenceID, "subscription": sub.ID, "status": "complete"})
	f.emit("customer.subscription.created", f.subscriptionJSON(sub))
	f.emit("invoice.paid", f.invoiceJSON(f.charge(sub), "paid"))

	return sub.ID, nil
}

// LastSession returns the id of the newest Checkout session.
func (f *Fake) LastSession() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	last := ""
	for id := range f.sessions {
		if id > last {
			last = id
		}
	}

	return last
}

func (f *Fake) periodEnd(priceID string, from time.Time) time.Time {
	if f.prices[priceID].Interval == "year" {
		return from.AddDate(1, 0, 0)
	}

	return from.AddDate(0, 1, 0)
}

// charge makes the paid invoice of a subscription's period.
func (f *Fake) charge(s *subscription) *invoice {
	p := f.prices[s.Price]
	in := &invoice{ID: f.id("in"), Subscription: s.ID, Customer: s.Customer, Amount: p.Amount, Currency: p.Currency,
		PaymentIntent: f.id("pi")}
	f.invoices = append(f.invoices, in)

	return in
}

func (f *Fake) invoiceJSON(in *invoice, status string) map[string]any {
	return map[string]any{"id": in.ID, "object": "invoice", "customer": in.Customer, "status": status,
		"currency": in.Currency, "amount_paid": in.Amount,
		"parent": map[string]any{"type": "subscription_details", "subscription_details": map[string]any{"subscription": in.Subscription}}}
}

// FailPayment makes the subscription's renewal fail: past_due, while
// Stripe would retry, with invoice.payment_failed.
func (f *Fake) FailPayment(subscriptionID string) error {
	return f.change(subscriptionID, func(s *subscription) {
		s.Status = "past_due"
		p := f.prices[s.Price]
		f.emit("invoice.payment_failed", f.invoiceJSON(&invoice{ID: f.id("in"), Subscription: s.ID, Customer: s.Customer,
			Currency: p.Currency}, "open"))
		f.emit("customer.subscription.updated", f.subscriptionJSON(s))
	})
}

// GiveUp ends Stripe's retries of a past_due subscription the way the
// account's settings say: unpaid (cancel false) or canceled (cancel true).
func (f *Fake) GiveUp(subscriptionID string, cancel bool) error {
	return f.change(subscriptionID, func(s *subscription) {
		if cancel {
			s.Status = "canceled"
			f.emit("customer.subscription.deleted", f.subscriptionJSON(s))
			return
		}
		s.Status = "unpaid"
		f.emit("customer.subscription.updated", f.subscriptionJSON(s))
	})
}

// EndPeriod moves the subscription to the end of its period, as a test
// clock would: one set to cancel ends (customer.subscription.deleted);
// otherwise it renews (invoice.paid, customer.subscription.updated). The
// fake's clock isn't moved; only the subscription is.
func (f *Fake) EndPeriod(subscriptionID string) error {
	return f.change(subscriptionID, func(s *subscription) {
		if s.CancelAtPeriodEnd || !s.CancelAt.IsZero() {
			s.Status = "canceled"
			f.emit("customer.subscription.deleted", f.subscriptionJSON(s))
			return
		}
		s.PeriodEnd = f.periodEnd(s.Price, s.PeriodEnd)
		s.Status = "active"
		f.emit("invoice.paid", f.invoiceJSON(f.charge(s), "paid"))
		f.emit("customer.subscription.updated", f.subscriptionJSON(s))
	})
}

// CancelAtPeriodEnd sets the subscription to end at its period end, as the
// customer portal does.
func (f *Fake) CancelAtPeriodEnd(subscriptionID string) error {
	return f.change(subscriptionID, func(s *subscription) {
		s.CancelAtPeriodEnd = true
		f.emit("customer.subscription.updated", f.subscriptionJSON(s))
	})
}

// Pause pauses the subscription, as the dashboard does for a trial that
// ends without a payment method.
func (f *Fake) Pause(subscriptionID string) error {
	return f.change(subscriptionID, func(s *subscription) {
		s.Status = "paused"
		f.emit("customer.subscription.paused", f.subscriptionJSON(s))
	})
}

// Subscriptions returns the ids of the customer's subscriptions.
func (f *Fake) Subscriptions(customerID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []string{}
	for id, s := range f.subscriptions {
		if s.Customer == customerID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	return ids
}

// Status returns a subscription's status.
func (f *Fake) Status(subscriptionID string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.subscriptions[subscriptionID]; ok {
		return s.Status
	}

	return ""
}

func (f *Fake) change(subscriptionID string, apply func(s *subscription)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.subscriptions[subscriptionID]
	if !ok {
		return fmt.Errorf("no subscription %s", subscriptionID)
	}
	apply(s)

	return nil
}

var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Stripe fake</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:36rem;margin:3rem auto;padding:0 1rem}
.warn{border:2px solid;padding:.75rem 1rem}button{font:inherit;padding:.5rem 1rem;margin:.25rem 0}</style></head>
<body><p class="warn">Stripe fake for local testing. Nothing is charged; no card is asked for.</p>
<h1>{{.Title}}</h1>{{range .Lines}}<p>{{.}}</p>{{end}}
{{range .Actions}}<form method="post"><input type="hidden" name="action" value="{{.Value}}"><button>{{.Label}}</button></form>{{end}}
{{if .Back}}<p><a href="{{.Back}}">Back to the app</a></p>{{end}}</body></html>`))

type pageData struct {
	Title   string
	Lines   []string
	Actions []struct{ Value, Label string }
	Back    string
}

func (f *Fake) checkoutPage(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	s, ok := f.sessions[r.PathValue("id")]
	var p Price
	if ok {
		p = f.prices[s.Price]
	}
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = page.Execute(w, pageData{
		Title: "Subscribe (fake)",
		Lines: []string{fmt.Sprintf("%s: %s %.2f a %s (placeholder price from the fake).", p.ID, strings.ToUpper(p.Currency), float64(p.Amount)/100, p.Interval),
			"The service starts at once."},
		Actions: []struct{ Value, Label string }{{"pay", "Subscribe (fake payment)"}},
		Back:    s.CancelURL,
	})
}

func (f *Fake) payPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := f.Complete(id); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if _, err := f.Flush(); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	f.mu.Lock()
	success := f.sessions[id].SuccessURL
	f.mu.Unlock()
	http.Redirect(w, r, success, http.StatusSeeOther)
}

func (f *Fake) portalPage(w http.ResponseWriter, r *http.Request) {
	c := r.PathValue("customer")
	f.mu.Lock()
	lines := []string{}
	for _, s := range f.subscriptions {
		if s.Customer == c {
			lines = append(lines, fmt.Sprintf("%s: %s, period ends %s, cancel at period end: %t", s.ID, s.Status,
				s.PeriodEnd.Format("2 Jan 2006 15:04"), s.CancelAtPeriodEnd))
		}
	}
	f.mu.Unlock()
	_ = page.Execute(w, pageData{
		Title: "Customer portal (fake)",
		Lines: lines,
		Actions: []struct{ Value, Label string }{
			{"cancel", "Cancel at the period end"}, {"fail", "Fail the next payment (past due)"},
			{"unpaid", "Give up retrying (unpaid)"}, {"end", "Jump to the period end (test clock)"},
		},
		Back: r.URL.Query().Get("return"),
	})
}

func (f *Fake) portalAction(w http.ResponseWriter, r *http.Request) {
	c := r.PathValue("customer")
	_ = r.ParseForm()
	for _, id := range f.Subscriptions(c) {
		var err error
		switch f.Status(id) {
		case "canceled", "incomplete_expired":
			continue
		}
		switch r.Form.Get("action") {
		case "cancel":
			err = f.CancelAtPeriodEnd(id)
		case "fail":
			err = f.FailPayment(id)
		case "unpaid":
			err = f.GiveUp(id, false)
		case "end":
			err = f.EndPeriod(id)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if _, err := f.Flush(); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, r.URL.String(), http.StatusSeeOther)
}
