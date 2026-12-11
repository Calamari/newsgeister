package billing_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"app/internal/billing"
	"app/internal/billing/stripefake"
	"app/internal/domain"
)

func fake(t *testing.T) (*stripefake.Fake, *billing.Client) {
	t.Helper()
	f := stripefake.New(
		stripefake.Price{ID: "price_month", Amount: 123, Currency: "eur", Interval: "month", TaxBehavior: "inclusive"},
		stripefake.Price{ID: "price_year", Amount: 1234, Currency: "eur", Interval: "year", TaxBehavior: "inclusive", LookupKey: "plan_yearly"},
	)
	server := httptest.NewServer(f.Handler())
	t.Cleanup(server.Close)
	f.Base = server.URL

	return f, billing.NewClient(billing.Config{SecretKey: "sk_test_fake", APIBase: server.URL, Timeout: 5 * time.Second})
}

func TestPricesComeFromStripe(t *testing.T) {
	_, client := fake(t)
	p, err := client.Price(context.Background(), "price_year")
	if err != nil {
		t.Fatal(err)
	}
	want := billing.Price{ID: "price_year", LookupKey: "plan_yearly", Amount: 1234, Currency: "eur", Interval: "year", IntervalCount: 1, TaxBehavior: "inclusive"}
	if p != want {
		t.Errorf("got %+v, want %+v", p, want)
	}
	if _, err := client.Price(context.Background(), "price_gone"); err == nil {
		t.Error("an unknown price is an error")
	}
}

func TestAPriceIsFoundByItsLookupKeyWhichCanMove(t *testing.T) {
	f, client := fake(t)
	ctx := context.Background()
	p, err := client.Price(ctx, "plan_yearly")
	if err != nil || p.ID != "price_year" || p.LookupKey != "plan_yearly" || p.Amount != 1234 {
		t.Fatalf("by lookup key: %+v, %v", p, err)
	}
	// A new price takes the key over (transfer_lookup_key): no deploy.
	f.AddPrice(stripefake.Price{ID: "price_year_2", Amount: 2345, Currency: "eur", Interval: "year", TaxBehavior: "inclusive", LookupKey: "plan_yearly"})
	if p, err = client.Price(ctx, "plan_yearly"); err != nil || p.ID != "price_year_2" || p.Amount != 2345 {
		t.Errorf("after the transfer: %+v, %v", p, err)
	}
	if _, err := client.Price(ctx, "plan_nobody_has"); !errors.Is(err, billing.ErrNoPrice) {
		t.Errorf("an unknown lookup key: %v", err)
	}
}

func TestACustomerIsMadeOncePerIdempotencyKey(t *testing.T) {
	f, client := fake(t)
	ctx := context.Background()
	a, err := client.CreateCustomer(ctx, 5, "mara@example.com", "key-5")
	if err != nil {
		t.Fatal(err)
	}
	b, err := client.CreateCustomer(ctx, 5, "mara@example.com", "key-5")
	if err != nil || a != b || len(f.Customers()) != 1 {
		t.Errorf("a repeat made another customer: %s, %s, %v (%v)", a, b, f.Customers(), err)
	}
	if err := client.UpdateCustomerEmail(ctx, a, "mara@new.example"); err != nil || f.CustomerEmail(a) != "mara@new.example" {
		t.Errorf("email update: %v, %q", err, f.CustomerEmail(a))
	}
}

func TestInteractiveRequestsAreTriedTwiceAtMost(t *testing.T) {
	f, client := fake(t)
	f.FailNext(2)
	if _, err := client.Interactive().Price(context.Background(), "price_month"); err == nil {
		t.Error("two failures must give an error")
	}
	if n := f.Requests("GET /v1/prices/price_month"); n != 2 {
		t.Errorf("%d attempts, want 2", n)
	}
	if _, err := client.Price(context.Background(), "price_month"); err != nil {
		t.Errorf("background requests retry: %v", err)
	}
}

func TestOpenCheckoutSessionsCanBeExpired(t *testing.T) {
	f, client := fake(t)
	ctx := context.Background()
	customer, _ := client.CreateCustomer(ctx, 8, "", "key-8")
	for range 2 {
		if _, err := client.CheckoutURL(ctx, billing.Checkout{UserID: 8, CustomerID: customer, PriceID: "price_month",
			SuccessURL: "x", CancelURL: "y", ExpiresAt: time.Now().Add(31 * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.CheckoutURL(ctx, billing.Checkout{UserID: 8, CustomerID: customer, PriceID: "price_month",
		SuccessURL: "x", CancelURL: "y", ExpiresAt: time.Now().Add(29 * time.Minute)}); err == nil {
		t.Error("Stripe refuses a session that expires in less than 30 minutes")
	}
	open, err := client.OpenCheckoutSessions(ctx, customer)
	if err != nil || len(open) != 2 {
		t.Fatalf("open sessions: %v, %v", open, err)
	}
	if _, err := f.Complete(open[0]); err != nil {
		t.Fatal(err)
	}
	if err := client.ExpireCheckoutSession(ctx, open[0]); !errors.Is(err, billing.ErrCheckoutCompleted) {
		t.Errorf("expiring a paid session: %v", err)
	}
	for range 2 {
		if err := client.ExpireCheckoutSession(ctx, open[1]); err != nil {
			t.Errorf("expiring (again): %v", err)
		}
	}
	if _, err := f.Complete(open[1]); err == nil {
		t.Error("an expired session can't be paid")
	}
	if open, _ := client.OpenCheckoutSessions(ctx, customer); len(open) != 0 {
		t.Errorf("still open: %v", open)
	}
}

func TestADuplicateIsRefundedOnce(t *testing.T) {
	f, client := fake(t)
	ctx := context.Background()
	customer, _ := client.CreateCustomer(ctx, 9, "", "key-9")
	if _, err := client.CheckoutURL(ctx, billing.Checkout{UserID: 9, CustomerID: customer, PriceID: "price_year", SuccessURL: "x", CancelURL: "y"}); err != nil {
		t.Fatal(err)
	}
	sub, _ := f.Complete(f.LastSession())
	for range 2 {
		refund, err := client.RefundLatestInvoice(ctx, sub)
		if err != nil || refund.Amount != 1234 || refund.Currency != "eur" || refund.Invoice == "" {
			t.Errorf("refund: %+v, %v", refund, err)
		}
	}
	if refunds := f.Refunds(); len(refunds) != 1 || refunds[0].Amount != 1234 || refunds[0].Reason != "duplicate" {
		t.Errorf("refunds: %+v", refunds)
	}
	for range 2 {
		if s, err := client.CancelNow(ctx, sub); err != nil || s.Status != domain.SubscriptionCanceled {
			t.Errorf("cancel now (again): %+v, %v", s, err)
		}
	}
}

func TestCheckoutAsksForTaxAddressAndConsent(t *testing.T) {
	f, client := fake(t)
	ctx := context.Background()
	customer, err := client.CreateCustomer(ctx, 42, "mara@example.com", "key-42")
	if err != nil {
		t.Fatal(err)
	}
	url, err := client.CheckoutURL(ctx, billing.Checkout{
		UserID: 42, CustomerID: customer, PriceID: "price_month",
		SuccessURL: "https://app.example/settings?checkout=done", CancelURL: "https://app.example/settings?checkout=cancelled",
		SubmitMessage: "The service starts at once.", TermsConsent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		t.Fatal("no Checkout URL")
	}
	params := f.CheckoutParams()
	if len(params) != 1 {
		t.Fatalf("%d sessions", len(params))
	}
	for key, want := range map[string]string{
		"mode": "subscription", "customer": customer, "client_reference_id": "42",
		"line_items[0][price]": "price_month", "line_items[0][quantity]": "1",
		"automatic_tax[enabled]": "true", "billing_address_collection": "required",
		"tax_id_collection[enabled]": "true", "customer_update[address]": "auto", "customer_update[name]": "auto",
		"consent_collection[terms_of_service]": "required", "custom_text[submit][message]": "The service starts at once.",
		"subscription_data[metadata][user_id]": "42",
		"success_url":                          "https://app.example/settings?checkout=done",
	} {
		if got := params[0].Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestSubscriptionsAreReadAsStripeHasThemNow(t *testing.T) {
	f, client := fake(t)
	ctx := context.Background()
	customer, _ := client.CreateCustomer(ctx, 7, "", "key-7")
	if _, err := client.CheckoutURL(ctx, billing.Checkout{UserID: 7, CustomerID: customer, PriceID: "price_year", SuccessURL: "x", CancelURL: "y"}); err != nil {
		t.Fatal(err)
	}
	subID, err := f.Complete(f.LastSession())
	if err != nil {
		t.Fatal(err)
	}
	subs, err := client.CustomerSubscriptions(ctx, customer)
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 1 {
		t.Fatalf("got %d subscriptions", len(subs))
	}
	s := subs[0]
	if s.ID != subID || s.CustomerID != customer || s.Status != domain.SubscriptionActive || s.PriceID != "price_year" ||
		s.Interval != "year" || s.CurrentPeriodEnd == nil || s.Cancelling() {
		t.Errorf("got %+v", s)
	}

	s, err = client.CancelAtPeriodEnd(ctx, subID)
	if err != nil {
		t.Fatal(err)
	}
	if !s.CancelAtPeriodEnd || s.CancelAt == nil || !s.CancelAt.Equal(*s.CurrentPeriodEnd) {
		t.Errorf("cancelling: got %+v", s)
	}
	// Keep sends one of cancel_at_period_end and cancel_at; the fake, like
	// Stripe, refuses both in one request.
	s, err = client.Keep(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if s.Cancelling() {
		t.Errorf("taking the cancellation back: got %+v", s)
	}
	if s.Created.IsZero() || !s.Live() {
		t.Errorf("created and live: got %+v", s)
	}
	// An end date set in the dashboard is taken back by clearing cancel_at.
	end := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	s.CancelAt = &end
	if s, err = client.Keep(ctx, s); err != nil || s.Cancelling() {
		t.Errorf("taking a dashboard end date back: %+v, %v", s, err)
	}
	if s, err = client.CancelNow(ctx, subID); err != nil || s.Status != domain.SubscriptionCanceled {
		t.Errorf("cancel now: %+v, %v", s, err)
	}
}

func TestStripeErrorsReachTheCaller(t *testing.T) {
	f, client := fake(t)
	f.FailNext(10)
	if _, err := client.CreateCustomer(context.Background(), 1, "", "key-1"); err == nil {
		t.Error("a failing Stripe must give an error")
	}
	bad := billing.NewClient(billing.Config{SecretKey: "sk_live_wrong", APIBase: f.Base})
	if _, err := bad.Price(context.Background(), "price_month"); err == nil {
		t.Error("a key Stripe refuses must give an error")
	}
}

const secret = "whsec_test_secret"

var payload = []byte(`{"id":"evt_1","object":"event","type":"checkout.session.completed","api_version":"2020-08-27",
	"data":{"object":{"object":"checkout.session","customer":"cus_9","client_reference_id":"12"}}}`)

func TestAValidSignatureGivesTheEvent(t *testing.T) {
	e, err := billing.ParseEvent(payload, billing.Sign(payload, secret, time.Now()), secret)
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "evt_1" || e.Type != "checkout.session.completed" || e.CustomerID != "cus_9" || !e.Handled() {
		t.Errorf("got %+v", e)
	}
	if id, ok := e.UserID(); !ok || id != 12 {
		t.Errorf("user id %d, %t", id, ok)
	}
}

func TestEveryOtherSignatureIsRefused(t *testing.T) {
	for name, header := range map[string]string{
		"missing":        "",
		"garbage":        "nonsense",
		"other secret":   billing.Sign(payload, "whsec_other", time.Now()),
		"too old":        billing.Sign(payload, secret, time.Now().Add(-10*time.Minute)),
		"other payload":  billing.Sign([]byte(`{"id":"evt_2"}`), secret, time.Now()),
		"no v1 scheme":   "t=1700000000,v0=abc",
		"only timestamp": "t=1700000000",
	} {
		if _, err := billing.ParseEvent(payload, header, secret); !errors.Is(err, billing.ErrSignature) {
			t.Errorf("%s: got %v, want ErrSignature", name, err)
		}
	}
	if _, err := billing.ParseEvent(payload, billing.Sign(payload, "", time.Now()), ""); err == nil {
		t.Error("without a secret nothing is accepted")
	}
	notEvent := []byte(`{"id":"x","object":"customer"}`)
	if _, err := billing.ParseEvent(notEvent, billing.Sign(notEvent, secret, time.Now()), secret); err == nil {
		t.Error("a signed payload that isn't an event is refused")
	}
}

func TestEventsWithAnExpandedCustomer(t *testing.T) {
	p := []byte(`{"id":"evt_3","object":"event","type":"invoice.paid","data":{"object":{"customer":{"id":"cus_x","object":"customer"}}}}`)
	e, err := billing.ParseEvent(p, billing.Sign(p, secret, time.Now()), secret)
	if err != nil || e.CustomerID != "cus_x" {
		t.Errorf("got %+v, %v", e, err)
	}
	if _, ok := e.UserID(); ok {
		t.Error("an invoice names no person")
	}
	other := billing.Event{Type: "charge.refunded"}
	if other.Handled() {
		t.Error("only the subscribed events are handled")
	}
}
