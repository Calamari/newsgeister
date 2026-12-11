package feature_test

// Regression tests for the findings of the Mollie review (phase 6), each
// named for what must hold.

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/webtest"

	"app/billing"
	mollie "app/internal/billing"
	"app/internal/billing/molliefake"
	"app/internal/domain"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/tests"
)

// M-A: the plan ends when the paid period does, even while every sync of
// the person fails (a customer deleted in the dashboard, an outage).
func TestThePlanEndsOnTimeWhileMollieFails(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings")
	paidThrough := count(t, client.Context(), `select extract(epoch from plan_paid_through)::int from users where id = $1`, mara.ID)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("cancelling ended the paid period at once")
	}
	f.FailNextOn("GET /v2/customers/", 1_000_000)
	client.TravelTo(time.Unix(int64(paidThrough), 0).Add(-time.Minute))
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Error("the plan ended before the paid period did")
	}
	client.Travel(2 * time.Minute)
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("the paid period ended and every sync failed: the person must be on Free all the same")
	}
	client.Attempt(billing.CheckSubscriptions{})
	if cached := count(t, client.Context(), `select count(*) from users where id = $1 and plan = 'free'`, mara.ID); cached != 1 {
		t.Error("the hourly check didn't bring the cached plan up to date while Mollie failed")
	}
}

// M-A: billing switched off after launch: people keep Paid until what they
// paid for runs out, then drop to Free; the hourly check updates the cache
// without asking anyone.
func TestThePlanEndsOnTimeWithBillingSwitchedOff(t *testing.T) {
	client := tests.New(t)
	now := date.Now(client.Context())
	mara, lea := person(t, client, "mara"), person(t, client, "lea")
	exec(t, client.Context(), `update users set plan = 'paid', plan_paid_through = $2 where id = $1`, mara.ID, now.Add(-40*24*time.Hour))
	exec(t, client.Context(), `update users set plan = 'paid', plan_paid_through = $2 where id = $1`, lea.ID, now.Add(10*24*time.Hour))
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("billing off: the paid period ended 40 days ago and the person is still Paid")
	}
	if planOf(t, client, lea.ID) != domain.PlanPaid {
		t.Error("billing off: a person in a paid period lost the paid plan")
	}
	if n := count(t, client.Context(), `select count(*) from users where id = $1 and plan = 'free'`, mara.ID); n != 1 {
		t.Error("the hourly check didn't update the cached plan with billing off")
	}
	client.Travel(11 * 24 * time.Hour)
	if planOf(t, client, lea.ID) != domain.PlanFree {
		t.Error("billing off: the paid period ended and the person is still Paid")
	}
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if n := count(t, client.Context(), `select count(*) from users where plan = 'paid'`); n != 0 {
		t.Errorf("%d cached paid plans after every paid period ended", n)
	}
}

// hookedMollie is fakeMollie with a hook run before each API request
// reaches the fake: another tab's action can land in between.
func hookedMollie(t *testing.T, hook *atomic.Pointer[func(*http.Request)], more ...map[string]string) (*molliefake.Fake, laraveltest.Option) {
	t.Helper()
	f := molliefake.New()
	f.CancelableOpen = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := hook.Load(); h != nil {
			(*h)(r)
		}
		f.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	f.Base = server.URL
	vars := map[string]string{
		"MOLLIE_API_KEY": "test_feature", "MOLLIE_API_BASE": server.URL + "/v2",
		"BILLING_PRICE_MONTHLY": priceMonthly, "BILLING_PRICE_YEARLY": priceYearly,
	}
	for _, m := range more {
		maps.Copy(vars, m)
	}

	return f, laraveltest.Env(vars)
}

// once runs action the first time a request matches, before it reaches
// Mollie.
func once(hook *atomic.Pointer[func(*http.Request)], matches func(*http.Request) bool, action func()) {
	var fired atomic.Bool
	h := func(r *http.Request) {
		if matches(r) && fired.CompareAndSwap(false, true) {
			action()
		}
	}
	hook.Store(&h)
}

func isRequest(method, path string) func(*http.Request) bool {
	return func(r *http.Request) bool {
		return r.Method == method && strings.Contains(r.URL.Path, path)
	}
}

// M-B: a cancellation and a switch at the same moment, either first:
// nothing charges afterwards (the switch changes the subscription in
// place, which Mollie refuses once it is cancelled).
func TestACancellationDuringASwitchLeavesNothingCharging(t *testing.T) {
	for _, cancelFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "cancel first", false: "switch first"}[cancelFirst], func(t *testing.T) { cancelDuringSwitch(t, cancelFirst) })
	}
}

func cancelDuringSwitch(t *testing.T, cancelFirst bool) {
	{
		var hook atomic.Pointer[func(*http.Request)]
		f, env := hookedMollie(t, &hook)
		client := tests.New(t, env)
		clockOf(f, client)
		mara := person(t, client, "mara")
		subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
		customerID := customerOf(t, client, mara.ID)
		mara = reload(t, client, mara.ID)
		ctx := context.WithoutCancel(client.Context())
		var cancelErr, switchErr error
		if cancelFirst {
			// The other tab's Cancel lands just before the switch's change.
			once(&hook, isRequest(http.MethodPatch, "/subscriptions/"), func() { cancelErr = billing.Cancel(ctx, &mara) })
			switchErr = billing.SwitchInterval(ctx, &mara, billing.Yearly)
		} else {
			// The other tab's switch lands just before the cancellation.
			once(&hook, isRequest(http.MethodDelete, "/subscriptions/"), func() { switchErr = billing.SwitchInterval(ctx, &mara, billing.Yearly) })
			cancelErr = billing.Cancel(ctx, &mara)
		}
		hook.Store(nil)
		if cancelFirst && !errors.Is(switchErr, billing.ErrCancelled) {
			t.Errorf("the switch that lost to the cancellation said %v, want ErrCancelled", switchErr)
		}
		if live := f.LiveSubscriptions(customerID); len(live) != 0 || cancelErr != nil {
			t.Errorf("cancel first %v: the cancellation said %v, the switch %v; live at Mollie: %v", cancelFirst, cancelErr, switchErr, live)
		}
		if n := count(t, ctx, `select count(*) from billing_subscriptions where status in ('active', 'pending')`); n != 0 {
			t.Errorf("cancel first %v: %d live subscriptions stored", cancelFirst, n)
		}
	}
}

// M-B: a cancellation and a Keep at the same moment, either first: the
// cancellation wins, nothing charges.
func TestACancellationDuringAKeepLeavesNothingCharging(t *testing.T) {
	for _, cancelDuringKeep := range []bool{true, false} {
		t.Run(map[bool]string{true: "cancel during keep", false: "keep during cancel"}[cancelDuringKeep], func(t *testing.T) { keepRace(t, cancelDuringKeep) })
	}
}

func keepRace(t *testing.T, cancelDuringKeep bool) {
	{
		var hook atomic.Pointer[func(*http.Request)]
		f, env := hookedMollie(t, &hook)
		client := tests.New(t, env)
		clockOf(f, client)
		mara := person(t, client, "mara")
		subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
		customerID := customerOf(t, client, mara.ID)
		mara = reload(t, client, mara.ID)
		client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings")
		ctx := context.WithoutCancel(client.Context())
		var cancelErr, keepErr error
		if cancelDuringKeep {
			// Cancel lands while Keep makes the new subscription: Keep sees
			// the intent moved and ends what it made.
			once(&hook, isRequest(http.MethodPost, "/subscriptions"), func() { cancelErr = billing.Cancel(ctx, &mara) })
			keepErr = billing.Keep(ctx, &mara)
			if !errors.Is(keepErr, billing.ErrCancelled) {
				t.Errorf("Keep during a cancellation said %v, want ErrCancelled", keepErr)
			}
		} else {
			// Keep runs whole while Cancel reads the subscriptions: Cancel
			// finds what Keep made and ends it.
			once(&hook, isRequest(http.MethodGet, "/subscriptions"), func() { keepErr = billing.Keep(ctx, &mara) })
			cancelErr = billing.Cancel(ctx, &mara)
		}
		hook.Store(nil)
		if live := f.LiveSubscriptions(customerID); len(live) != 0 {
			t.Errorf("cancel during keep %v: cancel %v, keep %v; live at Mollie: %v", cancelDuringKeep, cancelErr, keepErr, live)
		}
		if planOf(t, client, mara.ID) != domain.PlanPaid {
			t.Error("the paid period ended with the cancellation")
		}
	}
}

// M-C: a slow Mollie: every action answers within its deadline with the
// app's own message, never the route's 503; the cancellation is stored the
// moment Mollie confirms it; what Mollie did is read back by a queued
// sync, so the stored rows are right afterwards.
func TestASlowMollieGetsAFriendlyAnswerInTime(t *testing.T) {
	f, env := fakeMollie(t, map[string]string{"MOLLIE_ACTION_TIMEOUT": "1s", "MOLLIE_INTERACTIVE_TIMEOUT": "900ms"})
	client := tests.New(t, env, laraveltest.Queue("database"))
	clockOf(f, client)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	payment := upgrade(t, client, f, mara, billing.Monthly)
	_ = f.Pay(payment, molliefake.How{})
	call(t, client, payment)
	client.Command("queue:work --queue=billing --stop-when-empty").AssertSuccessful()
	customerID := customerOf(t, client, mara.ID)
	sub := f.LiveSubscriptions(customerID)[0]
	mara = reload(t, client, mara.ID)

	// Each call takes 0.6 s: listing and cancelling take 1.2 s, past the
	// action's second.
	f.SetDelay(600 * time.Millisecond)
	began := time.Now()
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/billing/cancel").
		AssertFlash("toast", "Mollie didn't answer, so the cancellation may not have gone through. Try again in a moment.")
	if took := time.Since(began); took > 1500*time.Millisecond {
		t.Errorf("the answer took %s with a one-second deadline", took)
	}
	began = time.Now()
	client.ActingAs(&jonas).Post("/billing/checkout", url.Values{"interval": {"monthly"}}).AssertRedirect("/settings").
		AssertFlash("toast", "Mollie didn't answer, so the upgrade couldn't start. Nothing was charged. Try again in a moment.")
	if took := time.Since(began); took > 1500*time.Millisecond {
		t.Errorf("the upgrade's answer took %s", took)
	}
	time.Sleep(600 * time.Millisecond) // Mollie finishes the cancellation it was asked for.
	f.SetDelay(0)
	if live := f.LiveSubscriptions(customerID); len(live) != 0 {
		t.Fatalf("Mollie didn't cancel: %v", live)
	}
	// The queued sync reads it back.
	client.Command("queue:work --queue=billing --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseHas("billing_subscriptions", db.Values{"provider_subscription_id": sub, "status": "canceled"})

	// Fast enough: the cancellation is stored at once, before any sync.
	lea := person(t, client, "lea")
	payment = upgrade(t, client, f, lea, billing.Monthly)
	_ = f.Pay(payment, molliefake.How{})
	call(t, client, payment)
	client.Command("queue:work --queue=billing --stop-when-empty").AssertSuccessful()
	lea = reload(t, client, lea.ID)
	f.SetDelay(200 * time.Millisecond)
	client.ActingAs(&lea).Post("/billing/cancel", nil).AssertRedirect("/settings")
	client.AssertDatabaseHas("billing_subscriptions", db.Values{"provider_customer_id": customerOf(t, client, lea.ID),
		"status": "canceled", "ended_by": "person"})
	if n := count(t, client.Context(), `select count(*) from users where id = $1 and plan_paid_through > now() + interval '20 days'`, lea.ID); n != 1 {
		t.Error("the cancellation didn't keep the period paid for")
	}
}

// M-C: an upgrade that got no further than making the customer leaves no
// row behind for long.
func TestACustomerThatNeverGotToACheckoutIsForgotten(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	f.FailNextOn("POST /v2/payments", 2)
	client.ActingAs(&mara).Post("/billing/checkout", url.Values{"interval": {"monthly"}}).AssertRedirect("/settings")
	client.AssertDatabaseCount("billing_customers", 1)
	client.Travel(25 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	client.AssertDatabaseCount("billing_customers", 0)
	// The next upgrade makes a customer again and goes through.
	upgrade(t, client, f, mara, billing.Monthly)
}

// M-D: an account closed while a checkout is open in another tab (cards
// and iDEAL can't be cancelled): paying it afterwards is refunded in full
// and makes no subscription.
func TestPayingACheckoutAfterClosingTheAccountIsRefunded(t *testing.T) {
	f, env := fakeMollie(t)
	f.CancelableOpen = false
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	payment := upgrade(t, client, f, mara, billing.Monthly)
	customerID := customerOf(t, client, mara.ID)
	if err := billing.CloseAccount(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	exec(t, client.Context(), `delete from users where id = $1`, mara.ID)
	if err := f.Pay(payment, molliefake.How{}); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	if amount, refunded := f.PaymentAmount(payment); refunded != amount {
		t.Errorf("paid after closing: %d of %d refunded", refunded, amount)
	}
	if subs := f.Subscriptions(customerID); len(subs) != 0 {
		t.Errorf("a closed account got subscriptions: %v", subs)
	}
	client.AssertDatabaseHas("billing_duplicates", db.Values{"kind": "closed", "provider_object_id": payment, "user_id": nil})
	// A repeat call refunds nothing twice.
	call(t, client, payment)
	if n := len(f.Refunds()); n != 1 {
		t.Errorf("%d refunds, want 1", n)
	}
}

// M-D: a sync in flight when the account is closed: the subscription it
// makes after the first payment is ended again.
func TestASyncInFlightWhileClosingMakesNothingThatCharges(t *testing.T) {
	var hook atomic.Pointer[func(*http.Request)]
	f, env := hookedMollie(t, &hook)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	payment := upgrade(t, client, f, mara, billing.Monthly)
	customerID := customerOf(t, client, mara.ID)
	_ = f.Pay(payment, molliefake.How{})
	f.Pending()
	ctx := context.WithoutCancel(client.Context())
	once(&hook, isRequest(http.MethodPost, "/subscriptions"), func() {
		if err := billing.CloseAccount(ctx, mara.ID); err != nil {
			t.Error(err)
		}
	})
	_ = billing.Sync(ctx, mara.ID)
	hook.Store(nil)
	call(t, client, payment)
	if live := f.LiveSubscriptions(customerID); len(live) != 0 {
		t.Errorf("live after closing during a sync: %v", live)
	}
	if amount, refunded := f.PaymentAmount(payment); refunded != amount {
		t.Errorf("the first payment of a closed account: %d of %d refunded", refunded, amount)
	}
}

// Minor 1: coming back from the checkout queues one sync; the page's
// polling reads the stored rows only.
func TestComingBackFromTheCheckoutSyncsOnce(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	upgrade(t, client, f, mara, billing.Monthly)
	customerID := customerOf(t, client, mara.ID)
	before := f.RequestsLike("GET /v2/customers/" + customerID)
	for range 60 { // two minutes of polling
		client.ActingAs(&mara).Get("/settings?payment=return").AssertOK()
	}
	if n := f.RequestsLike("GET /v2/customers/"+customerID) - before; n > 3 {
		t.Errorf("%d Mollie reads for one person's wait, want one sync (3)", n)
	}
}

// Minor 2: the first payment charged back: Free at once with a live
// subscription past due; Settings offers paying it.
func TestFreeAndPastDueCanPayTheOpenPayment(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	first := f.Payments(customerOf(t, client, mara.ID))[0]
	if err := f.Chargeback(first); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/settings").AssertOK().AssertProp("plan", "free").
		AssertProp("billing.subscription.pastDue", true).AssertProp("billing.subscription.canChangeMethod", true)
	res := client.ActingAs(&mara).WithoutRedirects().Post("/billing/payment-method", nil).AssertStatus(http.StatusFound)
	makeup := strings.TrimPrefix(res.Header.Get("Location"), f.Base+"/checkout/")
	p, err := newMollie(f).Payment(client.Context(), makeup)
	if err != nil || p.Metadata.Purpose != mollie.PurposeMakeUp || p.Metadata.Subscription != sub || p.Amount.Cents != 111 {
		t.Fatalf("the open payment: %+v %v", p, err)
	}
}

// Minor 3: a subscription Mollie ended (the bank declined, a revoked
// mandate, suspended) shows a calm notice; a mandate gone bad under a
// live subscription says to change the payment method.
func TestASubscriptionMollieEndedIsExplained(t *testing.T) {
	for _, end := range []string{"cancel", "revoke", "suspend"} {
		t.Run(end, func(t *testing.T) { endedByMollie(t, end) })
	}
	t.Run("invalid mandate", mandateGoneBad)
}

func endedByMollie(t *testing.T, end string) {
	{
		f, env := fakeMollie(t)
		client := tests.New(t, env)
		clockOf(f, client)
		mara := person(t, client, "mara")
		sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
		_, _, _, _, mandate := f.Subscription(sub)
		var err error
		switch end {
		case "cancel":
			err = f.CancelAtMollie(sub)
		case "revoke":
			err = f.RevokeMandate(mandate)
		case "suspend":
			err = f.Suspend(sub)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := billing.Sync(client.Context(), mara.ID); err != nil {
			t.Fatal(err)
		}
		mara = reload(t, client, mara.ID)
		res := client.ActingAs(&mara).Get("/settings").AssertOK().AssertProp("billing.endedByBank", true)
		if res.Prop[bool]("billing.subscription.canKeep") {
			t.Errorf("%s: Keep offered for a subscription Mollie ended", end)
		}
		if live := f.LiveSubscriptions(customerOf(t, client, mara.ID)); len(live) != 0 {
			t.Errorf("%s: still live at Mollie: %v", end, live)
		}
	}
}

func mandateGoneBad(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	_, _, _, _, mandate := f.Subscription(sub)
	_ = f.InvalidateMandate(mandate)
	if err := billing.Sync(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/settings").AssertOK().AssertProp("billing.subscription.methodInvalid", true).
		AssertProp("billing.subscription.canChangeMethod", true).AssertProp("billing.endedByBank", false)
}

// Minor 4 (and M-D): the yearly totals come from the receipts, which stay
// when an account is closed; a payment without evidence of a country is
// shown apart and counted into the "at most" figure.
func TestTheYearlyTotalsSurviveClosingAnAccount(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	st := services.From(client.Context()).Store
	abroad := services.From(client.Context()).Billing.Tax.Rates.Abroad()
	mara, lea := person(t, client, "mara"), person(t, client, "lea")
	subscribe(t, client, f, mara, billing.Yearly, molliefake.How{Country: "AT"})
	subscribe(t, client, f, lea, billing.Monthly, molliefake.How{Method: "paypal"})
	y := store.BerlinYear(date.Now(client.Context()))
	before, err := st.BillingYearOf(client.Context(), y, abroad)
	if err != nil {
		t.Fatal(err)
	}
	if before.All.Cents != 1222 || before.Abroad.Cents != 1111 || before.Unknown.Cents != 111 || before.AtMost.Cents != 1222 {
		t.Errorf("the year: %+v", before)
	}
	if err := billing.CloseAccount(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	exec(t, client.Context(), `delete from users where id = $1`, mara.ID)
	after, _ := st.BillingYearOf(client.Context(), y, abroad)
	if after != before {
		t.Errorf("closing an account changed the year: %+v, was %+v", after, before)
	}
}

// Minor 4: the year runs from midnight to midnight in Berlin.
func TestTheYearEndsAtMidnightInBerlin(t *testing.T) {
	client := tests.New(t)
	st := services.From(client.Context()).Store
	// 23:30 UTC on 31 December is 00:30 on 1 January in Berlin.
	paid := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	exec(t, client.Context(), `insert into billing_receipts (number, provider, provider_payment_id, email, amount_cents, currency,
		net_cents, tax_cents, vat_rate_basis_points, tax_mode, vat_country, vat_evidence, interval, period_start, period_end, paid_at,
		created_at, mail_queued_at) values (1, 'mollie', 'tr_ny', 'x@example.com', 111, 'EUR', 111, 0, 0, 'small_business', 'DE',
		'card', 'month', $1, $1, $1, $1, $1)`, paid)
	y26, _ := st.BillingYearOf(client.Context(), 2026, nil)
	y27, _ := st.BillingYearOf(client.Context(), 2027, nil)
	if y26.All.Cents != 0 || y27.All.Cents != 111 {
		t.Errorf("a payment at 00:30 on 1 January in Berlin counted for 2026 (%d) and 2027 (%d)", y26.All.Cents, y27.All.Cents)
	}
}

// Minor 5: an id Mollie doesn't know is asked about once in ten minutes;
// a call about a known payment while its job waits queues no second job.
func TestAnUnknownIdIsAskedAboutOnceInTenMinutes(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	for range 5 {
		call(t, client, "tr_nosuchpayment")
	}
	if n := f.Requests("GET /v2/payments/tr_nosuchpayment"); n != 1 {
		t.Errorf("Mollie was asked %d times about an unknown id, want 1", n)
	}
	client.Travel(11 * time.Minute)
	call(t, client, "tr_nosuchpayment")
	if n := f.Requests("GET /v2/payments/tr_nosuchpayment"); n != 2 {
		t.Errorf("after ten minutes Mollie was asked %d times, want 2", n)
	}
}

// Minor 7: a chargeback of an older period while later renewals are paid
// shows for the admin (with the period) and on the person's receipts.
func TestAChargedBackOlderPeriodStaysVisible(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	admin := person(t, client, "boss", func(u *models.User) { u.IsAdmin = true })
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	first := f.Payments(customerOf(t, client, mara.ID))[0]
	_, start, _, _, _ := f.Subscription(sub)
	client.TravelTo(start.Add(time.Hour))
	if _, err := f.Renew(sub, true); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	if err := f.Chargeback(first); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	res := client.ActingAs(&admin).Get("/admin/people").AssertOK()
	var row map[string]any
	for _, p := range res.Prop[[]map[string]any]("people") {
		if p["handle"] == "mara" {
			row = p
		}
	}
	cb, _ := row["chargedBack"].(map[string]any)
	if cb == nil || cb["start"] == nil || cb["end"] == nil {
		t.Errorf("the admin sees no charged-back period: %v", row)
	}
	mara = reload(t, client, mara.ID)
	settings := client.ActingAs(&mara).Get("/settings").AssertOK()
	receipts := settings.Prop[[]map[string]any]("billing.receipts")
	if len(receipts) != 2 || receipts[1]["chargedBack"] != true || receipts[0]["chargedBack"] != false {
		t.Errorf("the receipts don't mark the period lost: %v", receipts)
	}
}

// Minor 8: a refund Mollie refuses is recorded for the admin and tried
// again until it goes through.
func TestAFailedRefundIsShownAndTriedAgain(t *testing.T) {
	f, env := fakeMollie(t)
	f.CancelableOpen = false
	client := tests.New(t, env)
	clockOf(f, client)
	admin := person(t, client, "boss", func(u *models.User) { u.IsAdmin = true })
	mara := person(t, client, "mara")
	payment := upgrade(t, client, f, mara, billing.Monthly)
	customerID := customerOf(t, client, mara.ID)
	if err := billing.CloseAccount(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.Pay(payment, molliefake.How{}); err != nil {
		t.Fatal(err)
	}
	f.FailNextOn("POST /v2/payments/"+payment+"/refunds", 1_000_000)
	f.Pending()
	// The job fails (Mollie calls again, and the job is retried).
	client.NewBrowser().Post("/billing/webhook", url.Values{"id": {payment}}).AssertStatus(http.StatusInternalServerError)
	client.ActingAs(&admin).Get("/admin/people").AssertOK().AssertProp("failedRefunds.0.paymentId", payment).
		AssertProp("failedRefunds.0.closed", true)
	f.FailNextOn("POST /v2/payments/"+payment+"/refunds", 0)
	client.Travel(2 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if amount, refunded := f.PaymentAmount(payment); refunded != amount {
		t.Errorf("the refund wasn't tried again: %d of %d", refunded, amount)
	}
	client.ActingAs(&admin).Get("/admin/people").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("failedRefunds", 0).Etc()
	})
	_ = customerID
}

// Minor 8: a duplicate's refund Mollie refuses is recorded for the admin
// and tried again by the hourly check, with a growing pause.
func TestAFailedDuplicateRefundIsTriedAgainHourly(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	f.CancelableOpen = false
	a := upgrade(t, client, f, mara, billing.Monthly)
	b := upgrade(t, client, f, mara, billing.Yearly)
	_ = f.Pay(a, molliefake.How{})
	flush(t, client, f)
	f.FailNextOn("POST /v2/payments/"+b+"/refunds", 1_000_000)
	_ = f.Pay(b, molliefake.How{})
	f.Pending()
	// The job fails (Mollie calls again, and the job is retried).
	client.NewBrowser().Post("/billing/webhook", url.Values{"id": {b}}).AssertStatus(http.StatusInternalServerError)
	if n := count(t, client.Context(), `select count(*) from billing_duplicates where refund_error is not null`); n != 1 {
		t.Fatalf("%d failed refunds recorded, want 1", n)
	}
	f.FailNextOn("POST /v2/payments/"+b+"/refunds", 0)
	client.Travel(2 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if amount, refunded := f.PaymentAmount(b); refunded != amount {
		t.Errorf("the refund wasn't tried again: %d of %d", refunded, amount)
	}
	client.AssertDatabaseHas("billing_duplicates", db.Values{"user_id": mara.ID, "provider_object_id": b, "refund_error": nil})
}

// Minor 8: a receipt whose mail wasn't queued (the process stopped after
// the commit) is mailed by the hourly check.
func TestAReceiptMailIsNeverLost(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	emails := mailtest.New(client)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	if n := len(emails.Queued[billing.ReceiptMail]()); n != 1 {
		t.Fatalf("%d receipt mails, want 1", n)
	}
	exec(t, client.Context(), `update billing_receipts set mail_queued_at = null`)
	client.Travel(20 * time.Minute)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if n := len(emails.Queued[billing.ReceiptMail]()); n != 2 {
		t.Errorf("%d receipt mails after the check, want the lost one again", n)
	}
	client.AssertDatabaseMissing("billing_receipts", db.Values{"mail_queued_at": nil})
}

// Minor 9: Mollie failing for some people doesn't fail the hourly check
// (failed_jobs stays empty); they are tried again later.
func TestTheHourlyCheckSucceedsWhileSomePeopleFail(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	f.FailNextOn("GET /v2/customers/", 1_000_000)
	for range 3 {
		client.Travel(25 * time.Hour)
		client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	}
	if n := count(t, client.Context(), `select sync_failures from billing_customers where user_id = $1`, mara.ID); n == 0 {
		t.Error("the failures weren't counted")
	}
}

// Minor 11: cancelling while a payment is owed doesn't promise the paid
// plan until a day that has passed.
func TestCancellingWhilePastDuePromisesNoDayInThePast(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	_, start, _, _, _ := f.Subscription(sub)
	client.TravelTo(start.Add(24 * time.Hour))
	_, _ = f.Renew(sub, false)
	flush(t, client, f)
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/billing/cancel").AssertOK().AssertProp("subscription.pastDue", true).
		AssertProp("subscription.paidAhead", false)
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings").
		AssertFlash("toast", "Your subscription is cancelled. Nothing more is charged.")
}

// Minor 12: an email change reaches Mollie even when its job's tries all
// failed: the hourly check catches the customer marked behind.
func TestAnEmailChangeReachesMollieAfterFailures(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	customerID := customerOf(t, client, mara.ID)
	f.FailNextOn("PATCH /v2/customers/", 1_000_000)
	exec(t, client.Context(), `update users set email = 'mara.new@example.com' where id = $1`, mara.ID)
	_ = billing.EmailChanged(client.Context(), mara.ID)
	client.AssertDatabaseHas("billing_customers", db.Values{"user_id": mara.ID, "email_sync_needed": true})
	f.FailNextOn("PATCH /v2/customers/", 0)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if got := f.CustomerEmail(customerID); got != "mara.new@example.com" {
		t.Errorf("Mollie has %q", got)
	}
	client.AssertDatabaseHas("billing_customers", db.Values{"user_id": mara.ID, "email_sync_needed": false})
}

// Nit: Keep continues the subscription the person had, never a second one
// the app ended as a duplicate and refunded.
func TestKeepNeverContinuesARefundedDuplicate(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	customerID := customerOf(t, client, mara.ID)
	_, start, _, _, mandate := f.Subscription(sub)
	// A second, newer, yearly one (made behind the app's back): the sync
	// ends it as a duplicate.
	dup, err := newMollie(f).CreateSubscription(client.Context(), mollie.NewSubscription{CustomerID: customerID, MandateID: mandate,
		Amount: mollie.Money{Cents: 1111, Currency: "EUR"}, Interval: mollie.Yearly, StartDate: start, Description: "second"})
	if err != nil {
		t.Fatal(err)
	}
	if err := billing.Sync(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("billing_duplicates", db.Values{"provider_object_id": dup.ID})
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings")
	client.ActingAs(&mara).Delete("/billing/cancel").AssertRedirect("/settings")
	live := f.LiveSubscriptions(customerID)
	if len(live) != 1 {
		t.Fatalf("live after Keep: %v", live)
	}
	if _, _, interval, amount, _ := f.Subscription(live[0]); interval != "1 month" || amount != 111 {
		t.Errorf("Keep continued %s at %d, want the monthly one", interval, amount)
	}
}

// Nit: users:plan --until a day lasts through that day in Berlin.
func TestAHandSetPlanUntilADayLastsThroughItInBerlin(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	client.Command("users:plan --until 2027-01-31 mara paid").AssertSuccessful()
	berlin, _ := time.LoadLocation("Europe/Berlin")
	client.TravelTo(time.Date(2027, 1, 31, 23, 59, 0, 0, berlin))
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Error("the plan ended before the day did in Berlin")
	}
	client.TravelTo(time.Date(2027, 2, 1, 0, 1, 0, 0, berlin))
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("the plan outlived its day")
	}
}
