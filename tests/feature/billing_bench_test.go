package feature_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/internal/domain"
	"app/models"
	"app/stream"
	"app/tests"
)

// billingBenchSeed is 10,000 people, 3,000 of them with a Stripe customer
// and a subscription (2,400 paid), and 300,000 processed Stripe events.
var billingBenchSeed = []string{
	`insert into users (handle, email, password, email_verified_at, plan, created_at, updated_at)
		select case g when 1 then 'payer' when 2 then 'free' else 'person_' || g end,
			'p' || g || '@example.com', 'x', now(), case when g = 1 or (g > 2 and g <= 2400) then 'paid' else 'free' end,
			now(), now()
		from generate_series(1, 10000) g`,
	`insert into billing_customers (user_id, stripe_customer_id, created_at)
		select id, 'cus_bench_' || id, now() from users where handle = 'payer' or (handle <> 'free' and id % 10 < 3)`,
	`insert into billing_subscriptions (user_id, stripe_subscription_id, stripe_customer_id, status, price_id, interval,
			current_period_end, cancel_at_period_end, created_at, updated_at)
		select c.user_id, 'sub_bench_' || c.user_id, c.stripe_customer_id,
			case when u.plan = 'paid' then 'active' else 'canceled' end, 'price_month', 'month',
			now() + interval '20 days', false, now(), now()
		from billing_customers c join users u on u.id = c.user_id`,
	`insert into stripe_events (id, type, stripe_customer_id, received_at, processed_at)
		select 'evt_seed_' || g, 'invoice.paid', 'cus_bench_' || (1 + g % 3000),
			now() - (g || ' seconds')::interval, now() - (g || ' seconds')::interval
		from generate_series(1, 300000) g`,
	`analyze`,
}

// TestBillingBenchmark measures the webhook's HTTP answer (signature,
// the event recorded, the sync job queued in the database queue) and
// Settings with the prices cached, both with p95 targets below 50 ms, with
// the database queue and cache as in production. It
// needs an empty database of its own, which it fills once:
//
//	BILLING_BENCH_DATABASE_URL=postgres://…/newsgeister_billing_bench go test ./tests/feature -run BillingBenchmark -v
func TestBillingBenchmark(t *testing.T) {
	url := os.Getenv("BILLING_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set BILLING_BENCH_DATABASE_URL to an empty database to run the billing benchmark")
	}
	f, stripeEnv := fakeStripe(t)
	client := tests.NewOn(t, url, stripeEnv, laraveltest.Env(map[string]string{"QUEUE_CONNECTION": "database", "CACHE_STORE": "database"}))
	ctx := client.Context()

	var payerID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'payer'").Scan(&payerID); err != nil {
		start := time.Now()
		for _, statement := range billingBenchSeed {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		t.Logf("seeded in %s", time.Since(start).Round(time.Second))
		if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'payer'").Scan(&payerID); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{"users", "billing_customers", "billing_subscriptions", "stripe_events"} {
		var n int
		if err := db.From(ctx).QueryRowContext(ctx, "select count(*) from "+q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		t.Logf("%-24s %d", q, n)
	}
	t.Cleanup(func() {
		bg := context.WithoutCancel(ctx)
		exec(t, bg, `delete from stripe_events where id like 'evt_run_%'`)
		exec(t, bg, `delete from jobs where queue = 'billing'`)
	})

	// The webhook: a new event each time, for one of 3,000 customers.
	var n int
	post := func(id string, customer int) {
		payload := fmt.Appendf(nil, `{"id":%q,"object":"event","type":"customer.subscription.updated","created":%d,
			"data":{"object":{"id":"sub_bench_%d","object":"subscription","customer":"cus_bench_%d"}}}`,
			id, time.Now().Unix(), customer, customer)
		client.NewBrowser().WithHeader("Stripe-Signature", f.Sign(payload)).
			PostBody("/stripe/webhook", "application/json", payload).AssertOK()
	}
	run := fmt.Sprintf("evt_run_%d_", time.Now().UnixNano())
	if p95 := timed(t, "webhook, new event (job queued)", 300, func() int {
		n++
		post(fmt.Sprintf("%s%d", run, n), int(payerID))
		return n
	}); p95 > 50*time.Millisecond {
		t.Errorf("webhook p95 %s is above 50 ms", p95)
	}
	timed(t, "webhook, replayed event", 300, func() int {
		post(run+"1", int(payerID))
		return 1
	})
	var queued int
	if err := db.From(ctx).QueryRowContext(ctx, `select count(*) from jobs where queue = 'billing'`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued < n {
		t.Errorf("%d sync jobs queued for %d events", queued, n)
	}

	// Settings, signed in, with the prices in the cache.
	for _, handle := range []string{"payer", "free"} {
		var id int64
		if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = $1", handle).Scan(&id); err != nil {
			t.Fatal(err)
		}
		user, err := model.Find[models.User](ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		reader := client.ActingAs(&user)
		reader.Get("/settings").AssertOK()
		before := f.Requests("GET /v1/prices/price_month")
		if p95 := timed(t, "GET /settings, price cached, "+handle, 200, func() int {
			reader.Get("/settings").AssertOK()
			return 1
		}); p95 > 50*time.Millisecond {
			t.Errorf("GET /settings p95 %s for %s is above 50 ms", p95, handle)
		}
		if f.Requests("GET /v1/prices/price_month") != before {
			t.Error("Settings asked Stripe for the price with it cached")
		}
	}
	timed(t, "GET /settings, price not cached (fake Stripe on loopback)", 50, func() int {
		if err := cache.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		user, _ := model.Find[models.User](ctx, payerID)
		client.ActingAs(&user).Get("/settings").AssertOK()
		return 1
	})
}

// TestPresentationStreamBenchmark measures GET /stream in each presentation
// style on the stream benchmark's database (STREAM_BENCH_DATABASE_URL, see
// TestStreamBenchmark, which seeds it), with the cached ranking forgotten
// before each request: the even grid and the compact list must be no slower
// than Mosaic. The styles are interleaved, so drift hits each alike.
func TestPresentationStreamBenchmark(t *testing.T) {
	url := os.Getenv("STREAM_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set STREAM_BENCH_DATABASE_URL to the stream benchmark's database")
	}
	client := tests.NewOn(t, url)
	ctx := client.Context()
	var userID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'bench'").Scan(&userID); err != nil {
		t.Fatal("run TestStreamBenchmark first to seed the database: ", err)
	}
	var plan, settings string
	if err := db.From(ctx).QueryRowContext(ctx, "select plan, settings::text from users where id = $1", userID).Scan(&plan, &settings); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		exec(t, context.WithoutCancel(ctx), `update users set plan = $2, settings = $3::jsonb where id = $1`, userID, plan, settings)
	})
	exec(t, ctx, `delete from rules where user_id = $1`, userID)
	exec(t, ctx, `update users set plan = 'paid' where id = $1`, userID)

	styles := []domain.Presentation{domain.PresentationMosaic, domain.PresentationGrid, domain.PresentationList}
	times := map[domain.Presentation][]time.Duration{}
	readers := map[domain.Presentation]*laraveltest.Client{}
	for _, style := range styles {
		exec(t, ctx, `update users set settings = jsonb_set(coalesce(settings, '{}'), '{presentation}', to_jsonb($2::text)) where id = $1`,
			userID, string(style))
		user, err := model.Find[models.User](ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		readers[style] = client.ActingAs(&user)
	}
	get := func(style domain.Presentation) time.Duration {
		if err := stream.Forget(ctx, userID); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		readers[style].Get("/stream").AssertOK().AssertProp("presentation", string(style))
		return time.Since(start)
	}
	for range 5 {
		for _, style := range styles {
			get(style)
		}
	}
	for range 100 {
		for _, style := range styles {
			times[style] = append(times[style], get(style))
		}
	}
	p50s := map[domain.Presentation]time.Duration{}
	for _, style := range styles {
		p50, p95, top := percentiles(times[style])
		p50s[style] = p50
		t.Logf("GET /stream, cache miss, %-7s n=100 p50 %-9s p95 %-9s max %s", style, p50, p95, top)
	}
	for _, style := range styles[1:] {
		// No slower: within 5% of Mosaic's median, this machine's noise.
		if p50s[style] > p50s[domain.PresentationMosaic]*105/100 {
			t.Errorf("%s p50 %s is slower than Mosaic's %s", style, p50s[style], p50s[domain.PresentationMosaic])
		}
	}
}

func percentiles(times []time.Duration) (p50, p95, top time.Duration) {
	sorted := slices.Clone(times)
	slices.Sort(sorted)
	r := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }

	return r(sorted[len(sorted)/2]), r(sorted[len(sorted)*95/100]), r(sorted[len(sorted)-1])
}
