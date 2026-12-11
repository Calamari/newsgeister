package billing_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"app/internal/billing"
	"app/internal/billing/molliefake"
)

func newFake(t *testing.T) (*molliefake.Fake, *billing.Mollie) {
	t.Helper()
	fake := molliefake.New()
	server := httptest.NewServer(fake.Handler())
	t.Cleanup(server.Close)
	fake.Base = server.URL

	return fake, billing.NewMollie(billing.MollieConfig{APIKey: "test_unit", APIBase: server.URL + "/v2", Timeout: 5 * time.Second})
}

func eur(cents int64) billing.Money { return billing.Money{Cents: cents, Currency: "EUR"} }

func TestMoneyParsesAndWritesMollieValues(t *testing.T) {
	for in, cents := range map[string]int64{"4.90": 490, "49": 4900, "0.01": 1, "12.5": 1250} {
		m, err := billing.ParseMoney(in, "EUR")
		if err != nil || m.Cents != cents {
			t.Fatalf("ParseMoney(%q) = %v, %v; want %d", in, m, err, cents)
		}
	}
	for _, bad := range []string{"", "-1.00", "1.234", "abc", "1,00"} {
		if _, err := billing.ParseMoney(bad, "EUR"); err == nil {
			t.Fatalf("ParseMoney(%q) took it", bad)
		}
	}
	if v := eur(490).Value(); v != "4.90" {
		t.Fatalf("Value = %q", v)
	}
}

func TestTheCustomerIsMadeOnceForAnIdempotencyKey(t *testing.T) {
	fake, client := newFake(t)
	ctx := context.Background()
	a, err := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 7, Email: "a@example.com", IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 7, Email: "a@example.com", IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != b.ID || len(fake.Customers()) != 1 {
		t.Fatalf("two customers: %v %v", a, b)
	}
	if a.DashboardURL == "" {
		t.Fatal("no dashboard link")
	}
	// The same key with other parameters is refused, as Mollie does.
	if _, err := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 7, Email: "b@example.com", IdempotencyKey: "k1"}); err == nil {
		t.Fatal("a reused key with other parameters went through")
	}
	if err := client.UpdateCustomerEmail(ctx, a.ID, "c@example.com"); err != nil || fake.CustomerEmail(a.ID) != "c@example.com" {
		t.Fatalf("email not updated: %v", err)
	}
}

func TestAFirstPaymentGivesAMandateAndASubscriptionCanBeMadeOnIt(t *testing.T) {
	fake, client := newFake(t)
	ctx := context.Background()
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1})
	p, err := client.CreateFirstPayment(ctx, billing.NewFirstPayment{
		CustomerID: c.ID, Amount: eur(490), Description: "Paid plan", RedirectURL: "http://app/settings",
		WebhookURL: "http://app/billing/webhook", Metadata: billing.Metadata{UserID: 1, Purpose: billing.PurposeUpgrade, Interval: billing.Monthly},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != billing.PaymentOpen || p.CheckoutURL == "" || p.SequenceType != "first" {
		t.Fatalf("payment: %+v", p)
	}
	if _, err := client.CreateSubscription(ctx, billing.NewSubscription{CustomerID: c.ID, Amount: eur(490), Interval: billing.Monthly,
		StartDate: time.Now().AddDate(0, 1, 0), Description: "x"}); err == nil {
		t.Fatal("a subscription without a mandate was made")
	}
	if err := fake.Pay(p.ID, molliefake.How{Method: "creditcard", Country: "AT"}); err != nil {
		t.Fatal(err)
	}
	if calls := fake.Pending(); len(calls) != 1 || calls[0].ID != p.ID || calls[0].URL != "http://app/billing/webhook" {
		t.Fatalf("webhook calls: %v", calls)
	}
	p, err = client.Payment(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != billing.PaymentPaid || p.MandateID == "" || p.CardCountry != "AT" || p.Metadata.Purpose != billing.PurposeUpgrade ||
		p.Metadata.Interval != billing.Monthly || p.Metadata.UserID != 1 || p.PaidAt == nil {
		t.Fatalf("paid payment: %+v", p)
	}
	mandates, err := client.Mandates(ctx, c.ID)
	if err != nil || len(mandates) != 1 || mandates[0].Summary != "Visa ••4242" || !mandates[0].Valid() {
		t.Fatalf("mandates: %+v, %v", mandates, err)
	}
	start := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	sub, err := client.CreateSubscription(ctx, billing.NewSubscription{CustomerID: c.ID, MandateID: p.MandateID, Amount: eur(4900),
		Interval: billing.Yearly, StartDate: start, Description: "Paid plan, yearly", Metadata: billing.Metadata{FirstPayment: p.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if sub.Interval != billing.Yearly || !sub.StartDate.Equal(start) || sub.Metadata.FirstPayment != p.ID || !sub.Live() {
		t.Fatalf("subscription: %+v", sub)
	}
	subs, err := client.Subscriptions(ctx, c.ID)
	if err != nil || len(subs) != 1 {
		t.Fatalf("subscriptions: %v %v", subs, err)
	}
	ended, err := client.CancelSubscription(ctx, c.ID, sub.ID)
	if err != nil || ended.Status != billing.SubscriptionCanceled {
		t.Fatalf("cancel: %+v %v", ended, err)
	}
	// Cancelling again answers with the ended subscription, not an error.
	if again, err := client.CancelSubscription(ctx, c.ID, sub.ID); err != nil || again.Status != billing.SubscriptionCanceled {
		t.Fatalf("cancel again: %+v %v", again, err)
	}
	if _, err := client.UpdateSubscription(ctx, c.ID, sub.ID, billing.SubscriptionUpdate{MandateID: p.MandateID}); err == nil {
		t.Fatal("a cancelled subscription was updated")
	}
}

func TestASubscriptionIsSwitchedInPlace(t *testing.T) {
	fake, client := newFake(t)
	ctx := context.Background()
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1})
	p, _ := client.CreateFirstPayment(ctx, billing.NewFirstPayment{CustomerID: c.ID, Amount: eur(400), Description: "First", RedirectURL: "http://app"})
	if err := fake.Pay(p.ID, molliefake.How{}); err != nil {
		t.Fatal(err)
	}
	start := day(2027, 2, 1).Truncate(24 * time.Hour)
	sub, err := client.CreateSubscription(ctx, billing.NewSubscription{CustomerID: c.ID, Amount: eur(400), Interval: billing.Monthly,
		StartDate: start, Description: "monthly"})
	if err != nil {
		t.Fatal(err)
	}
	later := start.AddDate(0, 1, 0)
	got, err := client.UpdateSubscription(ctx, c.ID, sub.ID, billing.SubscriptionUpdate{Amount: eur(4000), Interval: billing.Yearly,
		StartDate: &later, Description: "yearly"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != sub.ID || got.Interval != billing.Yearly || got.Amount != eur(4000) || !got.StartDate.Equal(later) || !got.Live() {
		t.Fatalf("switched: %+v", got)
	}
	if len(fake.Subscriptions(c.ID)) != 1 {
		t.Fatal("switching made a second subscription")
	}
	// A bad field changes nothing, as at Mollie.
	if _, err := client.UpdateSubscription(ctx, c.ID, sub.ID, billing.SubscriptionUpdate{Amount: eur(1), MandateID: "mdt_none"}); err == nil {
		t.Fatal("an unknown mandate was taken")
	}
	if _, _, _, amount, _ := fake.Subscription(sub.ID); amount != 4000 {
		t.Fatalf("a refused update changed the amount to %d", amount)
	}
}

func TestAZeroFirstPaymentIsForCardsAndPayPalOnly(t *testing.T) {
	fake, client := newFake(t)
	ctx := context.Background()
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1})
	first := func(cents int64, methods ...string) (billing.Payment, error) {
		return client.CreateFirstPayment(ctx, billing.NewFirstPayment{CustomerID: c.ID, Amount: eur(cents), Description: "Method",
			RedirectURL: "http://app", Methods: methods})
	}
	if _, err := first(0); err == nil {
		t.Fatal("a zero first payment for every method was taken")
	}
	if _, err := first(0, "creditcard", "ideal"); err == nil {
		t.Fatal("a zero first payment with iDEAL was taken")
	}
	if _, err := first(100, "directdebit"); err == nil {
		t.Fatal("SEPA Direct Debit was taken for a first payment")
	}
	p, err := first(0, "creditcard", "paypal")
	if err != nil {
		t.Fatal(err)
	}
	if err := fake.Pay(p.ID, molliefake.How{Method: "directdebit"}); err == nil {
		t.Fatal("a card-or-PayPal payment was paid by bank")
	}
	if err := fake.Pay(p.ID, molliefake.How{Method: "paypal"}); err != nil {
		t.Fatal(err)
	}
	got, _ := client.Payment(ctx, p.ID)
	if got.Status != billing.PaymentPaid || got.MandateID == "" || got.Amount.Cents != 0 {
		t.Fatalf("zero payment: %+v", got)
	}
}

func TestListsAreReadPageByPage(t *testing.T) {
	fake, client := newFake(t)
	fake.PageSize = 2
	ctx := context.Background()
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1})
	for range 5 {
		p, _ := client.CreateFirstPayment(ctx, billing.NewFirstPayment{CustomerID: c.ID, Amount: eur(400), Description: "First", RedirectURL: "http://app"})
		if err := fake.Pay(p.ID, molliefake.How{}); err != nil {
			t.Fatal(err)
		}
	}
	payments, err := client.CustomerPayments(ctx, c.ID, 250)
	if err != nil || len(payments) != 5 {
		t.Fatalf("payments over pages: %d %v", len(payments), err)
	}
	if few, _ := client.CustomerPayments(ctx, c.ID, 3); len(few) != 3 || few[0].ID != payments[0].ID {
		t.Fatalf("a limit over pages: %d", len(few))
	}
	mandates, err := client.Mandates(ctx, c.ID)
	if err != nil || len(mandates) != 5 {
		t.Fatalf("mandates over pages: %d %v", len(mandates), err)
	}
	for i := range 3 {
		if _, err := client.CreateSubscription(ctx, billing.NewSubscription{CustomerID: c.ID, Amount: eur(400), Interval: billing.Monthly,
			StartDate: day(2027, 1, 1), Description: "sub " + string(rune('a'+i))}); err != nil {
			t.Fatal(err)
		}
	}
	if subs, err := client.Subscriptions(ctx, c.ID); err != nil || len(subs) != 3 {
		t.Fatalf("subscriptions over pages: %d %v", len(subs), err)
	}
}

func TestIdempotencyKeysLastAnHourAndRefuseAConcurrentRepeat(t *testing.T) {
	fake, client := newFake(t)
	now := day(2027, 1, 1)
	fake.Now = func() time.Time { return now }
	ctx := context.Background()
	a, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1, IdempotencyKey: "k"})
	now = now.Add(59 * time.Minute)
	b, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1, IdempotencyKey: "k"})
	if a.ID != b.ID {
		t.Fatal("a key was forgotten within the hour")
	}
	now = now.Add(2 * time.Minute)
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1, IdempotencyKey: "k"})
	if c.ID == a.ID {
		t.Fatal("a key was kept past the hour")
	}
	// Two requests with one key at once: the second is refused while the
	// first is in flight (the client takes 409 as a reason to retry).
	fake.SetDelay(300 * time.Millisecond)
	statuses := make(chan int, 2)
	for i := range 2 {
		go func() {
			time.Sleep(time.Duration(i) * 100 * time.Millisecond)
			req, _ := http.NewRequest(http.MethodPost, fake.Base+"/v2/customers", strings.NewReader(`{}`))
			req.Header.Set("Authorization", "Bearer test_unit")
			req.Header.Set("Idempotency-Key", "same")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				statuses <- 0
				return
			}
			res.Body.Close()
			statuses <- res.StatusCode
		}()
	}
	got := []int{<-statuses, <-statuses}
	slices.Sort(got)
	if got[0] != http.StatusCreated || got[1] != http.StatusConflict {
		t.Fatalf("two requests with one key at once answered %v, want 201 and 409", got)
	}
}

func TestRefundsGoQueuedPendingRefunded(t *testing.T) {
	fake, client := newFake(t)
	now := day(2027, 1, 1)
	fake.Now = func() time.Time { return now }
	ctx := context.Background()
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1})
	p, _ := client.CreateFirstPayment(ctx, billing.NewFirstPayment{CustomerID: c.ID, Amount: eur(400), Description: "First", RedirectURL: "http://app"})
	_ = fake.Pay(p.ID, molliefake.How{})
	r, err := client.Refund(ctx, billing.NewRefund{PaymentID: p.ID, Amount: eur(400), Description: "back"})
	if err != nil || r.Status != "queued" {
		t.Fatalf("refund: %+v %v", r, err)
	}
	for _, step := range []struct {
		after time.Duration
		want  string
	}{{2 * time.Minute, "pending"}, {25 * time.Hour, "refunded"}} {
		now = now.Add(step.after)
		if got := fake.Refunds()[0].Status; got != step.want {
			t.Fatalf("after %s: %s, want %s", step.after, got, step.want)
		}
	}
}

func TestMollieCanEndASubscriptionOrAMandateOnItsSide(t *testing.T) {
	fake, client := newFake(t)
	ctx := context.Background()
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1})
	p, _ := client.CreateFirstPayment(ctx, billing.NewFirstPayment{CustomerID: c.ID, Amount: eur(400), Description: "First", RedirectURL: "http://app"})
	_ = fake.Pay(p.ID, molliefake.How{Method: "directdebit", Pending: true})
	if got, _ := client.Payment(ctx, p.ID); got.Status != billing.PaymentPending {
		t.Fatalf("a SEPA payment is %s, want pending", got.Status)
	}
	if err := fake.Settle(p.ID, true); err != nil {
		t.Fatal(err)
	}
	a, _ := client.CreateSubscription(ctx, billing.NewSubscription{CustomerID: c.ID, Amount: eur(400), Interval: billing.Monthly,
		StartDate: day(2027, 1, 1), Description: "a"})
	b, _ := client.CreateSubscription(ctx, billing.NewSubscription{CustomerID: c.ID, Amount: eur(400), Interval: billing.Monthly,
		StartDate: day(2027, 1, 1), Description: "b"})
	if err := fake.CancelAtMollie(a.ID); err != nil {
		t.Fatal(err)
	}
	renewal, err := fake.RenewPending(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := fake.Settle(renewal, false); err != nil {
		t.Fatal(err)
	}
	if err := fake.RevokeMandate(fake.Mandates(c.ID)[0]); err != nil {
		t.Fatal(err)
	}
	subs, _ := client.Subscriptions(ctx, c.ID)
	for _, s := range subs {
		if s.Live() || s.CanceledAt == nil {
			t.Fatalf("still live after Mollie ended it: %+v", s)
		}
	}
	mandates, _ := client.Mandates(ctx, c.ID)
	if mandates[0].Valid() {
		t.Fatal("a revoked mandate is valid")
	}
}

func TestRefundsChargebacksAndASEPAMandateReadBack(t *testing.T) {
	fake, client := newFake(t)
	ctx := context.Background()
	c, _ := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1})
	p, _ := client.CreateFirstPayment(ctx, billing.NewFirstPayment{CustomerID: c.ID, Amount: eur(1), Description: "Check", RedirectURL: "http://app"})
	if err := fake.Pay(p.ID, molliefake.How{Method: "directdebit", Country: "NL"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Refund(ctx, billing.NewRefund{PaymentID: p.ID, Amount: eur(1), Description: "Check"}); err != nil {
		t.Fatal(err)
	}
	p, _ = client.Payment(ctx, p.ID)
	if p.Refunded.Cents != 1 || p.Settled() || p.AccountCountry != "NL" {
		t.Fatalf("refunded payment: %+v", p)
	}
	mandates, _ := client.Mandates(ctx, c.ID)
	if len(mandates) != 1 || !strings.HasPrefix(mandates[0].Summary, "SEPA NL…") {
		t.Fatalf("mandates: %+v", mandates)
	}

	q, _ := client.CreateFirstPayment(ctx, billing.NewFirstPayment{CustomerID: c.ID, Amount: eur(490), Description: "Plan", RedirectURL: "http://app"})
	_ = fake.Pay(q.ID, molliefake.How{})
	_ = fake.Chargeback(q.ID)
	q, _ = client.Payment(ctx, q.ID)
	if q.ChargedBack.Cents != 490 || q.Settled() {
		t.Fatalf("charged back: %+v", q)
	}
	payments, err := client.CustomerPayments(ctx, c.ID, 10)
	if err != nil || len(payments) != 2 || payments[0].ID != q.ID {
		t.Fatalf("payments newest first: %+v %v", payments, err)
	}
}

func TestTheClientRetriesMollieErrorsAndReportsUnknownObjects(t *testing.T) {
	fake, client := newFake(t)
	ctx := context.Background()
	fake.FailNext(2)
	c, err := client.CreateCustomer(ctx, billing.NewCustomer{UserID: 1, IdempotencyKey: "retry"})
	if err != nil || c.ID == "" {
		t.Fatalf("not retried: %v", err)
	}
	if n := fake.Requests("POST /v2/customers"); n != 3 {
		t.Fatalf("requests = %d", n)
	}
	fake.FailNext(5)
	if _, err := client.Interactive().Payment(ctx, "tr_x"); err == nil {
		t.Fatal("no error")
	}
	fake.FailNext(0)
	if _, err := client.Payment(ctx, "tr_unknown"); !errors.Is(err, billing.ErrNotFound) {
		t.Fatalf("unknown payment: %v", err)
	}
	if _, err := client.Subscriptions(ctx, "cst_unknown"); !errors.Is(err, billing.ErrNotFound) {
		t.Fatalf("unknown customer: %v", err)
	}
	bad := billing.NewMollie(billing.MollieConfig{APIKey: "live_nope", APIBase: fake.Base + "/v2"})
	if _, err := bad.Payment(ctx, "tr_x"); err == nil {
		t.Fatal("the fake took a live key")
	}
}

func TestMandateSummariesGiveNoWholeNumberAway(t *testing.T) {
	for _, c := range []struct{ method, label, number, account, want string }{
		{"creditcard", "Mastercard", "5555", "", "Mastercard ••5555"},
		{"creditcard", "", "1234", "", "Card ••1234"},
		{"directdebit", "", "", "DE89 3704 0044 0532 0130 00", "SEPA DE…3000"},
		{"paypal", "", "", "", "PayPal"},
	} {
		if got := billing.MandateSummary(c.method, c.label, c.number, c.account); got != c.want {
			t.Fatalf("%s: %q, want %q", c.method, got, c.want)
		}
	}
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }

func paid(id string, at time.Time, cents int64, md billing.Metadata) billing.Payment {
	return billing.Payment{ID: id, Status: billing.PaymentPaid, Amount: eur(cents), CreatedAt: at, PaidAt: &at, Metadata: md}
}

const grace = 7 * 24 * time.Hour

func TestRenewalsContinueThePaidPeriod(t *testing.T) {
	first := paid("tr_1", day(2027, 1, 10), 490, billing.Metadata{Purpose: billing.PurposeUpgrade, Interval: billing.Monthly})
	sub := billing.Subscription{ID: "sub_1", Status: billing.SubscriptionActive, Interval: billing.Monthly, Metadata: billing.Metadata{FirstPayment: "tr_1"}}
	// The renewal is made two days late (Mollie's start date is a day,
	// SEPA takes time): the period still runs on from the first.
	renewal := paid("tr_2", day(2027, 2, 12), 490, billing.Metadata{})
	renewal.SubscriptionID = "sub_1"
	st := billing.StandingOf([]billing.Payment{renewal, first}, []billing.Subscription{sub}, day(2027, 2, 20), grace)
	if !st.PaidUntil.Equal(day(2027, 3, 10)) || !st.Paid || st.PastDueSince != nil {
		t.Fatalf("standing: %+v", st)
	}
	// With the subscription live, the plan stays paid through the grace
	// after the period while the next renewal is on its way.
	st = billing.StandingOf([]billing.Payment{renewal, first}, []billing.Subscription{sub}, day(2027, 3, 15), grace)
	if !st.Paid || st.CancelNow || !st.PaidThrough.Equal(day(2027, 3, 17)) {
		t.Fatalf("on its way: %+v", st)
	}
	// No renewal by the end of the grace: past due and cancelled.
	st = billing.StandingOf([]billing.Payment{renewal, first}, []billing.Subscription{sub}, day(2027, 3, 18), grace)
	if st.Paid || !st.CancelNow {
		t.Fatalf("lost renewal: %+v", st)
	}
	// Cancelled: paid until the period's end, then free.
	sub.Status = billing.SubscriptionCanceled
	st = billing.StandingOf([]billing.Payment{renewal, first}, []billing.Subscription{sub}, day(2027, 3, 9), grace)
	if !st.Paid || st.CancelNow || !st.PaidThrough.Equal(day(2027, 3, 10)) {
		t.Fatalf("cancelled: %+v", st)
	}
	if st = billing.StandingOf([]billing.Payment{renewal, first}, []billing.Subscription{sub}, day(2027, 3, 11), grace); st.Paid {
		t.Fatalf("cancelled after the period: %+v", st)
	}
}

func TestAFailedRenewalOrAChargebackIsPastDueForTheGrace(t *testing.T) {
	first := paid("tr_1", day(2027, 1, 10), 490, billing.Metadata{Purpose: billing.PurposeUpgrade, Interval: billing.Monthly})
	sub := billing.Subscription{ID: "sub_1", Status: billing.SubscriptionActive, Interval: billing.Monthly, Metadata: billing.Metadata{FirstPayment: "tr_1"}}
	failedAt := day(2027, 2, 10)
	failed := billing.Payment{ID: "tr_2", SubscriptionID: "sub_1", Status: billing.PaymentFailed, Amount: eur(490), CreatedAt: failedAt, FailedAt: &failedAt}
	payments := []billing.Payment{first, failed}
	st := billing.StandingOf(payments, []billing.Subscription{sub}, day(2027, 2, 12), grace)
	if !st.Paid || st.PastDueSince == nil || !st.GraceEnds.Equal(day(2027, 2, 17)) || st.CancelNow {
		t.Fatalf("in the grace: %+v", st)
	}
	if st = billing.StandingOf(payments, []billing.Subscription{sub}, day(2027, 2, 17), grace); st.Paid || !st.CancelNow {
		t.Fatalf("after the grace: %+v", st)
	}
	// A make-up payment with a new method within the grace: paid again,
	// on the same billing dates.
	makeup := paid("tr_3", day(2027, 2, 14), 490, billing.Metadata{Purpose: billing.PurposeMakeUp, Subscription: "sub_1", Interval: billing.Monthly})
	st = billing.StandingOf(append(payments, makeup), []billing.Subscription{sub}, day(2027, 2, 20), grace)
	if !st.Paid || st.PastDueSince != nil || !st.PaidUntil.Equal(day(2027, 3, 10)) {
		t.Fatalf("made up: %+v", st)
	}
	// A chargeback of the renewal takes its period away and is past due.
	renewal := paid("tr_2", day(2027, 2, 10), 490, billing.Metadata{})
	renewal.SubscriptionID = "sub_1"
	renewal.ChargedBack = eur(490)
	back := day(2027, 2, 25)
	renewal.ChargedBackAt = &back
	st = billing.StandingOf([]billing.Payment{first, renewal}, []billing.Subscription{sub}, day(2027, 2, 26), grace)
	if !st.Paid || st.PastDueSince == nil || !st.PastDueSince.Equal(back) || !st.PaidUntil.Equal(day(2027, 2, 10)) {
		t.Fatalf("charged back: %+v", st)
	}
	// A pending SEPA renewal isn't owed yet.
	pending := billing.Payment{ID: "tr_4", SubscriptionID: "sub_1", Status: billing.PaymentPending, Amount: eur(490), CreatedAt: day(2027, 2, 10)}
	if st = billing.StandingOf([]billing.Payment{first, pending}, []billing.Subscription{sub}, day(2027, 2, 15), grace); st.PastDueSince != nil || !st.Paid {
		t.Fatalf("pending: %+v", st)
	}
}

func TestRefundsEndPaidOnlyWhenNoPaidPeriodIsLeft(t *testing.T) {
	first := paid("tr_1", day(2027, 1, 10), 490, billing.Metadata{Purpose: billing.PurposeUpgrade, Interval: billing.Monthly})
	dup := paid("tr_2", day(2027, 1, 10).Add(time.Minute), 490, billing.Metadata{Purpose: billing.PurposeUpgrade, Interval: billing.Monthly})
	dup.Refunded = eur(490)
	method := paid("tr_3", day(2027, 1, 20), 1, billing.Metadata{Purpose: billing.PurposeMethod})
	st := billing.StandingOf([]billing.Payment{first, dup, method}, nil, day(2027, 1, 21), grace)
	if !st.Paid || !st.PaidUntil.Equal(day(2027, 2, 10)) || len(st.Periods) != 1 {
		t.Fatalf("a refunded duplicate or a method check changed the period: %+v", st)
	}
	first.Refunded = eur(490)
	if st = billing.StandingOf([]billing.Payment{first, dup}, nil, day(2027, 1, 21), grace); st.Paid || st.PaidUntil != nil {
		t.Fatalf("the only payment refunded: %+v", st)
	}
	// A yearly payment pays for a year.
	yearly := paid("tr_9", day(2027, 1, 10), 4900, billing.Metadata{Purpose: billing.PurposeUpgrade, Interval: billing.Yearly})
	if st = billing.StandingOf([]billing.Payment{yearly}, nil, day(2027, 12, 1), grace); !st.PaidUntil.Equal(day(2028, 1, 10)) {
		t.Fatalf("yearly: %+v", st)
	}
}

func TestTheSmallBusinessRuleChargesNoVATButKeepsTheCountry(t *testing.T) {
	tax := billing.Tax{Mode: billing.TaxSmallBusiness, Rates: billing.DefaultVATRates()}
	v := tax.For(billing.Payment{Amount: eur(400), CardCountry: "AT"})
	if v.Mode != billing.TaxSmallBusiness || v.Country != "AT" || v.Evidence != "card" || v.RateBasisPoints != 0 ||
		v.Net.Cents != 400 || v.Tax.Cents != 0 {
		t.Fatalf("small business: %+v", v)
	}
	tax.Mode = billing.TaxVAT
	if v = tax.For(billing.Payment{Amount: eur(400), CardCountry: "AT"}); v.Mode != billing.TaxVAT || v.Tax.Cents != 67 || v.Net.Cents != 333 {
		t.Fatalf("vat: %+v", v)
	}
	if m, err := billing.ParseTaxMode("vat"); err != nil || m != billing.TaxVAT {
		t.Fatal("ParseTaxMode vat")
	}
	if _, err := billing.ParseTaxMode("Kleinunternehmer"); err == nil {
		t.Fatal("an unknown mode was taken")
	}
	if abroad := billing.DefaultVATRates().Abroad(); slices.Contains(abroad, "DE") || !slices.Contains(abroad, "AT") || len(abroad) != 26 {
		t.Fatalf("abroad: %v", abroad)
	}
}

func TestVATFollowsTheBestCountryEvidence(t *testing.T) {
	rates := billing.DefaultVATRates()
	p := billing.Payment{Amount: eur(490)}
	v := rates.For(p)
	if v.Country != "DE" || v.Evidence != "default" || v.RateBasisPoints != 1900 || v.Net.Cents != 412 || v.Tax.Cents != 78 {
		t.Fatalf("default: %+v", v)
	}
	p.CardCountry, p.DetectedCountry = "at", "NL"
	if v = rates.For(p); v.Country != "AT" || v.Evidence != "card" || v.RateBasisPoints != 2000 || v.Net.Cents != 408 || v.Tax.Cents != 82 {
		t.Fatalf("card: %+v", v)
	}
	p.BillingCountry = "FI"
	if v = rates.For(p); v.Country != "FI" || v.Evidence != "billing" || v.RateBasisPoints != 2550 {
		t.Fatalf("billing address: %+v", v)
	}
	if v = rates.For(billing.Payment{Amount: eur(490), CardCountry: "US"}); v.RateBasisPoints != 1900 {
		t.Fatalf("outside the table: %+v", v)
	}
	if billing.FormatRate(1900) != "19 %" || billing.FormatRate(2550) != "25.5 %" {
		t.Fatal("FormatRate")
	}
	if _, err := billing.ParseVATRates([]byte(`{"default":"XX","rates":{"DE":1900}}`)); err == nil {
		t.Fatal("a default without a rate was taken")
	}
}
