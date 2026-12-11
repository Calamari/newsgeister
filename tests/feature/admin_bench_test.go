package feature_test

import (
	"context"
	"os"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

// adminBenchSeed is a busy instance: 100,000 waiting jobs over the queues
// (payloads of 300 bytes to 6 kB, the big ones stored out of line as
// mail's sealed payloads are), 2,000 delayed and 40 running, and 10,000
// failed jobs with multi-line errors; for the overview 10,000 people, 500
// sources (12 failing), 450,000 model calls over 60 days, 300,000 digest
// sends over 30 days (some failed today), 800 reports and 600 eval entries.
var adminBenchSeed = []string{
	`insert into jobs (queue, payload, attempts, available_at, created_at)
		select (array['mail','billing','digest','discovery','reading','default','enrich-preview','enrich','summaries','labels','shadow'])[1 + g % 11],
			'{"version":1,"id":"' || gen_random_uuid() || '","job":"' ||
				(array['laravel.mail.deliver','billing.sync-payment','digest.send','sources.discover','items.read','items.process',
					'items.enrich-preview','items.enrich','items.summarize','items.label','items.shadow'])[1 + g % 11] ||
				'","data":{"sealed":"' || repeat(md5(g::text), case when g % 11 = 0 then 190 else 10 + g % 20 end) || '"},"dispatched_at":0}',
			0, now() - (g % 3600 || ' seconds')::interval, now() - (g % 3600 || ' seconds')::interval
		from generate_series(1, 100000) g`,
	`insert into jobs (queue, payload, attempts, available_at, created_at)
		select 'enrich', '{"version":1,"id":"' || gen_random_uuid() || '","job":"items.enrich","data":{"item":' || g || '},"dispatched_at":0}',
			1, now() + interval '1 hour', now() from generate_series(1, 2000) g`,
	`insert into jobs (queue, payload, attempts, reserved_at, available_at, created_at)
		select 'enrich', '{"version":1,"id":"' || gen_random_uuid() || '","job":"items.enrich","data":{"item":' || g || '},"dispatched_at":0}',
			1, now() + interval '10 years', now(), now() from generate_series(1, 40) g`,
	`insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
		select gen_random_uuid(), 'database', (array['mail','enrich','default','digest'])[1 + g % 4],
			'{"version":1,"id":"x","job":"items.enrich","data":{"sealed":"' || repeat(md5(g::text), 10 + g % 60) || '"},"dispatched_at":0}',
			'queue: items.enrich failed: the provider refused person' || g || '@example.com' || E'\n' || repeat('stack frame line' || E'\n', 30),
			now() - (g % 2880 || ' minutes')::interval
		from generate_series(1, 10000) g`,
	`insert into users (handle, email, password, email_verified_at, created_at, updated_at)
		select 'adminbench_' || g, 'ab' || g || '@example.com', 'x', now(), now(), now() from generate_series(1, 10000) g`,
	`insert into sources (kind, url, title, health, activated_at, created_at, updated_at)
		select 'rss', 'https://adminbench' || g || '.example/feed.xml', 'Bench ' || g, case when g <= 12 then 'failing' else 'ok' end,
			now(), now(), now() from generate_series(1, 500) g`,
	`insert into ai_calls (task, model, provider, input_tokens, output_tokens, cost, latency_ms, at)
		select (array['score','summarize','label','agent'])[1 + g % 4], 'model-' || g % 3, 'anthropic', 900, 120,
			case when g % 50 = 0 then null else 0.0012 end, 800, now() - (g * 11.5 || ' seconds')::interval
		from generate_series(1, 450000) g`,
	`insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		select u.id, current_date - d, now() - (d || ' days')::interval,
			case when d = 0 and u.id % 500 = 0 then 'failed' else 'sent' end, now() - (d || ' days')::interval, now() - (d || ' days')::interval
		from users u cross join generate_series(0, 29) d where u.handle like 'adminbench_%'`,
	// Autovacuum does this after inserts like these; the counts read the
	// indexes alone only on pages it marked all-visible.
	`vacuum analyze`,
}

// TestAdminBenchmark measures /admin and /admin/jobs (p95 targets below
// 100 ms) on adminBenchSeed, with the database queue as in production. It
// needs an empty database of its own, which it fills once:
//
//	ADMIN_BENCH_DATABASE_URL=postgres://…/newsgeister_admin_bench go test ./tests/feature -run AdminBenchmark -v
//
// With ADMIN_BENCH_NO_VACUUM=1 on a new database it seeds without the
// vacuum that autovacuum would do, the worst case for the counts.
func TestAdminBenchmark(t *testing.T) {
	url := os.Getenv("ADMIN_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set ADMIN_BENCH_DATABASE_URL to an empty database to run the admin benchmark")
	}
	client := tests.NewOn(t, url, laraveltest.Env(map[string]string{"QUEUE_CONNECTION": "database"}))
	ctx := client.Context()
	var adminID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'adminbench_1'").Scan(&adminID); err != nil {
		start := time.Now()
		seed := adminBenchSeed
		if os.Getenv("ADMIN_BENCH_NO_VACUUM") != "" {
			// The worst case: no page marked all-visible yet, so every
			// count reads the table too.
			seed = append(seed[:len(seed)-1:len(seed)-1], "analyze")
		}
		for _, statement := range seed {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		t.Logf("seeded in %s", time.Since(start).Round(time.Second))
		if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'adminbench_1'").Scan(&adminID); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, ctx, `update users set is_admin = true where id = $1`, adminID)
	for _, q := range []string{"jobs", "failed_jobs", "users", "sources", "ai_calls", "digest_sends"} {
		var n int
		if err := db.From(ctx).QueryRowContext(ctx, "select count(*) from "+q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		t.Logf("%-24s %d", q, n)
	}
	var size string
	if err := db.From(ctx).QueryRowContext(ctx, "select pg_size_pretty(pg_total_relation_size('jobs'))").Scan(&size); err != nil {
		t.Fatal(err)
	}
	t.Logf("%-24s %s", "jobs table with TOAST", size)

	user, err := model.Find[models.User](ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	admin := client.ActingAs(&user)
	for _, path := range []string{"/admin", "/admin/jobs", "/admin/jobs?queue=mail", "/admin/jobs?before=5000"} {
		admin.Get(path).AssertOK()
		if p95 := timed(t, "GET "+path, 200, func() int {
			admin.Get(path).AssertOK()
			return 1
		}); p95 > 100*time.Millisecond {
			t.Errorf("GET %s p95 %s is above 100 ms", path, p95)
		}
	}
	// The 5-second partial reload.
	page := admin.Get("/admin/jobs")
	version := assetVersion(t, page.Body)
	reload := admin.WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", version).
		WithHeader("X-Inertia-Partial-Component", "Admin/Jobs/Index").
		WithHeader("X-Inertia-Partial-Data", "now,queues,running,failed,schedule")
	if p95 := timed(t, "partial reload of /admin/jobs", 200, func() int {
		reload.Get("/admin/jobs").AssertOK()
		return 1
	}); p95 > 100*time.Millisecond {
		t.Errorf("the partial reload's p95 %s is above 100 ms", p95)
	}

	// What the started_at trigger costs a worker's reservation: the same
	// update on a table with and without it.
	reserve := func(label string) {
		t.Helper()
		timed(t, label, 300, func() int {
			exec(t, ctx, `update jobs set attempts = attempts + 1, reserved_at = now() + interval '10 years'
				where id = (select id from jobs where reserved_at is not null order by reserved_at limit 1)`)
			return 1
		})
	}
	reserve("reservation, with the trigger")
	exec(t, ctx, `alter table jobs disable trigger jobs_started_at`)
	t.Cleanup(func() { exec(t, context.WithoutCancel(ctx), `alter table jobs enable trigger jobs_started_at`) })
	reserve("reservation, without the trigger")
	exec(t, ctx, `alter table jobs enable trigger jobs_started_at`)
}
