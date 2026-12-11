package feature_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/webtest"

	"app/billing"
	mollie "app/internal/billing"
	"app/internal/billing/molliefake"
	"app/internal/domain"
	"app/models"
	"app/services"
	"app/tests"
)

// The configured prices in the tests: made up, like the fake's.
const (
	priceMonthly = "1.11"
	priceYearly  = "11.11"
)

// fakeMollie is a Mollie account in memory (molliefake) and the settings
// that point the app at it, in the default tax mode (the small business
// rule) unless more settings say otherwise. Tests never reach Mollie.
func fakeMollie(t *testing.T, more ...map[string]string) (*molliefake.Fake, laraveltest.Option) {
	t.Helper()
	f := molliefake.New()
	f.CancelableOpen = true
	server := httptest.NewServer(f.Handler())
	t.Cleanup(server.Close)
	f.Base = server.URL

	vars := map[string]string{
		"MOLLIE_API_KEY":        "test_feature",
		"MOLLIE_API_BASE":       server.URL + "/v2",
		"BILLING_PRICE_MONTHLY": priceMonthly,
		"BILLING_PRICE_YEARLY":  priceYearly,
	}
	for _, m := range more {
		maps.Copy(vars, m)
	}

	return f, laraveltest.Env(vars)
}

// clockOf makes the fake's clock the app's, so traveling moves both.
func clockOf(f *molliefake.Fake, client *laraveltest.Client) {
	f.Now = func() time.Time { return date.Now(client.Context()) }
}

// newMollie is a client of the fake for setting things up behind the
// app's back.
func newMollie(f *molliefake.Fake) *mollie.Mollie {
	return mollie.NewMollie(mollie.MollieConfig{APIKey: "test_setup", APIBase: f.Base + "/v2"})
}

// call posts a webhook call as Mollie does: the id, nothing else.
func call(t *testing.T, client *laraveltest.Client, id string) *webtest.Response {
	t.Helper()

	return client.NewBrowser().Post("/billing/webhook", url.Values{"id": {id}}).AssertOK()
}

// flush makes the webhook calls the fake owes since the last flush.
func flush(t *testing.T, client *laraveltest.Client, f *molliefake.Fake) []molliefake.Call {
	t.Helper()
	calls := f.Pending()
	for _, c := range calls {
		if !strings.HasSuffix(c.URL, "/billing/webhook") {
			t.Fatalf("Mollie was given the webhook %q", c.URL)
		}
		call(t, client, c.ID)
	}

	return calls
}

// upgrade starts the upgrade as the person and returns the first payment
// Mollie's checkout takes.
func upgrade(t *testing.T, client *laraveltest.Client, f *molliefake.Fake, user models.User, interval string) string {
	t.Helper()
	res := client.ActingAs(&user).WithoutRedirects().Post("/billing/checkout", url.Values{"interval": {interval}})
	res.AssertStatus(http.StatusFound)
	loc := res.Header.Get("Location")
	if !strings.HasPrefix(loc, f.Base+"/checkout/tr_") {
		t.Fatalf("the upgrade went to %q, want the fake's checkout", loc)
	}

	return strings.TrimPrefix(loc, f.Base+"/checkout/")
}

// subscribe upgrades, pays and delivers the webhook; it returns the
// subscription made.
func subscribe(t *testing.T, client *laraveltest.Client, f *molliefake.Fake, user models.User, interval string, how molliefake.How) string {
	t.Helper()
	payment := upgrade(t, client, f, user, interval)
	if err := f.Pay(payment, how); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	live := f.LiveSubscriptions(customerOf(t, client, user.ID))
	if len(live) != 1 {
		t.Fatalf("%d live subscriptions after paying, want 1", len(live))
	}

	return live[0]
}

// forgetBilling closes the person's billing and removes every billing row
// of theirs, the tombstone too: on the committing database, the next
// test's fake gives its customers the same ids.
func forgetBilling(t *testing.T, ctx context.Context, userID int64) {
	t.Helper()
	var customerID string
	_ = db.From(ctx).QueryRowContext(ctx, `select provider_customer_id from billing_customers where user_id = $1`, userID).Scan(&customerID)
	if err := billing.CloseAccount(ctx, userID); err != nil {
		t.Error(err)
	}
	exec(t, ctx, `delete from billing_receipts where user_id = $1`, userID)
	if customerID == "" {
		return
	}
	for _, table := range []string{"billing_duplicates", "billing_payments", "billing_subscriptions", "billing_customers"} {
		exec(t, ctx, `delete from `+table+` where provider_customer_id = $1`, customerID)
	}
}

func customerOf(t *testing.T, client *laraveltest.Client, userID int64) string {
	t.Helper()
	var id string
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select provider_customer_id from billing_customers where user_id = $1`, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}

	return id
}

func planOf(t *testing.T, client *laraveltest.Client, id int64) domain.Plan {
	t.Helper()

	return reload(t, client, id).CurrentPlan(client.Context())
}

func reload(t *testing.T, client *laraveltest.Client, id int64) models.User {
	t.Helper()
	u, err := model.Find[models.User](client.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

func TestBillingIsOffWithoutAKey(t *testing.T) {
	client := tests.New(t)
	user := person(t, client, "nokeys")
	client.ActingAs(&user).Get("/settings").AssertOK().
		AssertProp("billing.enabled", false).AssertProp("plan", "free")
	client.ActingAs(&user).Post("/billing/checkout", url.Values{"interval": {"monthly"}}).AssertRedirect("/settings")
	client.ActingAs(&user).Post("/billing/payment-method", nil).AssertRedirect("/settings")
	client.ActingAs(&user).Put("/billing/interval", url.Values{"interval": {"yearly"}}).AssertRedirect("/settings")
	client.ActingAs(&user).Get("/billing/cancel").AssertRedirect("/settings")
	call(t, client, "tr_anything")
	client.AssertDatabaseCount("billing_customers", 0).AssertDatabaseCount("billing_events", 0)
}

func TestTheUpgradeIsForTheSignedInPersonWithOneCustomer(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")

	client.Post("/billing/checkout", url.Values{"interval": {"monthly"}}).AssertRedirect("/login")
	first := upgrade(t, client, f, mara, billing.Yearly)
	// A second click reuses the open payment.
	if again := upgrade(t, client, f, mara, billing.Yearly); again != first {
		t.Fatalf("a second click made payment %s besides %s", again, first)
	}
	// Another choice cancels the open one and starts its own.
	monthly := upgrade(t, client, f, mara, billing.Monthly)
	if monthly == first || f.PaymentStatus(first) != "canceled" {
		t.Fatalf("the yearly payment is %s after choosing monthly", f.PaymentStatus(first))
	}
	client.ActingAs(&mara).WithHeader("X-Inertia", "true").Post("/billing/checkout", url.Values{"interval": {"monthly"}}).
		AssertConflict().AssertHeaderContains("X-Inertia-Location", f.Base+"/checkout/"+monthly)
	client.ActingAs(&mara).Post("/billing/checkout", url.Values{"interval": {"weekly"}}).AssertInvalid("interval")

	if got := f.Customers(); len(got) != 1 {
		t.Fatalf("made %d Mollie customers for one person, want 1", len(got))
	}
	client.AssertDatabaseHas("billing_customers", db.Values{"user_id": mara.ID, "provider": "mollie",
		"provider_customer_id": f.Customers()[0], "dashboard_url": f.Base + "/dashboard/customers/" + f.Customers()[0]})
	p, err := newMollie(f).Payment(client.Context(), monthly)
	if err != nil {
		t.Fatal(err)
	}
	if p.SequenceType != "first" || p.Amount.Value() != priceMonthly || p.Amount.Currency != "EUR" || p.CustomerID != f.Customers()[0] ||
		p.Metadata.UserID != mara.ID || p.Metadata.Purpose != mollie.PurposeUpgrade || p.Metadata.Interval != mollie.Monthly {
		t.Errorf("first payment: %+v", p)
	}
	if yearly, _ := newMollie(f).Payment(client.Context(), first); yearly.Amount.Value() != priceYearly {
		t.Errorf("the yearly payment asked %s", yearly.Amount)
	}
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("starting the upgrade must not change the plan")
	}
	// A start that fails after the customer was made leaves that one
	// customer; the retry uses it.
	jonas := person(t, client, "jonas")
	f.FailNextOn("POST /v2/payments", 2)
	client.ActingAs(&jonas).Post("/billing/checkout", url.Values{"interval": {"yearly"}}).AssertRedirect("/settings").
		AssertFlash("toast", "Mollie didn't answer, so the upgrade couldn't start. Nothing was charged. Try again in a moment.")
	upgrade(t, client, f, jonas, billing.Yearly)
	if len(f.Customers()) != 2 {
		t.Errorf("%d customers for two people after a failed start", len(f.Customers()))
	}
}

func TestACheckoutLeftUnpaidSaysSoAndOffersUpgradeAgain(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	payment := upgrade(t, client, f, mara, billing.Monthly)

	// Back while the payment is still open: the buttons wait.
	settings := client.ActingAs(&mara)
	settings.Get("/settings?payment=return").AssertOK().
		AssertProp("billing.pending", true).AssertProp("billing.canUpgrade", false).
		AssertProp("billing.lastCheckout", "open")

	// Cancelled at Mollie: its webhook stores it, and Settings (polling,
	// which reads the stored rows only) says nothing was charged and offers
	// Upgrade again at once, not after two minutes.
	if err := f.Fail(payment, "canceled"); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	settings.Get("/settings").AssertOK().
		AssertProp("billing.pending", false).AssertProp("billing.canUpgrade", true).
		AssertProp("billing.lastCheckout", "canceled")
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("a cancelled checkout changed the plan")
	}

	// A new checkout: until it is read from Mollie, Settings asks about it,
	// not about the cancelled one stored before.
	again := upgrade(t, client, f, mara, billing.Monthly)
	settings.Get("/settings").AssertOK().AssertProp("billing.lastCheckout", "open")
	_ = f.Pay(again, molliefake.How{})
	settings.Get("/settings?payment=return").AssertOK().AssertProp("billing.lastCheckout", "paid")
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the second checkout, paid, didn't upgrade")
	}

	// Cancelled, then the bank takes the only payment back: Free at once,
	// and Upgrade shows again although the return was a moment ago.
	settings.Post("/billing/cancel", nil).AssertRedirect("/settings")
	if err := f.Chargeback(again); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	settings.Get("/settings").AssertOK().AssertProp("plan", string(domain.PlanFree)).
		AssertProp("billing.pending", false).AssertProp("billing.canUpgrade", true)
}

func TestTheFirstPaymentMakesExactlyOneSubscription(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	payment := upgrade(t, client, f, mara, billing.Monthly)
	if err := f.Pay(payment, molliefake.How{Method: "creditcard", Country: "DE"}); err != nil {
		t.Fatal(err)
	}
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("paying at the checkout alone changed the plan; only the payment fetched from Mollie may")
	}
	// Mollie calls again, and again: one subscription.
	flush(t, client, f)
	call(t, client, payment)
	call(t, client, payment)
	customerID := customerOf(t, client, mara.ID)
	subs := f.Subscriptions(customerID)
	if len(subs) != 1 {
		t.Fatalf("%d subscriptions, want 1", len(subs))
	}
	status, start, interval, amount, mandate := f.Subscription(subs[0])
	paidAt := date.Now(client.Context())
	if status != "active" || interval != "1 month" || amount != 111 || mandate == "" ||
		start.Format(time.DateOnly) != paidAt.AddDate(0, 1, 0).UTC().Format(time.DateOnly) {
		t.Errorf("subscription: %s from %s every %s for %d on %s", status, start, interval, amount, mandate)
	}
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the paid first payment didn't upgrade")
	}
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/settings").AssertOK().
		AssertProp("plan", "paid").
		AssertProp("billing.subscription.status", "active").
		AssertProp("billing.subscription.interval", "monthly").
		AssertProp("billing.subscription.amount.amount", priceMonthly).
		AssertProp("billing.subscription.cancelled", false).
		AssertProp("billing.subscription.pastDue", false).
		AssertProp("billing.subscription.canSwitch", true).
		AssertProp("billing.subscription.paymentMethod", "Visa ••4242").
		AssertProp("billing.prices.monthly.amount", priceMonthly).
		AssertProp("billing.prices.yearly.amount", priceYearly).
		AssertProp("billing.canUpgrade", false).
		AssertInertiaMatches(func(props *webtest.JSON) { props.Count("billing.receipts", 1).Etc() })

	// A second upgrade is refused while the subscription charges.
	before := len(f.Payments(customerID))
	client.ActingAs(&mara).Post("/billing/checkout", url.Values{"interval": {"yearly"}}).AssertRedirect("/settings")
	if len(f.Payments(customerID)) != before {
		t.Error("a second upgrade made a payment")
	}
}

// Webhook calls for one payment at once, on the committing database: one
// subscription.
func TestConcurrentWebhooksMakeOneSubscription(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.NewCommitting(t, env)
	clockOf(f, client)
	mara := person(t, client, fmt.Sprintf("conc_%d", stamp()))
	t.Cleanup(func() { forgetBilling(t, context.WithoutCancel(client.Context()), mara.ID) })
	payment := upgrade(t, client, f, mara, billing.Monthly)
	_ = f.Pay(payment, molliefake.How{})
	f.Pending()
	var wg sync.WaitGroup
	for range 6 {
		// With the sync queue the job runs in the request; a sync that
		// keeps losing to the others answers 500 and Mollie calls again.
		wg.Go(func() { client.NewBrowser().Post("/billing/webhook", url.Values{"id": {payment}}) })
	}
	wg.Wait()
	call(t, client, payment)
	customerID := customerOf(t, client, mara.ID)
	if subs := f.Subscriptions(customerID); len(subs) != 1 {
		t.Fatalf("%d subscriptions after concurrent webhooks, want 1", len(subs))
	}
	if n := count(t, client.Context(), `select count(*) from billing_receipts where user_id = $1`, mara.ID); n != 1 {
		t.Errorf("%d receipts, want 1", n)
	}
}

func TestTwoCheckoutsPaidAtOnceAreRefunded(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	// Mollie doesn't let every open payment be cancelled: two open at once.
	f.CancelableOpen = false
	a := upgrade(t, client, f, mara, billing.Monthly)
	b := upgrade(t, client, f, mara, billing.Yearly)
	if a == b {
		t.Fatal("one payment")
	}
	_ = f.Pay(a, molliefake.How{})
	_ = f.Pay(b, molliefake.How{})
	flush(t, client, f)
	customerID := customerOf(t, client, mara.ID)
	if live := f.LiveSubscriptions(customerID); len(live) != 1 {
		t.Fatalf("%d live subscriptions, want 1", len(live))
	}
	if amount, refunded := f.PaymentAmount(b); refunded != amount {
		t.Errorf("the second payment was refunded %d of %d", refunded, amount)
	}
	if _, refunded := f.PaymentAmount(a); refunded != 0 {
		t.Error("the first payment was refunded")
	}
	client.AssertDatabaseHas("billing_duplicates", db.Values{"user_id": mara.ID, "kind": "payment", "provider_object_id": b, "refund_error": nil})
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Error("the refund of the duplicate ended the paid plan")
	}
	if n := count(t, client.Context(), `select count(*) from billing_receipts where user_id = $1`, mara.ID); n != 1 {
		t.Errorf("%d receipts, want one for the payment kept", n)
	}
	// The paid period is the kept payment's month, not two.
	mara = reload(t, client, mara.ID)
	until := client.ActingAs(&mara).Get("/settings").Prop[string]("billing.subscription.paidUntil")
	if !strings.HasPrefix(until, date.Now(client.Context()).AddDate(0, 1, 0).UTC().Format(time.DateOnly)) {
		t.Errorf("paid until %s", until)
	}

	// A second live subscription forced behind the app's back is ended and
	// what it charged refunded.
	_, _, _, _, mandate := f.Subscription(f.LiveSubscriptions(customerID)[0])
	dup, err := newMollie(f).CreateSubscription(client.Context(), mollie.NewSubscription{CustomerID: customerID, MandateID: mandate,
		Amount: mollie.Money{Cents: 1111, Currency: "EUR"}, Interval: mollie.Yearly, StartDate: date.Now(client.Context()), Description: "forced"})
	if err != nil {
		t.Fatal(err)
	}
	renewal, _ := f.Renew(dup.ID, true)
	flush(t, client, f)
	if live := f.LiveSubscriptions(customerID); len(live) != 1 || live[0] == dup.ID {
		t.Fatalf("live after the forced duplicate: %v", live)
	}
	if amount, refunded := f.PaymentAmount(renewal); refunded != amount {
		t.Errorf("the duplicate's payment was refunded %d of %d", refunded, amount)
	}
	client.AssertDatabaseHas("billing_duplicates", db.Values{"kind": "subscription", "provider_object_id": dup.ID})
}

func TestCancelKeepsThePlanUntilThePaidPeriodEndsAndKeepTakesItBack(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	customerID := customerOf(t, client, mara.ID)
	reader := client.ActingAs(&mara)
	reader.Get("/billing/cancel").AssertOK().AssertInertia("Billing/Cancel").AssertProp("subscription.live", true)
	reader.Post("/billing/cancel", nil).AssertRedirect("/settings")
	if status, _, _, _, _ := f.Subscription(sub); status != "canceled" {
		t.Fatalf("the subscription is %s at Mollie", status)
	}
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("cancelling must keep the plan until the paid period ends")
	}
	settings := reader.Get("/settings").AssertProp("billing.subscription.cancelled", true).AssertProp("billing.subscription.canKeep", true)
	paidUntil := settings.Prop[string]("billing.subscription.paidUntil")
	if paidUntil == "" {
		t.Fatal("Settings must say until when")
	}
	reader.Get("/billing/cancel").AssertRedirect("/settings")

	// Keep: a new subscription from the end of the paid period, nothing
	// charged now.
	payments := len(f.Payments(customerID))
	reader.Delete("/billing/cancel").AssertRedirect("/settings")
	live := f.LiveSubscriptions(customerID)
	if len(live) != 1 || live[0] == sub {
		t.Fatalf("live after Keep: %v", live)
	}
	_, start, interval, amount, _ := f.Subscription(live[0])
	if !strings.HasPrefix(paidUntil, start.Format(time.DateOnly)) || interval != "1 month" || amount != 111 {
		t.Errorf("kept subscription from %s every %s for %d; paid until %s", start, interval, amount, paidUntil)
	}
	if len(f.Payments(customerID)) != payments {
		t.Error("Keep charged something")
	}
	reader.Get("/settings").AssertProp("billing.subscription.cancelled", false)

	// Cancel again and let the period run out: free.
	reader.Post("/billing/cancel", nil).AssertRedirect("/settings")
	client.Travel(32 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("still paid after the paid period")
	}
	// Too late to keep.
	reader.Delete("/billing/cancel").AssertRedirect("/settings")
	if len(f.LiveSubscriptions(customerID)) != 0 {
		t.Error("Keep after the paid period made a subscription")
	}

	// Mollie failing: nothing changes, and the person is told.
	lea := person(t, client, "lea")
	subscribe(t, client, f, lea, billing.Yearly, molliefake.How{})
	f.FailNext(10)
	client.ActingAs(&lea).Post("/billing/cancel", nil).AssertRedirect("/billing/cancel")
	if len(f.LiveSubscriptions(customerOf(t, client, lea.ID))) != 1 {
		t.Error("a failed cancel ended the subscription")
	}
}

func TestSwitchingBetweenMonthlyAndYearly(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	customerID := customerOf(t, client, mara.ID)
	_, oldStart, _, _, mandate := f.Subscription(sub)
	payments := len(f.Payments(customerID))
	reader := client.ActingAs(&mara)
	reader.Put("/billing/interval", url.Values{"interval": {"monthly"}}).AssertRedirect("/settings").
		AssertFlash("toast", "Your subscription is monthly already.")
	reader.Put("/billing/interval", url.Values{"interval": {"yearly"}}).AssertRedirect("/settings")
	// The subscription is changed in place, not replaced.
	live := f.LiveSubscriptions(customerID)
	if len(live) != 1 || live[0] != sub || len(f.Subscriptions(customerID)) != 1 {
		t.Fatalf("live after the switch: %v", live)
	}
	_, start, interval, amount, newMandate := f.Subscription(live[0])
	if interval != "12 months" || amount != 1111 || !start.Equal(oldStart) || newMandate != mandate {
		t.Errorf("switched to %s for %d from %s on %s", interval, amount, start, newMandate)
	}
	if len(f.Payments(customerID)) != payments {
		t.Error("the switch charged something")
	}
	reader.Get("/settings").AssertProp("billing.subscription.interval", "yearly").AssertProp("billing.subscription.amount.amount", priceYearly)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Error("the switch ended the paid plan")
	}
	// The yearly renewal pays for a year.
	client.TravelTo(start.Add(time.Hour))
	renewal, _ := f.Renew(live[0], true)
	flush(t, client, f)
	var end time.Time
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select period_end from billing_payments where provider_payment_id = $1`, renewal).Scan(&end); err != nil {
		t.Fatal(err)
	}
	if want := start.AddDate(1, 0, 0); end.Sub(want).Abs() > 24*time.Hour {
		t.Errorf("the yearly renewal paid until %s, want about %s", end, want)
	}
}

func TestChangingThePaymentMethodChargesNothingAndMovesTheSubscription(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	customerID := customerOf(t, client, mara.ID)
	res := client.ActingAs(&mara).WithoutRedirects().Post("/billing/payment-method", nil).AssertStatus(http.StatusFound)
	check := strings.TrimPrefix(res.Header.Get("Location"), f.Base+"/checkout/")
	p, err := newMollie(f).Payment(client.Context(), check)
	if err != nil || p.Amount.Cents != 0 || p.Metadata.Purpose != mollie.PurposeMethod || p.SequenceType != "first" {
		t.Fatalf("the method change: %+v %v", p, err)
	}
	// A zero payment: Mollie takes it by card or PayPal only.
	if err := f.Pay(check, molliefake.How{Method: "directdebit", Country: "NL"}); err == nil {
		t.Fatal("a zero first payment was paid by bank")
	}
	if err := f.Pay(check, molliefake.How{Method: "paypal"}); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	if len(f.Refunds()) != 0 {
		t.Errorf("refunds after a zero method change: %v", f.Refunds())
	}
	p, _ = newMollie(f).Payment(client.Context(), check)
	if _, _, _, _, mandate := f.Subscription(sub); mandate != p.MandateID {
		t.Errorf("the subscription charges %s, not the new mandate %s", mandate, p.MandateID)
	}
	settings := client.ActingAs(&mara).Get("/settings")
	if method := settings.Prop[string]("billing.subscription.paymentMethod"); method != "PayPal" {
		t.Errorf("payment method shown: %q", method)
	}
	settings.AssertInertiaMatches(func(props *webtest.JSON) { props.Count("billing.receipts", 1).Etc() })
	if planOf(t, client, mara.ID) != domain.PlanPaid || len(f.LiveSubscriptions(customerID)) != 1 {
		t.Error("the method change touched the plan or the subscription")
	}
}

func TestAFailedRenewalIsPastDueThenFreeAfterTheGrace(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	_, start, _, _, _ := f.Subscription(sub)
	client.TravelTo(start.Add(2 * time.Hour))
	if _, err := f.Renew(sub, false); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("a failed renewal ended the plan before the grace")
	}
	mara = reload(t, client, mara.ID)
	settings := client.ActingAs(&mara).Get("/settings").AssertProp("billing.subscription.pastDue", true)
	if settings.Prop[string]("billing.subscription.graceEnds") == "" {
		t.Error("Settings must say until when the payment can be made")
	}
	client.Travel(6 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("free within the grace")
	}
	client.Travel(25 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if status, _, _, _, _ := f.Subscription(sub); status != "canceled" {
		t.Errorf("the subscription is %s after the grace, want cancelled at Mollie", status)
	}
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("still paid after the grace")
	}
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/settings").AssertProp("billing.subscription", nil).AssertProp("billing.canUpgrade", true)
}

func TestAChargebackIsPastDueAndANewMethodWithinTheGracePaysIt(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	emails := mailtest.New(client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{Method: "directdebit", Country: "DE"})
	_, start, _, _, _ := f.Subscription(sub)
	client.TravelTo(start.Add(time.Hour))
	renewal, _ := f.Renew(sub, true)
	flush(t, client, f)
	client.Travel(3 * 24 * time.Hour)
	// The bank returns the SEPA payment.
	if err := f.Chargeback(renewal); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/settings").AssertProp("billing.subscription.pastDue", true)
	if mara.CurrentPlan(client.Context()) != domain.PlanPaid {
		t.Fatal("a chargeback ended the plan before the grace")
	}
	// "Update payment method" takes the open period, at the subscription's
	// price.
	res := client.ActingAs(&mara).WithoutRedirects().Post("/billing/payment-method", nil).AssertStatus(http.StatusFound)
	makeup := strings.TrimPrefix(res.Header.Get("Location"), f.Base+"/checkout/")
	p, _ := newMollie(f).Payment(client.Context(), makeup)
	if p.Amount.Cents != 111 || p.Metadata.Purpose != mollie.PurposeMakeUp || p.Metadata.Subscription != sub {
		t.Fatalf("make-up payment: %+v", p)
	}
	_ = f.Pay(makeup, molliefake.How{Method: "creditcard", Country: "AT"})
	flush(t, client, f)
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/settings").AssertProp("billing.subscription.pastDue", false).
		AssertProp("billing.subscription.paymentMethod", "Visa ••4242")
	p, _ = newMollie(f).Payment(client.Context(), makeup)
	if _, _, _, _, mandate := f.Subscription(sub); mandate != p.MandateID {
		t.Error("the subscription doesn't charge the new method")
	}
	client.Travel(10 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanPaid || len(f.LiveSubscriptions(customerOf(t, client, mara.ID))) != 1 {
		t.Fatal("paid again, but the grace still ended the subscription")
	}
	// Receipts: the first payment, the renewal (charged back later; its
	// receipt stays) and the make-up, the last paid with an Austrian card.
	// Under the small business rule none shows VAT; each carries the note.
	receipts := emails.Queued[billing.ReceiptMail]()
	if len(receipts) != 3 {
		t.Fatalf("%d receipts mailed, want 3", len(receipts))
	}
	last := receipts[2].Mailable
	if !last.SmallBusiness || last.Country != "AT" || last.Gross != "EUR 1.11" || receipts[2].Queue != "mail" {
		t.Errorf("make-up receipt: %+v", last)
	}
	text := last.Build().Text
	if !strings.Contains(text, "Quittung") || !strings.Contains(text, "Receipt") {
		t.Error("the receipt must be in German and English")
	}
	if !strings.Contains(text, billing.SmallBusinessNoteDE) || !strings.Contains(text, billing.SmallBusinessNoteEN) ||
		strings.Contains(text, "Umsatzsteuer 0") || strings.Contains(text, "including VAT") {
		t.Errorf("a small business receipt shows no VAT and carries the § 19 note:\n%s", text)
	}
	client.ActingAs(&mara).Get("/settings").AssertProp("billing.smallBusiness", true).
		AssertProp("billing.receipts.0.smallBusiness", true).AssertProp("billing.receipts.0.tax", "")

	// The make-up paid for its subscription: switching and then cancelling
	// it neither refunds the make-up nor starts a subscription from it.
	refunds := len(f.Refunds())
	customerID := customerOf(t, client, mara.ID)
	client.ActingAs(&mara).Put("/billing/interval", url.Values{"interval": {"yearly"}}).AssertRedirect("/settings")
	if live := f.LiveSubscriptions(customerID); len(live) != 1 || live[0] != sub || len(f.Refunds()) != refunds {
		t.Fatalf("after the switch: live %v, %d refunds (had %d)", live, len(f.Refunds()), refunds)
	}
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings")
	call(t, client, makeup)
	if live := f.LiveSubscriptions(customerID); len(live) != 0 || len(f.Refunds()) != refunds {
		t.Fatalf("after cancelling: live %v, %d refunds (had %d)", live, len(f.Refunds()), refunds)
	}
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("cancelling ended the period paid for")
	}
}

func TestWebhookCallsAreTrustedOnlyAsFarAsMollieConfirmsThem(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	lea := person(t, client, "lea")
	upgrade(t, client, f, mara, billing.Monthly)
	leaPayment := upgrade(t, client, f, lea, billing.Monthly)
	_ = f.Pay(leaPayment, molliefake.How{})
	f.Pending()

	fetches := f.RequestsLike("GET /v2/payments/")
	// Not a payment id: answered, not even fetched.
	for _, id := range []string{"", "cst_x", "tr_../../customers", "tr_a b", strings.Repeat("x", 70)} {
		call(t, client, id)
	}
	client.NewBrowser().Post("/billing/webhook", url.Values{"id": {"tr_1"}, "status": {"paid"}, "customerId": {customerOf(t, client, mara.ID)}}).AssertOK()
	if got := f.RequestsLike("GET /v2/payments/"); got != fetches+1 {
		t.Errorf("%d fetches for 6 calls, want 1 (the well-formed id)", got-fetches)
	}
	// Unknown at Mollie, or of a customer the app didn't make: one fetch,
	// no change.
	stranger, _ := newMollie(f).CreateCustomer(client.Context(), mollie.NewCustomer{Email: "x@example.com"})
	foreign, _ := newMollie(f).CreateFirstPayment(client.Context(), mollie.NewFirstPayment{CustomerID: stranger.ID,
		Amount: mollie.Money{Cents: 111, Currency: "EUR"}, Description: "x", RedirectURL: "http://x",
		Metadata: mollie.Metadata{UserID: mara.ID, Purpose: mollie.PurposeUpgrade}})
	_ = f.Pay(foreign.ID, molliefake.How{})
	f.Pending()
	call(t, client, "tr_unknown1")
	call(t, client, foreign.ID)
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("a payment of someone else's customer, naming mara, upgraded her")
	}
	// Lea's real payment, called in about by anyone: it upgrades Lea, as
	// Mollie says, and nobody else.
	call(t, client, leaPayment)
	if planOf(t, client, lea.ID) != domain.PlanPaid || planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("Lea's payment reached the wrong person")
	}
	client.AssertDatabaseCount("billing_subscriptions", 1)
}

func TestARepeatedCallQueuesAgainUnlessItsJobIsWaiting(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env, laraveltest.Queue("database"))
	clockOf(f, client)
	mara := person(t, client, "mara")
	payment := upgrade(t, client, f, mara, billing.Monthly)
	_ = f.Pay(payment, molliefake.How{})
	f.Pending()
	call(t, client, payment)
	client.AssertDatabaseCount("jobs", 1).AssertDatabaseCount("billing_events", 1)
	// Its job is waiting: a repeat call queues no second one.
	call(t, client, payment)
	client.AssertDatabaseCount("jobs", 1)
	// The job is lost: a call within a quarter of an hour still counts on
	// it; one after queues it again.
	exec(t, client.Context(), `delete from jobs`)
	call(t, client, payment)
	client.AssertDatabaseCount("jobs", 0)
	client.Travel(16 * time.Minute)
	call(t, client, payment)
	client.AssertDatabaseCount("jobs", 1)
	client.Command("queue:work --queue=billing --stop-when-empty").AssertSuccessful()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the requeued job wasn't processed")
	}
	if n := count(t, client.Context(), `select count(*) from billing_events where processed < deliveries`); n != 0 {
		t.Errorf("%d calls not marked processed", n)
	}
	// Mollie calls again on a change (a refund): processed again. (The
	// receipt's mail waits on the mail queue.)
	call(t, client, payment)
	if n := count(t, client.Context(), `select count(*) from jobs where queue = 'billing'`); n != 1 {
		t.Errorf("%d billing jobs after a call about a change, want 1", n)
	}
}

// In the vat mode (BILLING_TAX_MODE=vat) the receipts carry the VAT of the
// buyer's country; the rest of the tests run under the small business rule.
func TestReceiptsCarryTheVATAndAreNumberedWithoutGaps(t *testing.T) {
	f, env := fakeMollie(t, map[string]string{"BILLING_TAX_MODE": "vat"})
	client := tests.NewCommitting(t, env)
	clockOf(f, client)
	s := stamp()
	people := []models.User{}
	for i := range 6 {
		people = append(people, person(t, client, fmt.Sprintf("receipt_%d_%d", s, i)))
	}
	t.Cleanup(func() {
		ctx := context.WithoutCancel(client.Context())
		for _, p := range people {
			forgetBilling(t, ctx, p.ID)
		}
	})
	payments := []string{}
	for i, p := range people {
		payment := upgrade(t, client, f, p, billing.Monthly)
		country := "DE"
		if i%2 == 1 {
			country = "AT"
		}
		_ = f.Pay(payment, molliefake.How{Method: "creditcard", Country: country})
		payments = append(payments, payment)
	}
	f.Pending()
	var wg sync.WaitGroup
	for _, payment := range payments {
		wg.Go(func() { client.NewBrowser().Post("/billing/webhook", url.Values{"id": {payment}}).AssertOK() })
	}
	wg.Wait()
	ids := []int64{}
	for _, p := range people {
		ids = append(ids, p.ID)
	}
	rows, err := db.From(client.Context()).QueryContext(client.Context(), `
		select number, vat_country, vat_rate_basis_points, net_cents, tax_cents, amount_cents from billing_receipts
		where user_id = any($1) order by number`, ids)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var numbers []int64
	for rows.Next() {
		var number, rate, net, tax, amount int64
		var country string
		if err := rows.Scan(&number, &country, &rate, &net, &tax, &amount); err != nil {
			t.Fatal(err)
		}
		numbers = append(numbers, number)
		want := map[string][3]int64{"DE": {1900, 93, 18}, "AT": {2000, 92, 19}}[country]
		if rate != want[0] || net != want[1] || tax != want[2] || amount != 111 {
			t.Errorf("receipt %d for %s: rate %d, net %d, tax %d of %d", number, country, rate, net, tax, amount)
		}
	}
	if len(numbers) != len(people) {
		t.Fatalf("%d receipts for %d payments", len(numbers), len(people))
	}
	// Gap-free: the receipts of these people, made at once, are the last
	// numbers handed out, one after the other.
	var last int64
	_ = db.From(client.Context()).QueryRowContext(client.Context(), `select last from billing_receipt_numbers`).Scan(&last)
	if numbers[len(numbers)-1]-numbers[0] != int64(len(numbers)-1) || numbers[len(numbers)-1] != last {
		t.Errorf("numbers %v, last handed out %d", numbers, last)
	}
}

func TestNobodyChangesTheirPlanFromTheBrowser(t *testing.T) {
	_, env := fakeMollie(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	var routes []listedRoute
	out := client.Command("route:list --json -v").AssertSuccessful().Stdout
	if err := json.Unmarshal([]byte(out), &routes); err != nil {
		t.Fatalf("route:list: %v", err)
	}
	forged := map[string]any{
		"plan": "paid", "Plan": "paid", "user": map[string]any{"plan": "paid"}, "status": "paid", "id": "tr_forged",
		"interval": "monthly", "presentation": "grid", "handle": "mara", "factsMin": 30, "hypeMax": 70, "aiMax": 85,
		"summaryLanguage": "en", "summaryLength": "what",
	}
	tried := 0
	for _, r := range routes {
		if strings.HasPrefix(r.URI, "/_") || r.URI == "/logout" {
			continue
		}
		path := strings.NewReplacer("{item}", "1", "{source}", "1", "{rule}", "1", "{handle}", "jonas",
			"{recommendation}", "1", "{comment}", "1", "{invite}", "1", "{token}", "x", "{code}", "x",
			"{report}", "1", "{label}", "1", "{entry}", "1", "{provider}", "github", "{user}", "1", "{hash}", "x",
			"{id}", "1").Replace(r.URI)
		for _, method := range r.Methods {
			as := client.ActingAs(&mara).WithoutRedirects()
			switch method {
			case http.MethodGet, http.MethodHead:
				as.Get(path + "?plan=paid&status=paid&payment=return")
			case http.MethodPost:
				as.PostJSON(path, forged)
				as.Post(path, url.Values{"plan": {"paid"}, "interval": {"yearly"}, "id": {"tr_forged"}})
			case http.MethodPut:
				as.PutJSON(path, forged)
			case http.MethodPatch:
				as.PatchJSON(path, forged)
			case http.MethodDelete:
				as.DeleteJSON(path, forged)
			}
			tried++
		}
		if planOf(t, client, mara.ID) != domain.PlanFree {
			t.Fatalf("%v %s changed the plan", r.Methods, r.URI)
		}
	}
	if tried < 50 {
		t.Errorf("tried %d routes; is route:list listing them?", tried)
	}
	client.AssertDatabaseCount("billing_subscriptions", 0)
}

func TestUsersPlanSetsAHandSetPlanThatWinsOverMollie(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	jonas := person(t, client, "jonas")
	subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})

	res := client.Command("users:plan mara paid")
	res.AssertFailed()
	if !strings.Contains(res.Stdout+res.Stderr, "Mollie subscription") {
		t.Errorf("the refusal must say why: %s %s", res.Stdout, res.Stderr)
	}
	client.Command("users:plan --force mara paid").AssertSuccessful()
	// The subscription ends and the period runs out; the hand-set plan wins.
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings")
	client.Travel(40 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the hand-set plan didn't win over Mollie")
	}
	client.Command("users:plan mara free").AssertSuccessful()
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("free didn't take the hand-set plan back")
	}
	// Until a date: the hourly check ends it.
	client.Command("users:plan --until " + date.Now(client.Context()).AddDate(0, 0, 3).Format(time.DateOnly) + " @jonas paid").AssertSuccessful()
	if planOf(t, client, jonas.ID) != domain.PlanPaid {
		t.Fatal("users:plan didn't set the paid plan")
	}
	client.Travel(4 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, jonas.ID) != domain.PlanFree {
		t.Fatal("the hand-set plan outlived its date")
	}
	client.Command("users:plan nobody paid").AssertFailed()
	client.Command("users:plan jonas gold").AssertFailed()
	client.Command("users:plan --until 2020-01-01 jonas paid").AssertFailed()
}

func TestTheHourlyCheckCatchesLostWebhooks(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	_, start, _, _, _ := f.Subscription(sub)

	// The renewal is paid, but its webhook never comes: the check finds it
	// once the paid period and the grace have run out.
	client.TravelTo(start.Add(time.Hour))
	if _, err := f.Renew(sub, true); err != nil {
		t.Fatal(err)
	}
	f.Pending()
	client.Travel(8 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the hourly check lost a paid renewal")
	}
	if n := count(t, client.Context(), `select count(*) from billing_receipts where user_id = $1`, mara.ID); n != 2 {
		t.Errorf("%d receipts, want 2", n)
	}
	// No renewal at all (Mollie stuck): past the period and the grace, the
	// subscription is cancelled and the plan free.
	client.Travel(31 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("still paid without a renewal past the grace")
	}
	if status, _, _, _, _ := f.Subscription(sub); status != "canceled" {
		t.Errorf("the subscription is %s", status)
	}
}

func TestTheHourlyCheckProcessesCallsWhoseJobWasLost(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	payment := upgrade(t, client, f, mara, billing.Monthly)
	_ = f.Pay(payment, molliefake.How{})
	f.Pending()
	exec(t, client.Context(), `insert into billing_events (id, provider, kind, received_at)
		values ($1, 'mollie', 'payment', $2)`, payment, date.Now(client.Context()).Add(-20*time.Minute))
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the lost call wasn't processed")
	}
	if n := count(t, client.Context(), `select count(*) from billing_events where id = $1 and processed >= deliveries`, payment); n != 1 {
		t.Error("the lost call isn't marked processed")
	}
}

func TestClosingAnAccountEndsItsSubscriptionsAtMollie(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	customerID := customerOf(t, client, mara.ID)
	// One the app never stored, and an open payment.
	_, _, _, _, mandate := f.Subscription(sub)
	unseen, err := newMollie(f).CreateSubscription(client.Context(), mollie.NewSubscription{CustomerID: customerID, MandateID: mandate,
		Amount: mollie.Money{Cents: 1111, Currency: "EUR"}, Interval: mollie.Yearly, StartDate: date.Now(client.Context()).AddDate(0, 2, 0), Description: "unseen"})
	if err != nil {
		t.Fatal(err)
	}
	open, _ := newMollie(f).CreateFirstPayment(client.Context(), mollie.NewFirstPayment{CustomerID: customerID,
		Amount: mollie.Money{Cents: 111, Currency: "EUR"}, Description: "x", RedirectURL: "http://x"})
	err = db.Transaction(client.Context(), func(ctx context.Context) error {
		_, err := db.Exec(ctx, `delete from users where id = $1`, mara.ID)
		return err
	})
	if err == nil {
		t.Fatal("deleting a person with billing rows must fail until billing.CloseAccount ran")
	}
	if err := billing.CloseAccount(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	if live := f.LiveSubscriptions(customerID); len(live) != 0 {
		t.Errorf("live at Mollie after closing: %v (unseen %s)", live, unseen.ID)
	}
	if f.PaymentStatus(open.ID) != "canceled" {
		t.Errorf("the open payment is %s", f.PaymentStatus(open.ID))
	}
	// The customer stays as a tombstone with its payments, for the books,
	// without the person.
	client.AssertDatabaseHas("billing_customers", db.Values{"user_id": nil, "provider_customer_id": customerID})
	if n := count(t, client.Context(), `select count(*) from billing_payments where user_id is null`); n != 1 {
		t.Errorf("%d payments kept without the person, want 1", n)
	}
	exec(t, client.Context(), `delete from users where id = $1`, mara.ID)
	client.AssertDatabaseHas("billing_receipts", db.Values{"user_id": nil})
	// The calls Mollie makes afterwards go through the tombstone: the
	// receipted payment stays, nothing is made.
	flush(t, client, f)
	if len(f.Refunds()) != 0 || len(f.LiveSubscriptions(customerID)) != 0 {
		t.Errorf("after the calls: refunds %v, live %v", f.Refunds(), f.LiveSubscriptions(customerID))
	}
}

func TestTheRecommendDialogSaysAgainThatNewOnesArePublic(t *testing.T) {
	client := tests.New(t)
	lea := person(t, client, "lea", paid)
	story := readableStory(t, client, lea, "A story")
	form := settingsForm(lea)
	form["recommendPublic"] = false
	client.ActingAs(&lea).PutJSON("/settings", form).AssertRedirect("/settings")
	exec(t, client.Context(), `update users set plan = 'free', plan_override = null where id = $1`, lea.ID)
	lea = reload(t, client, lea.ID)
	// "Again" is for people who really paid before, not for a setting.
	dialog := client.ActingAs(&lea).GetJSON("/items/" + strconvID(story) + "/recommendation").AssertOK().JSON[map[string]any]()
	if dialog["paid"] != false || dialog["wasPaid"] != false {
		t.Errorf("dialog without a billing history: %v", dialog)
	}
	exec(t, client.Context(), `insert into billing_receipts (number, user_id, provider, provider_payment_id, email, amount_cents,
		currency, net_cents, tax_cents, vat_rate_basis_points, vat_country, vat_evidence, interval, period_start, period_end,
		paid_at, created_at) values (999999, $1, 'mollie', 'tr_old', 'lea@example.com', 111, 'EUR', 93, 18, 1900, 'DE',
		'default', 'month', now() - interval '60 days', now() - interval '30 days', now() - interval '60 days', now())`, lea.ID)
	dialog = client.ActingAs(&lea).GetJSON("/items/" + strconvID(story) + "/recommendation").AssertOK().JSON[map[string]any]()
	if dialog["wasPaid"] != true {
		t.Errorf("dialog after a paid period: %v", dialog)
	}
	// On free, "only these people" can't become the default.
	jonas := person(t, client, "jonas")
	form = settingsForm(jonas)
	form["recommendPublic"] = false
	client.ActingAs(&jonas).PutJSON("/settings", form).AssertInvalid("recommendPublic")
}

func strconvID(id int64) string {
	return strconv.FormatInt(id, 10)
}

func withPresentation(user models.User, style string) map[string]any {
	form := settingsForm(user)
	form["presentation"] = style

	return form
}

// The whole way on the real billing queue: upgrade, use the paid features,
// cancel, drop back to free.
func TestSubscribeUsePaidFeaturesCancelAndDropBackToFree(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env, laraveltest.Queue("database"))
	clockOf(f, client)
	work := func() { client.Command("queue:work --queue=billing --stop-when-empty").AssertSuccessful() }
	lea := person(t, client, "lea")
	mara := person(t, client, "mara")
	befriend(t, client, lea, mara)
	source := streamSource(t, client, "Paid Source")
	follow(t, client, lea.ID, source, "filter")
	follow(t, client, mara.ID, source, "filter")
	story := addStory(t, client, fixtureStory{Source: source, Title: "A paid story", Facts: 80,
		Summaries: map[string]string{"en": "Summary"}})

	// Free: the dialog and the friends' feed are the free ones, the styles
	// are locked.
	reader := client.ActingAs(&lea)
	if reader.GetJSON("/items/" + strconvID(story) + "/recommendation").AssertOK().JSON[map[string]any]()["paid"] != false {
		t.Fatal("free must not offer recipients-only")
	}
	reader.PutJSON("/settings", withPresentation(lea, "grid")).AssertInvalid("presentation")
	reader.PutJSON("/settings", withPresentation(lea, "magazine")).AssertInvalid("presentation")

	// Upgrade: back from the checkout, the Upgrade buttons wait; the
	// webhook's job on the billing queue makes the subscription.
	payment := upgrade(t, client, f, lea, billing.Monthly)
	_ = f.Pay(payment, molliefake.How{})
	reader.Get("/settings?payment=return").AssertOK().AssertProp("billing.canUpgrade", false).AssertProp("billing.pending", true)
	flush(t, client, f)
	work()
	lea = reload(t, client, lea.ID)
	reader = client.ActingAs(&lea)
	if lea.CurrentPlan(client.Context()) != domain.PlanPaid {
		t.Fatal("not paid after the webhook")
	}

	// Paid features: a recipients-only recommendation, the friends' feed,
	// the two new styles and the higher agent cap.
	private := recommend(t, reader, recommendBody{ItemID: story, Friends: []string{"mara"}, Public: false})
	if private.Public {
		t.Fatal("paid must be able to send a recipients-only recommendation")
	}
	client.ActingAs(&mara).Get("/friends").AssertProp("paid", false)
	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Note: "for the feed"})
	reader.Get("/friends").AssertOK().AssertProp("paid", true).AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("feed", 1).Etc()
	})
	for _, style := range []string{"grid", "list", "mosaic", "list"} {
		reader.PutJSON("/settings", withPresentation(lea, style)).AssertRedirect("/settings")
		lea = reload(t, client, lea.ID)
		reader = client.ActingAs(&lea)
		reader.Get("/stream").AssertOK().AssertProp("presentation", style)
	}
	reader.PutJSON("/settings", withPresentation(lea, "magazine")).AssertInvalid("presentation")
	if got := reload(t, client, lea.ID).Entitlements(client.Context()).AgentMessagesPerDay; got != 100 {
		t.Errorf("paid agent cap %d, want 100", got)
	}

	// Cancel on our own page: still paid, and Settings says until when.
	reader.Get("/billing/cancel").AssertOK().AssertInertia("Billing/Cancel").AssertProp("subscription.cancelled", false)
	reader.Post("/billing/cancel", nil).AssertRedirect("/settings")
	work()
	if planOf(t, client, lea.ID) != domain.PlanPaid {
		t.Fatal("cancelling must keep the plan until the period ends")
	}
	settings := reader.Get("/settings").AssertProp("billing.subscription.cancelled", true)
	if settings.Prop[string]("billing.subscription.paidUntil") == "" {
		t.Error("Settings must say until when")
	}

	// The period ends: the hourly check on the billing queue drops the
	// plan to free, nothing broken.
	client.Travel(32 * 24 * time.Hour)
	if _, err := queue.Dispatch(client.Context(), billing.CheckSubscriptions{}); err != nil {
		t.Fatal(err)
	}
	work()
	lea = reload(t, client, lea.ID)
	reader = client.ActingAs(&lea)
	if lea.CurrentPlan(client.Context()) != domain.PlanFree {
		t.Fatal("still paid after the period ended")
	}
	// The earlier recipients-only recommendation keeps its audience; a new
	// one is public, and the dialog says so again.
	client.AssertDatabaseHas("recommendations", db.Values{"id": private.ID, "public": false})
	dialog := reader.GetJSON("/items/" + strconvID(story) + "/recommendation").AssertOK().JSON[map[string]any]()
	if dialog["paid"] != false || dialog["wasPaid"] != true {
		t.Errorf("dialog after the downgrade: %v", dialog)
	}
	again := recommend(t, reader, recommendBody{ItemID: story, Friends: []string{"mara"}, Public: false})
	if !again.Public {
		t.Error("a new recommendation on free must be public")
	}
	// The friends' feed is the teaser again.
	reader.Get("/friends").AssertOK().AssertProp("paid", false).AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("feed", 0).Etc()
	})
	// The stream falls back to Mosaic; the choice is kept for later.
	reader.Get("/stream").AssertOK().AssertProp("presentation", "mosaic")
	reader.Get("/settings").AssertProp("settings.presentation", "list").AssertProp("presentation", "mosaic")
	if s := reload(t, client, lea.ID).Settings.V; s.Presentation != domain.PresentationList {
		t.Errorf("the kept choice is %q", s.Presentation)
	}
	reader.PutJSON("/settings", withPresentation(lea, "list")).AssertRedirect("/settings")
	reader.PutJSON("/settings", withPresentation(lea, "grid")).AssertInvalid("presentation")
	if got := lea.Entitlements(client.Context()).AgentMessagesPerDay; got != 20 {
		t.Errorf("free agent cap %d, want 20", got)
	}
	reader.Get("/billing/cancel").AssertRedirect("/settings")
	// The receipt is listed in Settings.
	reader.Get("/settings").AssertInertiaMatches(func(props *webtest.JSON) { props.Count("billing.receipts", 1).Etc() })
}

func TestPaidPeopleGetTheHigherAgentCapFromTheNextMessage(t *testing.T) {
	claude := newFakeClaude(t, slices.Repeat([]func(string) any{reply(claudeMessage("end_turn", textBlock("Tell me more.")))}, 6)...)
	client := tests.New(t, claude.env("AGENT_DAILY_MESSAGES_FREE", "1", "AGENT_DAILY_MESSAGES_PAID", "3"))
	lea := person(t, client, "lea", paid)
	send := func(u models.User) *webtest.Response {
		return client.ActingAs(&u).From("/agent").PostJSON("/agent/messages", map[string]any{"text": "Less crypto"})
	}
	send(lea).AssertRedirectContains("/agent?conversation=")
	send(lea).AssertRedirectContains("/agent?conversation=")
	// Dropping back to free: the free cap applies from the next message.
	exec(t, client.Context(), `update users set plan = 'free', plan_override = null where id = $1`, lea.ID)
	lea = reload(t, client, lea.ID)
	send(lea).AssertInvalid("text")
	exec(t, client.Context(), `update users set plan = 'paid', plan_override = 'paid' where id = $1`, lea.ID)
	lea = reload(t, client, lea.ID)
	send(lea).AssertRedirectContains("/agent?conversation=")
	send(lea).AssertInvalid("text")
	if len(claude.requests) != 3 {
		t.Errorf("%d model calls, want 3", len(claude.requests))
	}
}

func TestTheOldAgentVariableStillSetsTheFreeCap(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"AGENT_DAILY_MESSAGES": "7"}))
	user := person(t, client, "kim")
	if got := user.Entitlements(client.Context()).AgentMessagesPerDay; got != 7 {
		t.Errorf("free cap %d, want 7 from AGENT_DAILY_MESSAGES", got)
	}
}

func TestTheAdminSeesPlansAndSubscriptions(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	admin := person(t, client, "boss", func(u *models.User) { u.IsAdmin = true })
	mara := person(t, client, "mara")
	person(t, client, "jonas", paid)
	subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})

	client.ActingAs(&mara).Get("/admin/people").AssertNotFound()
	res := client.ActingAs(&admin).Get("/admin/people").AssertOK().AssertInertia("Admin/People/Index").
		AssertProp("counts.paid", 2).AssertProp("counts.all", 3)
	people := res.Prop[[]map[string]any]("people")
	var row map[string]any
	for _, p := range people {
		if p["handle"] == "mara" {
			row = p
		}
	}
	if row == nil || row["plan"] != "paid" || row["subscriptionStatus"] != "active" || row["paidUntil"] == nil ||
		row["dashboardUrl"] != f.Base+"/dashboard/customers/"+f.Customers()[0] {
		t.Errorf("mara's row: %v", row)
	}
	client.ActingAs(&admin).Get("/admin/people?paid=1&handle=jo").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("people", 1).Etc()
	})
}

func TestTheAdminSeesThisYearsPaymentsToOtherEUCountries(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	admin := person(t, client, "boss", func(u *models.User) { u.IsAdmin = true })
	subscribe(t, client, f, person(t, client, "mara"), billing.Monthly, molliefake.How{Method: "creditcard", Country: "DE"})
	subscribe(t, client, f, person(t, client, "lea"), billing.Yearly, molliefake.How{Method: "creditcard", Country: "AT"})
	jonas := person(t, client, "jonas")
	refunded := upgrade(t, client, f, jonas, billing.Monthly)
	_ = f.Pay(refunded, molliefake.How{Method: "directdebit", Country: "NL"})
	flush(t, client, f)
	if err := f.Chargeback(refunded); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)

	// 1.11 (DE) + 11.11 (AT) in all; the Dutch payment was charged back.
	client.ActingAs(&admin).Get("/admin/people").AssertOK().
		AssertProp("years.years.0.year", date.Now(client.Context()).Year()).AssertProp("years.years.0.all.cents", 1222).
		AssertProp("years.years.0.abroad.cents", 1111).AssertProp("years.years.0.unknown.cents", 0).
		AssertProp("years.years.0.atMost.cents", 1111).AssertProp("years.years.1.all.cents", 0).
		AssertProp("years.smallBusiness", true)
	var country, mode string
	_ = db.From(client.Context()).QueryRowContext(client.Context(),
		`select vat_country, tax_mode from billing_payments where provider_payment_id = $1`, refunded).Scan(&country, &mode)
	if country != "NL" || mode != "small_business" {
		t.Errorf("the payment's evidence: %q in %q mode", country, mode)
	}
}

func checkBilling(t *testing.T, vars map[string]string, production bool) error {
	t.Helper()
	app := config.App{Env: config.Local, Key: "base64:test"}
	if production {
		app.Env = config.Production
	}

	return services.CheckBilling(config.NewEnv(vars), app)
}

func TestBillingSettingsAreCheckedAtStartup(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		prod bool
		want string
	}{
		"live key outside production": {map[string]string{"MOLLIE_API_KEY": "live_x"}, false, "live key"},
		"live key with a custom base": {map[string]string{"MOLLIE_API_KEY": "live_x", "MOLLIE_API_BASE": "http://x"}, true, "MOLLIE_API_BASE is set with a live key"},
		"custom base in production":   {map[string]string{"MOLLIE_API_KEY": "test_x", "MOLLIE_API_BASE": "http://x"}, true, "production talks to Mollie itself"},
		"halfway in production":       {map[string]string{"MOLLIE_API_KEY": "live_x"}, true, "set up halfway"},
		"a test key in production": {map[string]string{"MOLLIE_API_KEY": "test_x", "BILLING_BUSINESS_NAME": "x",
			"BILLING_BUSINESS_ADDRESS": "y", "BILLING_BUSINESS_TAX_NUMBER": "1"}, true, "not a live key"},
		"no seller in production": {map[string]string{"MOLLIE_API_KEY": "live_x", "BILLING_PRICE_MONTHLY": "4.90",
			"BILLING_PRICE_YEARLY": "49.00"}, true, "BILLING_BUSINESS_NAME"},
		"no tax number in production": {map[string]string{"MOLLIE_API_KEY": "live_x", "BILLING_BUSINESS_NAME": "x",
			"BILLING_BUSINESS_ADDRESS": "y"}, true, "BILLING_BUSINESS_TAX_NUMBER"},
		"an unknown tax mode": {map[string]string{"BILLING_TAX_MODE": "reverse"}, false, "BILLING_TAX_MODE"},
		"not a key":           {map[string]string{"MOLLIE_API_KEY": "access_x"}, false, "not a Mollie API key"},
		"not a price":         {map[string]string{"BILLING_PRICE_MONTHLY": "4,90"}, false, "BILLING_PRICE_MONTHLY"},
		"a price below":       {map[string]string{"BILLING_PRICE_YEARLY": "0.50"}, false, "BILLING_PRICE_YEARLY"},
	} {
		if err := checkBilling(t, c.env, c.prod); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error saying %q", name, err, c.want)
		}
	}
	for name, c := range map[string]struct {
		env  map[string]string
		prod bool
	}{
		"nothing": {map[string]string{}, true},
		"the fake in development": {map[string]string{"MOLLIE_API_KEY": "test_x", "MOLLIE_API_BASE": "http://x",
			"BILLING_PRICE_MONTHLY": "1.11", "BILLING_PRICE_YEARLY": "11.11"}, false},
		"all of it in production": {map[string]string{"MOLLIE_API_KEY": "live_x", "BILLING_PRICE_MONTHLY": "4.90",
			"BILLING_PRICE_YEARLY": "49.00", "BILLING_BUSINESS_NAME": "x", "BILLING_BUSINESS_ADDRESS": "y",
			"BILLING_BUSINESS_TAX_NUMBER": "12/345/67890"}, true},
		"the default prices and the vat mode in production": {map[string]string{"MOLLIE_API_KEY": "live_x",
			"BILLING_BUSINESS_NAME": "x", "BILLING_BUSINESS_ADDRESS": "y", "BILLING_BUSINESS_VAT_ID": "DE123",
			"BILLING_TAX_MODE": "vat"}, true},
	} {
		if err := checkBilling(t, c.env, c.prod); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Mollie is never asked while the app holds a transaction open: a slow
// Mollie must not hold database connections (or locks) while it answers.
func TestMollieIsNeverAskedInsideATransaction(t *testing.T) {
	f := molliefake.New()
	f.CancelableOpen = true
	var client *laraveltest.Client
	var mu sync.Mutex
	open, asked := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if client != nil && strings.HasPrefix(r.URL.Path, "/v2/") {
			n := count(t, context.WithoutCancel(client.Context()), `select count(*) from pg_stat_activity
				where datname = current_database() and state like 'idle in transaction%' and pid <> pg_backend_pid()`)
			mu.Lock()
			open, asked = max(open, n), asked+1
			mu.Unlock()
		}
		f.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	f.Base = server.URL
	client = tests.NewCommitting(t, laraveltest.Env(map[string]string{
		"MOLLIE_API_KEY": "test_feature", "MOLLIE_API_BASE": server.URL + "/v2",
		"BILLING_PRICE_MONTHLY": priceMonthly, "BILLING_PRICE_YEARLY": priceYearly,
	}))
	clockOf(f, client)
	mara := person(t, client, fmt.Sprintf("slow_%d", stamp()))
	t.Cleanup(func() { forgetBilling(t, context.WithoutCancel(client.Context()), mara.ID) })
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Put("/billing/interval", url.Values{"interval": {"yearly"}}).AssertRedirect("/settings")
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings")
	client.ActingAs(&mara).Delete("/billing/cancel").AssertRedirect("/settings")
	if err := billing.Sync(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	if asked < 10 || open != 0 {
		t.Errorf("Mollie was asked %d times, %d of them with a transaction open (subscription %s)", asked, open, sub)
	}
}
