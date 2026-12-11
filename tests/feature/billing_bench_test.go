package feature_test

import (
	"context"
	"fmt"
	neturl "net/url"
	"os"
	"slices"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/internal/domain"
	"app/models"
	"app/stream"
	"app/tests"
)

// billingBenchSeed is 10,000 people, 3,000 of them with a Mollie customer
// and a subscription (2,400 paid), 36,000 payments with their receipts, and
// 300,000 processed webhook calls.
var billingBenchSeed = []string{
	`insert into users (handle, email, password, email_verified_at, plan, plan_paid_through, created_at, updated_at)
		select case g when 1 then 'payer' when 2 then 'free' else 'person_' || g end,
			'p' || g || '@example.com', 'x', now(), case when g = 1 or (g > 2 and g <= 2400) then 'paid' else 'free' end,
			case when g = 1 or (g > 2 and g <= 2400) then now() + interval '27 days' end, now(), now()
		from generate_series(1, 10000) g`,
	`insert into billing_customers (user_id, provider, provider_customer_id, dashboard_url, paid_until, plan_paid_through,
			payment_method, created_at)
		select u.id, 'mollie', 'cst_bench_' || u.id, 'https://my.mollie.com/dashboard/customers/cst_bench_' || u.id,
			now() + interval '20 days', now() + interval '27 days', 'Visa ••4242', now()
		from users u where handle = 'payer' or (handle <> 'free' and id % 10 < 3)`,
	`insert into billing_subscriptions (user_id, provider, provider_subscription_id, provider_customer_id, status, interval,
			amount_cents, currency, mandate_id, start_date, next_payment_date, provider_created_at, created_at, updated_at)
		select c.user_id, 'mollie', 'sub_bench_' || c.user_id, c.provider_customer_id,
			case when u.plan = 'paid' then 'active' else 'canceled' end, 'month', 490, 'EUR', 'mdt_bench_' || c.user_id,
			current_date - 340, current_date + 20, now() - interval '340 days', now(), now()
		from billing_customers c join users u on u.id = c.user_id`,
	`insert into billing_payments (user_id, provider, provider_payment_id, provider_customer_id, provider_subscription_id,
			sequence_type, interval, status, amount_cents, currency, provider_created_at, paid_at, period_start, period_end,
			vat_country, vat_evidence, vat_rate_basis_points, net_cents, tax_cents, created_at, updated_at)
		select c.user_id, 'mollie', 'tr_bench_' || c.user_id || '_' || m, c.provider_customer_id, 'sub_bench_' || c.user_id,
			'recurring', 'month', 'paid', 490, 'EUR', now() - (m || ' months')::interval, now() - (m || ' months')::interval,
			now() - (m || ' months')::interval, now() - ((m - 1) || ' months')::interval, 'DE', 'card', 1900, 412, 78, now(), now()
		from billing_customers c, generate_series(1, 12) m`,
	`update billing_payments set charged_back_cents = amount_cents, charged_back_at = paid_at + interval '20 days'
		where id % 500 = 0`,
	`insert into billing_receipts (number, user_id, provider, provider_payment_id, email, amount_cents, currency, net_cents,
			tax_cents, vat_rate_basis_points, vat_country, vat_evidence, interval, period_start, period_end, paid_at, created_at,
			mail_queued_at)
		select row_number() over (order by p.id), p.user_id, 'mollie', p.provider_payment_id, 'p' || p.user_id || '@example.com',
			p.amount_cents, 'EUR', p.amount_cents, 0, 0, case when p.user_id % 7 = 0 then 'AT' else 'DE' end, 'card', 'month',
			p.period_start, p.period_end, p.paid_at, p.paid_at, p.paid_at
		from billing_payments p`,
	`update billing_receipt_numbers set last = (select max(number) from billing_receipts)`,
	`insert into billing_events (id, provider, kind, received_at, processed_at, deliveries, processed)
		select 'tr_seed' || g, 'mollie', 'payment', now() - (g || ' seconds')::interval, now() - (g || ' seconds')::interval, 1, 1
		from generate_series(1, 300000) g`,
	`analyze`,
}

// TestBillingBenchmark measures the webhook's HTTP answer (the call noted,
// the job queued in the database queue) and Settings, both with p95
// targets below 50 ms, and /admin/people (below 100 ms), with the database queue and cache as in
// production. It needs an empty database of its own, which it fills once:
//
//	BILLING_BENCH_DATABASE_URL=postgres://…/newsgeister_billing_bench go test ./tests/feature -run BillingBenchmark -v
func TestBillingBenchmark(t *testing.T) {
	url := os.Getenv("BILLING_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set BILLING_BENCH_DATABASE_URL to an empty database to run the billing benchmark")
	}
	f, mollieEnv := fakeMollie(t)
	client := tests.NewOn(t, url, mollieEnv, laraveltest.Env(map[string]string{"QUEUE_CONNECTION": "database", "CACHE_STORE": "database"}))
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
	for _, q := range []string{"users", "billing_customers", "billing_subscriptions", "billing_payments", "billing_events"} {
		var n int
		if err := db.From(ctx).QueryRowContext(ctx, "select count(*) from "+q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		t.Logf("%-24s %d", q, n)
	}
	t.Cleanup(func() {
		bg := context.WithoutCancel(ctx)
		exec(t, bg, `delete from billing_events where id like 'tr_run%'`)
		exec(t, bg, `delete from jobs where queue = 'billing'`)
	})

	// The webhook: a new payment id each time.
	var n int
	run := fmt.Sprintf("tr_run%d", time.Now().UnixNano())
	if p95 := timed(t, "webhook, new payment (job queued)", 300, func() int {
		n++
		client.NewBrowser().Post("/billing/webhook", neturl.Values{"id": {fmt.Sprintf("%sx%d", run, n)}}).AssertOK()
		return n
	}); p95 > 50*time.Millisecond {
		t.Errorf("webhook p95 %s is above 50 ms", p95)
	}
	timed(t, "webhook, repeated call (job waiting)", 300, func() int {
		client.NewBrowser().Post("/billing/webhook", neturl.Values{"id": {run + "x1"}}).AssertOK()
		return 1
	})
	var queued int
	if err := db.From(ctx).QueryRowContext(ctx, `select count(*) from jobs where queue = 'billing'`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != n {
		t.Errorf("%d jobs queued for %d payments", queued, n)
	}
	if f.RequestsLike("") != 0 {
		t.Error("the webhook's answer asked Mollie")
	}

	// Settings, signed in: no Mollie call at all.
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
		if p95 := timed(t, "GET /settings, "+handle, 200, func() int {
			reader.Get("/settings").AssertOK()
			return 1
		}); p95 > 50*time.Millisecond {
			t.Errorf("GET /settings p95 %s for %s is above 50 ms", p95, handle)
		}
	}
	if f.RequestsLike("") != 0 {
		t.Error("Settings asked Mollie")
	}

	// /admin/people: the counts, this year's totals and the first page.
	exec(t, ctx, `update users set is_admin = true where handle = 'free'`)
	t.Cleanup(func() { exec(t, context.WithoutCancel(ctx), `update users set is_admin = false where handle = 'free'`) })
	admin, err := model.Find[models.User](ctx, freeID(t, ctx))
	if err != nil {
		t.Fatal(err)
	}
	adminClient := client.ActingAs(&admin)
	for _, path := range []string{"/admin/people", "/admin/people?paid=true"} {
		adminClient.Get(path).AssertOK()
		if p95 := timed(t, "GET "+path, 100, func() int {
			adminClient.Get(path).AssertOK()
			return 1
		}); p95 > 100*time.Millisecond {
			t.Errorf("GET %s p95 %s is above 100 ms", path, p95)
		}
	}
}

func freeID(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'free'").Scan(&id); err != nil {
		t.Fatal(err)
	}

	return id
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
		exec(t, context.WithoutCancel(ctx), `update users set plan = $2, plan_override = null, settings = $3::jsonb where id = $1`, userID, plan, settings)
	})
	exec(t, ctx, `delete from rules where user_id = $1`, userID)
	exec(t, ctx, `update users set plan = 'paid', plan_override = 'paid' where id = $1`, userID)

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
