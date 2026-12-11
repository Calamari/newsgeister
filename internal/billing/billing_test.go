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
		stripefake.Price{ID: "price_year", Amount: 1234, Currency: "eur", Interval: "year", TaxBehavior: "inclusive"},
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
	want := billing.Price{ID: "price_year", Amount: 1234, Currency: "eur", Interval: "year", IntervalCount: 1, TaxBehavior: "inclusive"}
	if p != want {
		t.Errorf("got %+v, want %+v", p, want)
	}
	if _, err := client.Price(context.Background(), "price_gone"); err == nil {
		t.Error("an unknown price is an error")
	}
}

func TestCheckoutAsksForTaxAddressAndConsent(t *testing.T) {
	f, client := fake(t)
	ctx := context.Background()
	customer, err := client.CreateCustomer(ctx, 42, "mara@example.com")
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
	customer, _ := client.CreateCustomer(ctx, 7, "")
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

	s, err = client.SetCancelAtPeriodEnd(ctx, subID, true)
	if err != nil {
		t.Fatal(err)
	}
	if !s.CancelAtPeriodEnd || s.CancelAt == nil || !s.CancelAt.Equal(*s.CurrentPeriodEnd) {
		t.Errorf("cancelling: got %+v", s)
	}
	s, err = client.SetCancelAtPeriodEnd(ctx, subID, false)
	if err != nil {
		t.Fatal(err)
	}
	if s.Cancelling() {
		t.Errorf("taking the cancellation back: got %+v", s)
	}
	if s, err = client.CancelNow(ctx, subID); err != nil || s.Status != domain.SubscriptionCanceled {
		t.Errorf("cancel now: %+v, %v", s, err)
	}
}

func TestStripeErrorsReachTheCaller(t *testing.T) {
	f, client := fake(t)
	f.FailNext(10)
	if _, err := client.CreateCustomer(context.Background(), 1, ""); err == nil {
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
