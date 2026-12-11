package feature_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/billing"
	stripeapi "app/internal/billing"
	"app/internal/billing/stripefake"
	"app/internal/domain"
	"app/models"
	"app/tests"
)

const webhookSecret = "whsec_test_feature"

// fakeStripe is a Stripe account in memory (stripefake) and the settings
// that point the app at it. Tests never reach Stripe.
func fakeStripe(t *testing.T) (*stripefake.Fake, laraveltest.Option) {
	t.Helper()
	f := stripefake.New(
		stripefake.Price{ID: "price_month", Amount: 111, Currency: "eur", Interval: "month", TaxBehavior: "inclusive"},
		stripefake.Price{ID: "price_year", Amount: 1111, Currency: "eur", Interval: "year", TaxBehavior: "inclusive"},
	)
	f.WebhookSecret = webhookSecret
	server := httptest.NewServer(f.Handler())
	t.Cleanup(server.Close)
	f.Base = server.URL

	return f, laraveltest.Env(map[string]string{
		"STRIPE_SECRET":         "sk_test_feature",
		"STRIPE_WEBHOOK_SECRET": webhookSecret,
		"STRIPE_PRICE_MONTHLY":  "price_month",
		"STRIPE_PRICE_YEARLY":   "price_year",
		"STRIPE_API_BASE":       server.URL,
		"STRIPE_TERMS_CONSENT":  "true",
	})
}

// deliver posts events to the webhook as Stripe would, signed.
func deliver(t *testing.T, client *laraveltest.Client, f *stripefake.Fake, events ...stripefake.Event) {
	t.Helper()
	for _, e := range events {
		client.NewBrowser().WithHeader("Stripe-Signature", f.Sign(e.Payload)).
			PostBody("/stripe/webhook", "application/json", e.Payload).AssertOK()
	}
}

// flush delivers the events the fake made since the last flush.
func flush(t *testing.T, client *laraveltest.Client, f *stripefake.Fake) []stripefake.Event {
	t.Helper()
	events, err := f.Flush()
	if err != nil {
		t.Fatal(err)
	}
	deliver(t, client, f, events...)

	return events
}

// subscribe goes through Checkout as the person and returns the new
// subscription's id; the events are delivered when deliverEvents is set.
func subscribe(t *testing.T, client *laraveltest.Client, f *stripefake.Fake, user models.User, interval string) string {
	t.Helper()
	res := client.ActingAs(&user).WithoutRedirects().Post("/billing/checkout", url.Values{"interval": {interval}})
	res.AssertStatus(http.StatusFound)
	if loc := res.Header.Get("Location"); !strings.HasPrefix(loc, f.Base+"/checkout/") {
		t.Fatalf("checkout went to %q, want the fake's Checkout page", loc)
	}
	sub, err := f.Complete(f.LastSession())
	if err != nil {
		t.Fatal(err)
	}

	return sub
}

func planOf(t *testing.T, client *laraveltest.Client, id int64) domain.Plan {
	t.Helper()
	u, err := model.Find[models.User](client.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return u.CurrentPlan()
}

func reload(t *testing.T, client *laraveltest.Client, id int64) models.User {
	t.Helper()
	u, err := model.Find[models.User](client.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

func TestBillingIsOffWithoutKeys(t *testing.T) {
	client := tests.New(t)
	user := person(t, client, "nokeys")
	client.ActingAs(&user).Get("/settings").AssertOK().
		AssertProp("billing.enabled", false).AssertProp("plan", "free")
	client.ActingAs(&user).Post("/billing/checkout", url.Values{"interval": {"monthly"}}).AssertRedirect("/settings")
	client.ActingAs(&user).Post("/billing/portal", nil).AssertRedirect("/settings")
	client.ActingAs(&user).Get("/billing/cancel").AssertRedirect("/settings")
	payload := []byte(`{"id":"evt_1","object":"event","type":"invoice.paid","data":{"object":{"customer":"cus_1"}}}`)
	client.WithHeader("Stripe-Signature", "t=1,v1=00").PostBody("/stripe/webhook", "application/json", payload).AssertNotFound()
	client.AssertDatabaseCount("billing_customers", 0).AssertDatabaseCount("stripe_events", 0)
}

func TestCheckoutIsForTheSignedInPersonWithOneCustomer(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")

	client.Post("/billing/checkout", url.Values{"interval": {"monthly"}}).AssertRedirect("/login")
	for range 2 {
		res := client.ActingAs(&mara).WithoutRedirects().Post("/billing/checkout", url.Values{"interval": {"yearly"}})
		res.AssertStatus(http.StatusFound).AssertHeaderContains("Location", f.Base+"/checkout/cs_test_")
	}
	client.ActingAs(&mara).WithHeader("X-Inertia", "true").Post("/billing/checkout", url.Values{"interval": {"monthly"}}).
		AssertConflict().AssertHeaderContains("X-Inertia-Location", f.Base+"/checkout/")
	client.ActingAs(&mara).Post("/billing/checkout", url.Values{"interval": {"weekly"}}).AssertInvalid("interval")

	if got := f.Customers(); len(got) != 1 {
		t.Fatalf("made %d Stripe customers for one person, want 1", len(got))
	}
	client.AssertDatabaseHas("billing_customers", db.Values{"user_id": mara.ID, "stripe_customer_id": f.Customers()[0]})
	params := f.CheckoutParams()
	if len(params) != 3 {
		t.Fatalf("%d Checkout sessions", len(params))
	}
	for _, p := range params {
		if p.Get("client_reference_id") != strconvID(mara.ID) || p.Get("customer") != f.Customers()[0] {
			t.Errorf("session for %s / %s", p.Get("client_reference_id"), p.Get("customer"))
		}
		if p.Get("automatic_tax[enabled]") != "true" || p.Get("billing_address_collection") != "required" ||
			p.Get("tax_id_collection[enabled]") != "true" || p.Get("consent_collection[terms_of_service]") != "required" ||
			!strings.Contains(p.Get("custom_text[submit][message]"), "starts right away") {
			t.Errorf("Checkout lacks tax, address, tax ID, consent or the start line: %v", p)
		}
		if !strings.HasSuffix(p.Get("success_url"), "/settings?checkout=done#plan") ||
			!strings.HasSuffix(p.Get("cancel_url"), "/settings?checkout=cancelled#plan") {
			t.Errorf("return URLs %s, %s", p.Get("success_url"), p.Get("cancel_url"))
		}
	}
	if params[0].Get("line_items[0][price]") != "price_year" || params[2].Get("line_items[0][price]") != "price_month" {
		t.Error("the interval picks the configured price")
	}
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("starting Checkout must not change the plan")
	}
}

func TestTheUpgradeWaitsForTheWebhook(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly)
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("paying in Checkout alone changed the plan; only the webhook may")
	}
	flush(t, client, f)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the webhook didn't upgrade")
	}
	mara = reload(t, client, mara.ID)
	client.ActingAs(&mara).Get("/settings").AssertOK().
		AssertProp("plan", "paid").
		AssertProp("billing.subscription.status", "active").
		AssertProp("billing.subscription.interval", "month").
		AssertProp("billing.subscription.cancelling", false).
		AssertProp("billing.canManage", true).
		AssertProp("billing.prices.monthly.amount", 111).
		AssertProp("billing.prices.yearly.amount", 1111)

	// A second Checkout is refused while the subscription runs.
	client.ActingAs(&mara).Post("/billing/checkout", url.Values{"interval": {"yearly"}}).AssertRedirect("/settings")
	if n := len(f.CheckoutParams()); n != 1 {
		t.Errorf("%d Checkout sessions, want the first only", n)
	}
	// The portal opens for the person's own customer.
	client.ActingAs(&mara).WithoutRedirects().Post("/billing/portal", nil).
		AssertStatus(http.StatusFound).AssertHeaderContains("Location", f.Base+"/portal/"+f.Customers()[0])
}

func TestTheWebhookRefusesEverythingButStripesSignature(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly)
	events, err := f.Flush()
	if err != nil {
		t.Fatal(err)
	}
	payload := events[0].Payload
	for name, header := range map[string]string{
		"missing":       "",
		"invalid":       "t=1700000000,v1=deadbeef",
		"other secret":  stripeapi.Sign(payload, "whsec_other", time.Now()),
		"too old":       stripeapi.Sign(payload, webhookSecret, time.Now().Add(-6*time.Minute)),
		"other payload": stripeapi.Sign([]byte(`{"id":"evt_x","object":"event","type":"invoice.paid"}`), webhookSecret, time.Now()),
	} {
		req := client.NewBrowser()
		if header != "" {
			req = req.WithHeader("Stripe-Signature", header)
		}
		if res := req.PostBody("/stripe/webhook", "application/json", payload); res.Status != http.StatusBadRequest {
			t.Errorf("%s signature: answered %d, want 400", name, res.Status)
		}
	}
	client.AssertDatabaseCount("stripe_events", 0)
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("an unsigned event changed the plan")
	}
	deliver(t, client, f, events...)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the signed events didn't upgrade")
	}
}

func TestAReplayedEventIsProcessedOnce(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly)
	events, _ := f.Flush()
	deliver(t, client, f, events[0])
	reads := f.Requests("GET /v1/subscriptions")
	deliver(t, client, f, events[0], events[0])
	if got := f.Requests("GET /v1/subscriptions"); got != reads {
		t.Errorf("a replayed event read Stripe again (%d → %d reads)", reads, got)
	}
	client.AssertDatabaseCount("stripe_events", 1)
	var processed *time.Time
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select processed_at from stripe_events where id = $1`, events[0].ID).Scan(&processed); err != nil || processed == nil {
		t.Errorf("the event isn't marked processed: %v", err)
	}
	// Events the app doesn't subscribe to are answered and ignored.
	other := []byte(`{"id":"evt_other","object":"event","type":"charge.refunded","data":{"object":{"customer":"` + f.Customers()[0] + `"}}}`)
	deliver(t, client, f, stripefake.Event{ID: "evt_other", Type: "charge.refunded", Payload: other})
	client.AssertDatabaseCount("stripe_events", 1)
}

func TestARepeatedDeliveryQueuesAgainUnlessItsJobIsWaiting(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env, laraveltest.Queue("database"))
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly)
	events, _ := f.Flush()
	paid := events[len(events)-1]
	deliver(t, client, f, paid)
	client.AssertDatabaseCount("jobs", 1).AssertDatabaseCount("stripe_events", 1)
	// Its job is waiting: a repeat delivery queues no second one.
	deliver(t, client, f, paid)
	client.AssertDatabaseCount("jobs", 1)
	// The job is lost: the next delivery queues it again at once.
	exec(t, client.Context(), `delete from jobs`)
	deliver(t, client, f, paid)
	client.AssertDatabaseCount("jobs", 1)
	client.Command("queue:work --queue=billing --stop-when-empty").AssertSuccessful()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the requeued job wasn't processed")
	}
	reads := f.Requests("GET /v1/subscriptions")
	deliver(t, client, f, paid)
	client.AssertDatabaseCount("jobs", 0)
	if f.Requests("GET /v1/subscriptions") != reads {
		t.Error("a processed event was queued again")
	}
}

func TestEventsOutOfOrderLeaveStripesLatestState(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly)
	created, _ := f.Flush()
	if err := f.CancelAtPeriodEnd(sub); err != nil {
		t.Fatal(err)
	}
	if err := f.EndPeriod(sub); err != nil {
		t.Fatal(err)
	}
	ended, _ := f.Flush()

	// The deletion arrives first, then the creation, then the update
	// that set the cancellation: each reads Stripe, which says canceled.
	deliver(t, client, f, ended[len(ended)-1])
	deliver(t, client, f, created...)
	deliver(t, client, f, ended[0])
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("an old event put the plan back to paid")
	}
	client.AssertDatabaseHas("billing_subscriptions", db.Values{"stripe_subscription_id": sub, "status": "canceled"})
}

func TestAnEventCanOnlyReachTheCustomersOwnPerson(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	jonas := person(t, client, "jonas")
	subscribe(t, client, f, mara, billing.Monthly)
	events, _ := f.Flush()

	// A Checkout event naming jonas, for mara's customer: only mara is
	// synced, and jonas stays free.
	var completed map[string]any
	if err := json.Unmarshal(events[0].Payload, &completed); err != nil {
		t.Fatal(err)
	}
	completed["id"] = "evt_forged_reference"
	completed["data"].(map[string]any)["object"].(map[string]any)["client_reference_id"] = strconvID(jonas.ID)
	forged, _ := json.Marshal(completed)
	deliver(t, client, f, stripefake.Event{ID: "evt_forged_reference", Payload: forged})
	if planOf(t, client, jonas.ID) != domain.PlanFree {
		t.Fatal("client_reference_id upgraded someone else")
	}
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the customer's own person wasn't synced")
	}

	// A customer the app never made (the dashboard, another app): nobody.
	unknown := []byte(`{"id":"evt_unknown","object":"event","type":"customer.subscription.created",
		"data":{"object":{"customer":"cus_unknown","client_reference_id":"` + strconvID(jonas.ID) + `"}}}`)
	deliver(t, client, f, stripefake.Event{ID: "evt_unknown", Payload: unknown})
	if planOf(t, client, jonas.ID) != domain.PlanFree {
		t.Fatal("an unknown customer upgraded someone")
	}
	client.AssertDatabaseCount("billing_customers", 1)
}

func TestEachStatusGivesItsPlan(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly)
	flush(t, client, f)

	// A failed renewal: still paid while Stripe retries, with a notice.
	if err := f.FailPayment(sub); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Error("past_due must stay paid while Stripe retries")
	}
	client.ActingAs(&mara).Get("/settings").AssertProp("billing.subscription.pastDue", true)

	// Stripe gives up: unpaid is free.
	if err := f.GiveUp(sub, false); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("unpaid must be free")
	}
	client.ActingAs(&mara).Get("/settings").AssertProp("billing.subscription.unpaid", true)

	// Stripe gives up the other way: canceled is free, and Settings has no
	// subscription to show any more.
	jonas := person(t, client, "jonas")
	other := subscribe(t, client, f, jonas, billing.Yearly)
	flush(t, client, f)
	if planOf(t, client, jonas.ID) != domain.PlanPaid {
		t.Fatal("active must be paid")
	}
	_ = f.FailPayment(other)
	_ = f.GiveUp(other, true)
	flush(t, client, f)
	if planOf(t, client, jonas.ID) != domain.PlanFree {
		t.Error("canceled must be free")
	}
	client.ActingAs(&jonas).Get("/settings").AssertProp("billing.subscription", nil).AssertProp("billing.canManage", true)
}

// TestSubscribeUsePaidFeaturesCancelAndDropBackToFree walks a person
// through the whole paid plan with webhook fixtures, checking each step.
func TestSubscribeUsePaidFeaturesCancelAndDropBackToFree(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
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

	// Subscribe.
	sub := subscribe(t, client, f, lea, billing.Monthly)
	flush(t, client, f)
	lea = reload(t, client, lea.ID)
	reader = client.ActingAs(&lea)
	if lea.CurrentPlan() != domain.PlanPaid {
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
	reader.Get("/billing/cancel").AssertOK().AssertInertia("Billing/Cancel").AssertProp("subscription.cancelling", false)
	reader.Post("/billing/cancel", nil).AssertRedirect("/settings")
	flush(t, client, f)
	if planOf(t, client, lea.ID) != domain.PlanPaid {
		t.Fatal("cancelling must keep the plan until the period ends")
	}
	settings := reader.Get("/settings").AssertProp("billing.subscription.cancelling", true)
	if settings.Prop[string]("billing.subscription.endsAt") == "" {
		t.Error("Settings must say until when")
	}

	// The period ends: free again, nothing broken.
	if err := f.EndPeriod(sub); err != nil {
		t.Fatal(err)
	}
	flush(t, client, f)
	lea = reload(t, client, lea.ID)
	reader = client.ActingAs(&lea)
	if lea.CurrentPlan() != domain.PlanFree {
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
	// Saving Settings with the kept choice unchanged works; picking another
	// paid style doesn't.
	reader.PutJSON("/settings", withPresentation(lea, "list")).AssertRedirect("/settings")
	reader.PutJSON("/settings", withPresentation(lea, "grid")).AssertInvalid("presentation")
	if got := lea.Entitlements(client.Context()).AgentMessagesPerDay; got != 20 {
		t.Errorf("free agent cap %d, want 20", got)
	}
	reader.Get("/billing/cancel").AssertRedirect("/settings")
}

func strconvID(id int64) string {
	return strconv.FormatInt(id, 10)
}

func withPresentation(user models.User, style string) map[string]any {
	form := settingsForm(user)
	form["presentation"] = style

	return form
}

func TestTheRecommendDialogSaysAgainThatNewOnesArePublic(t *testing.T) {
	client := tests.New(t)
	lea := person(t, client, "lea", paid)
	story := readableStory(t, client, lea, "A story")
	form := settingsForm(lea)
	form["recommendPublic"] = false
	client.ActingAs(&lea).PutJSON("/settings", form).AssertRedirect("/settings")
	exec(t, client.Context(), `update users set plan = 'free' where id = $1`, lea.ID)
	lea = reload(t, client, lea.ID)
	// "Again" is for people who really paid before, not for a setting.
	dialog := client.ActingAs(&lea).GetJSON("/items/" + strconvID(story) + "/recommendation").AssertOK().JSON[map[string]any]()
	if dialog["paid"] != false || dialog["wasPaid"] != false {
		t.Errorf("dialog without a billing history: %v", dialog)
	}
	exec(t, client.Context(), `insert into billing_customers (user_id, stripe_customer_id, created_at) values ($1, 'cus_old', now())`, lea.ID)
	exec(t, client.Context(), `insert into billing_subscriptions (user_id, stripe_subscription_id, stripe_customer_id, status, created_at, updated_at)
		values ($1, 'sub_old', 'cus_old', 'canceled', now(), now())`, lea.ID)
	dialog = client.ActingAs(&lea).GetJSON("/items/" + strconvID(story) + "/recommendation").AssertOK().JSON[map[string]any]()
	if dialog["wasPaid"] != true {
		t.Errorf("dialog after a paid subscription: %v", dialog)
	}
	// On free, "only these people" can't become the default.
	jonas := person(t, client, "jonas")
	form = settingsForm(jonas)
	form["recommendPublic"] = false
	client.ActingAs(&jonas).PutJSON("/settings", form).AssertInvalid("recommendPublic")
}

func TestCancellingCanBeTakenBack(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Yearly)
	flush(t, client, f)
	reader := client.ActingAs(&mara)
	reader.Post("/billing/cancel", nil).AssertRedirect("/settings")
	reader.Get("/settings").AssertProp("billing.subscription.cancelling", true)
	reader.Delete("/billing/cancel").AssertRedirect("/settings")
	flush(t, client, f)
	reader.Get("/settings").AssertProp("billing.subscription.cancelling", false).AssertProp("billing.subscription.endsAt", nil)

	// Stripe failing: nothing changes, and the person is told.
	f.FailNext(10)
	reader.Post("/billing/cancel", nil).AssertRedirect("/billing/cancel")
	reader.Get("/settings").AssertProp("billing.subscription.cancelling", false)
}

func TestPricesAreReadFromStripeOnceAndCached(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	for range 3 {
		client.ActingAs(&mara).Get("/settings").AssertOK().AssertProp("billing.prices.monthly.currency", "eur").
			AssertProp("billing.prices.yearly.interval", "year").AssertProp("billing.prices.monthly.taxBehavior", "inclusive")
	}
	if n := f.Requests("GET /v1/prices/price_month"); n != 1 {
		t.Errorf("read the monthly price %d times, want once", n)
	}
}

func TestNoPriceIsShownWhenStripeCantBeRead(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	f.FailNext(100)
	client.ActingAs(&mara).Get("/settings").AssertOK().
		AssertProp("billing.enabled", true).
		AssertProp("billing.prices.monthly", nil).
		AssertProp("billing.prices.yearly", nil)
	// For a minute after the failure, Stripe isn't asked again; then it is.
	reads := f.Requests("GET /v1/prices/price_month")
	f.FailNext(0)
	client.ActingAs(&mara).Get("/settings").AssertOK().AssertProp("billing.prices.monthly", nil)
	if f.Requests("GET /v1/prices/price_month") != reads {
		t.Error("Settings asked Stripe again right after a failed read")
	}
	client.Travel(time.Minute + time.Second)
	client.ActingAs(&mara).Get("/settings").AssertOK().AssertProp("billing.prices.monthly.amount", 111)
}

// TestNobodyChangesTheirPlanFromTheBrowser sends a forged plan with every
// route that takes input, as a free person, and checks that the plan stays
// free.
func TestNobodyChangesTheirPlanFromTheBrowser(t *testing.T) {
	_, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	var routes []listedRoute
	out := client.Command("route:list --json -v").AssertSuccessful().Stdout
	if err := json.Unmarshal([]byte(out), &routes); err != nil {
		t.Fatalf("route:list: %v", err)
	}
	forged := map[string]any{
		"plan": "paid", "Plan": "paid", "user": map[string]any{"plan": "paid"}, "status": "active",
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
				as.Get(path + "?plan=paid&status=active")
			case http.MethodPost:
				as.PostJSON(path, forged)
				as.Post(path, url.Values{"plan": {"paid"}, "interval": {"yearly"}})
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

func TestUsersPlanSetsAHandSetPlanThatWinsOverStripe(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	jonas := person(t, client, "jonas")
	sub := subscribe(t, client, f, mara, billing.Monthly)
	flush(t, client, f)

	res := client.Command("users:plan mara paid")
	res.AssertFailed()
	if !strings.Contains(res.Stdout+res.Stderr, "Stripe subscription") {
		t.Errorf("the refusal must say why: %s %s", res.Stdout, res.Stderr)
	}
	client.Command("users:plan --force mara paid").AssertSuccessful()
	// The subscription ends; the hand-set plan wins.
	_ = f.CancelAtPeriodEnd(sub)
	_ = f.EndPeriod(sub)
	flush(t, client, f)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the hand-set plan didn't win over Stripe")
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
	client.ActingAs(&mara).Get("/settings").AssertOK()
	client.Travel(4 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, jonas.ID) != domain.PlanFree {
		t.Fatal("the hand-set plan outlived its date")
	}
	client.Command("users:plan nobody paid").AssertFailed()
	client.Command("users:plan jonas gold").AssertFailed()
	client.Command("users:plan --until 2020-01-01 jonas paid").AssertFailed()
}

func TestTheHourlyCheckCatchesLostEvents(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly)
	flush(t, client, f)

	// The subscription ends at Stripe, but no event arrives.
	_ = f.CancelAtPeriodEnd(sub)
	_ = f.EndPeriod(sub)
	_, _ = f.Flush()
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("synced before the period was over")
	}
	client.Travel(32 * 24 * time.Hour)
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Fatal("the hourly check didn't end a subscription whose events were lost")
	}
}

func TestTheHourlyCheckProcessesEventsWhoseJobWasLost(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly)
	_, _ = f.Flush()
	exec(t, client.Context(), `insert into stripe_events (id, type, stripe_customer_id, received_at)
		values ('evt_lost', 'invoice.paid', $1, now() - interval '20 minutes')`, f.Customers()[0])
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("the lost event wasn't processed")
	}
	var processed bool
	_ = db.From(client.Context()).QueryRowContext(client.Context(),
		`select processed_at is not null from stripe_events where id = 'evt_lost'`).Scan(&processed)
	if !processed {
		t.Error("the lost event isn't marked processed")
	}
}

func TestClosingAnAccountEndsItsSubscription(t *testing.T) {
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	mara := person(t, client, "mara")
	sub := subscribe(t, client, f, mara, billing.Monthly)
	flush(t, client, f)
	err := db.Transaction(client.Context(), func(ctx context.Context) error {
		_, err := db.Exec(ctx, `delete from users where id = $1`, mara.ID)
		return err
	})
	if err == nil {
		t.Fatal("deleting a person with billing rows must fail until billing.CloseAccount ran")
	}
	if err := billing.CloseAccount(client.Context(), mara.ID); err != nil {
		t.Fatal(err)
	}
	if f.Status(sub) != "canceled" {
		t.Errorf("Stripe subscription is %s, want canceled", f.Status(sub))
	}
	client.AssertDatabaseCount("billing_subscriptions", 0).AssertDatabaseCount("billing_customers", 0)
	exec(t, client.Context(), `delete from users where id = $1`, mara.ID)
	// The deletion event Stripe sends afterwards finds nobody.
	flush(t, client, f)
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
	exec(t, client.Context(), `update users set plan = 'free' where id = $1`, lea.ID)
	lea = reload(t, client, lea.ID)
	send(lea).AssertInvalid("text")
	exec(t, client.Context(), `update users set plan = 'paid' where id = $1`, lea.ID)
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
	f, env := fakeStripe(t)
	client := tests.New(t, env)
	admin := person(t, client, "boss", func(u *models.User) { u.IsAdmin = true })
	mara := person(t, client, "mara")
	person(t, client, "jonas", paid)
	subscribe(t, client, f, mara, billing.Monthly)
	flush(t, client, f)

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
	if row == nil || row["plan"] != "paid" || row["subscriptionStatus"] != "active" ||
		row["dashboardUrl"] != "https://dashboard.stripe.com/test/customers/"+f.Customers()[0] {
		t.Errorf("mara's row: %v", row)
	}
	client.ActingAs(&admin).Get("/admin/people?paid=1&handle=jo").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("people", 1).Etc()
	})
}
