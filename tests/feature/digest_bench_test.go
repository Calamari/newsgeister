package feature_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/digest"
	"app/models"
	"app/services"
	"app/tests"
)

// The morning digest's benchmarks run on the stream benchmark's database
// (the phase 4 seed: TestStreamBenchmark fills it), to which they add 20
// sources (50 in all) and the people they need:
//
//	DIGEST_BENCH_DATABASE_URL=postgres://…/newsgeister_bench go test ./tests/feature -run 'TestDigest.*Benchmark' -v -timeout 60m
func digestBenchClient(t *testing.T, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	url := os.Getenv("DIGEST_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set DIGEST_BENCH_DATABASE_URL to the stream benchmark's database to run the digest benchmarks")
	}
	client := tests.NewOn(t, url, with...)
	ctx := client.Context()
	var bench int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'bench'").Scan(&bench); err != nil {
		t.Fatal("run TestStreamBenchmark first to seed the database: ", err)
	}
	var sources int
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from sources where title like 'Bench %'").Scan(&sources)
	if sources < 50 {
		start := time.Now()
		for _, statement := range digestBenchSeed {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		ids, err := db.Select[int64](ctx, "select id from items where match_words is null order by id")
		if err != nil {
			t.Fatal(err)
		}
		for chunk := range slices.Chunk(ids, 5000) {
			if err := services.From(ctx).Store.RefreshMatchWords(ctx, chunk...); err != nil {
				t.Fatal(err)
			}
		}
		for _, statement := range []string{"vacuum full items", "vacuum full item_enrichments", "analyze"} {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("added 20 sources in %s", time.Since(start).Round(time.Second))
	}
	// Every item became ready ten minutes after it was published, so the
	// last 24 hours hold a third of the 3-day window, as on a live system.
	exec(t, ctx, `update items set ready_at = published_at + interval '10 minutes' where ready_at is distinct from published_at + interval '10 minutes'`)

	return client
}

// digestBenchSeed adds 20 sources to the 30 of the stream benchmark with
// 1,667 items each in the 3-day window (33,340, scored, with random
// embeddings, a tenth in clusters, half summarised), and a person who
// follows all 50, with a taste.
var digestBenchSeed = []string{
	`insert into sources (kind, url, title, activated_at, created_at, updated_at)
		select 'rss', 'https://bench' || g || '.example/feed.xml', 'Bench ' || g, now(), now(), now() from generate_series(31, 50) g`,
	`insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		select s.id, 'https://bench.example/more/' || s.id || '/' || g,
			'More story ' || g || case when g % 17 = 0 then ' about transit' else '' end,
			now() - random() * interval '71 hours', 'ready', 'en', 'A short teaser of more story ' || g, 3, now(), now()
		from sources s cross join generate_series(1, 1667) g where s.title like 'Bench %' and s.url ~ 'bench(3[1-9]|4[0-9]|50)\.'`,
	`update items set cluster_id = case when id % 10 = 0 then id - 1 else id end where cluster_id is null`,
	`insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences, type, labels, embedding, embedding_model, scorer, model, rubric_version)
		select i.id, 20 + (random() * 75)::int, 20 + (random() * 75)::int, (random() * 100)::int, (random() * 100)::int,
			jsonb_build_object('ai_likelihood', random()), 'news',
			case when i.id % 7 = 0 then array['housing', 'local'] else array['economy'] end,
			(select array_agg(random() - 0.5)::vector from generate_series(1, 1024) d where i.id > 0), 'voyage-4', 'llm-sonnet', 'bench', 'v1'
		from items i where not exists (select from item_enrichments e where e.item_id = i.id)`,
	`update item_enrichments set trusted_labels = labels, labels_checked = array(select key from labels where active order by key)
		where trusted_labels is null`,
	`insert into item_summaries (item_id, language, what, model, created_at)
		select id, 'en', 'What story ' || id || ' reports, in one sentence.', 'bench', now() from items i
		where id % 2 = 0 and not exists (select from item_summaries s where s.item_id = i.id)`,
	`insert into users (handle, email, password, email_verified_at, created_at, updated_at)
		values ('digest_bench', 'digest_bench@example.com', 'x', now(), now(), now())`,
	`insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
		select u.id, s.id, case when s.id % 5 = 0 then 'strong_only' else 'filter' end,
			case when s.id % 3 = 0 then array['transit', 'housing'] else '{}' end, now(), now()
		from users u cross join sources s where u.handle = 'digest_bench' and s.title like 'Bench %'`,
	`insert into user_tastes (user_id, vector, votes, updated_at)
		select u.id, (select array_agg(random() - 0.5)::vector from generate_series(1, 1024)), 200, now() from users u where u.handle = 'digest_bench'`,
	`analyze`,
}

// TestDigestBuildBenchmark times building one digest (candidates, ranking,
// the tiles, recommendations) and rendering its email, for a person with
// 50 subscriptions: p95 below 500 ms.
func TestDigestBuildBenchmark(t *testing.T) {
	client := digestBenchClient(t)
	ctx := client.Context()
	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'digest_bench'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	user, err := model.Find[models.User](ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var candidates int
	_ = db.From(ctx).QueryRowContext(ctx, `select count(*) from items i join subscriptions s on s.source_id = i.source_id
		where s.user_id = $1 and i.ready_at > now() - interval '24 hours'`, id).Scan(&candidates)
	t.Logf("%d items of the person's 50 sources became ready in the last 24 hours", candidates)

	now := date.Now(ctx)
	var build, render []time.Duration
	for i := range 43 {
		start := time.Now()
		d, err := digest.Build(ctx, &user, 10, now)
		if err != nil {
			t.Fatal(err)
		}
		email, err := digest.Compose(ctx, &user, d, now)
		if err != nil {
			t.Fatal(err)
		}
		built := time.Since(start)
		if _, err := mail.Render(ctx, email); err != nil {
			t.Fatal(err)
		}
		if i >= 3 && len(d.Stories) == 10 {
			build = append(build, built)
			render = append(render, time.Since(start))
		}
	}
	if len(render) < 40 {
		t.Fatalf("%d full digests", len(render))
	}
	b50, b95, bmax := percentiles(build)
	r50, r95, rmax := percentiles(render)
	t.Logf("build (rank, tiles, links)      p50 %-8s p95 %-8s max %s", b50.Round(100*time.Microsecond), b95.Round(100*time.Microsecond), bmax.Round(100*time.Microsecond))
	t.Logf("build and render the email      p50 %-8s p95 %-8s max %s", r50.Round(100*time.Microsecond), r95.Round(100*time.Microsecond), rmax.Round(100*time.Microsecond))
	if r95 > 500*time.Millisecond {
		t.Errorf("p95 %s is above 500 ms", r95)
	}
}

// TestDigestDueQueryBenchmark times the scheduler's due query among
// 100,000 people with the digest on, at 07:00 in Berlin when 1,000 are due
// and at a quiet minute: p95 below 50 ms.
func TestDigestDueQueryBenchmark(t *testing.T) {
	client := digestBenchClient(t)
	ctx := client.Context()
	st := services.From(ctx).Store
	var n int
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from users where handle like 'due\\_%'").Scan(&n)
	if n < 100_000 {
		exec(t, ctx, `insert into users (handle, email, password, email_verified_at, created_at, updated_at)
			select 'due_' || g, 'due_' || g || '@example.com', 'x', now(), now(), now() from generate_series(1, 100000) g`)
	}
	// Due moments spread over a day, a minute apart for 1,000 people in
	// each, and 1,000 people at the benchmark's minute.
	base := time.Date(2030, 1, 7, 6, 0, 0, 0, time.UTC)
	exec(t, ctx, `delete from digest_settings where user_id in (select id from users where handle like 'due\_%')`)
	exec(t, ctx, `
		insert into digest_settings (user_id, enabled, minute, timezone, next_digest_at, next_digest_day, created_at, updated_at)
		select u.id, true, 420, 'Europe/Berlin',
			case when n <= 1000 then $1::timestamp else $1::timestamp + ((n % 1440) - 720) * interval '1 minute' + interval '30 seconds' end,
			'2030-01-07', now(), now()
		from (select id, row_number() over (order by id) n from users where handle like 'due\_%') u`, base)
	exec(t, ctx, `analyze digest_settings`)

	measure := func(name string, at time.Time, want int) {
		var times []time.Duration
		for i := range 103 {
			start := time.Now()
			err := db.Transaction(ctx, func(ctx context.Context) error {
				due, err := st.LockDueDigests(ctx, at, 500)
				if err != nil {
					return err
				}
				if len(due) != want {
					return fmt.Errorf("%d due, want %d", len(due), want)
				}
				return errRollback
			})
			if err != errRollback {
				t.Fatal(err)
			}
			if i >= 3 {
				times = append(times, time.Since(start))
			}
		}
		p50, p95, top := percentiles(times)
		t.Logf("%-44s p50 %-8s p95 %-8s max %s", name, p50.Round(10*time.Microsecond), p95.Round(10*time.Microsecond), top.Round(10*time.Microsecond))
		if p95 > 50*time.Millisecond {
			t.Errorf("%s: p95 %s is above 50 ms", name, p95)
		}
	}
	measure("due query, 1,000 due (a batch of 500)", base.Add(10*time.Second), 500)
	measure("due query, nobody due", base.Add(-12*time.Hour-time.Minute), 0)
	exec(t, ctx, `delete from digest_settings where user_id in (select id from users where handle like 'due\_%')`)
}

var errRollback = fmt.Errorf("rolled back")

// TestDigestPeakBenchmark: 1,000 people due in the same minute, each with
// 30 of the 50 sources and a taste. The scheduler queues them on the
// database queue; workers on the digest queue (4, then 8 at once) build
// and send them. It reports the time to the last email and what the
// database did meanwhile.
func TestDigestPeakBenchmark(t *testing.T) {
	client := digestBenchClient(t, laraveltest.Env(map[string]string{"QUEUE_CONNECTION": "database"}))
	ctx := client.Context()
	emails := mailtest.New(client)

	var n int
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from users where handle like 'peak\\_%'").Scan(&n)
	if n < 1000 {
		exec(t, ctx, `insert into users (handle, email, password, email_verified_at, created_at, updated_at)
			select 'peak_' || g, 'peak_' || g || '@example.com', 'x', now(), now(), now() from generate_series(1, 1000) g`)
		exec(t, ctx, `
			insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
			select u.id, s.id, 'filter', '{}', now(), now()
			from (select id, row_number() over (order by id) n from users where handle like 'peak\_%') u
			join (select id, row_number() over (order by id) n from sources where title like 'Bench %') s
				on (s.n - u.n % 50 + 50) % 50 < 30`)
		exec(t, ctx, `
			insert into user_tastes (user_id, vector, votes, updated_at)
			select u.id, t.vector, 200, now() from users u, user_tastes t join users b on b.id = t.user_id and b.handle = 'digest_bench'
			where u.handle like 'peak\_%'`)
		exec(t, ctx, `analyze`)
	}
	for _, workers := range []int{4, 8} {
		t.Run(strconv.Itoa(workers)+" workers", func(t *testing.T) {
			peakRound(t, client, emails, workers)
		})
	}
}

func peakRound(t *testing.T, client *laraveltest.Client, emails *mailtest.Fake, workers int) {
	ctx := client.Context()
	sentBefore := len(emails.Emails())
	exec(t, ctx, `delete from events where meta ->> 'from' = 'digest'`)
	exec(t, ctx, `delete from digest_sends`)
	exec(t, ctx, `delete from jobs where queue = 'digest'`)
	now := date.Now(ctx)
	exec(t, ctx, `delete from digest_settings where user_id in (select id from users where handle like 'peak\_%')`)
	exec(t, ctx, `
		insert into digest_settings (user_id, enabled, minute, timezone, stories, next_digest_at, next_digest_day, created_at, updated_at)
		select id, true, 420, 'UTC', 7, $1, $2::date, now(), now() from users where handle like 'peak\_%'`,
		now.Add(-time.Second).UTC(), now.UTC().Format(time.DateOnly))

	type stats struct{ commits, returned, fetched, hit, read, inserted int64 }
	snapshot := func() stats {
		var s stats
		_ = db.From(ctx).QueryRowContext(ctx, `select xact_commit, tup_returned, tup_fetched, blks_hit, blks_read, tup_inserted
			from pg_stat_database where datname = current_database()`).Scan(&s.commits, &s.returned, &s.fetched, &s.hit, &s.read, &s.inserted)
		return s
	}
	before := snapshot()
	start := time.Now()
	queued, err := digest.QueueDueAt(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	queuedIn := time.Since(start)
	if len(queued) != 1000 {
		t.Fatalf("%d queued", len(queued))
	}

	// Sample the busy connections while the workers run.
	var active, samples, maxActive atomic.Int64
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(100 * time.Millisecond):
				var a int64
				_ = db.From(ctx).QueryRowContext(ctx, `select count(*) - 1 from pg_stat_activity
					where datname = current_database() and state = 'active'`).Scan(&a)
				active.Add(a)
				samples.Add(1)
				if a > maxActive.Load() {
					maxActive.Store(a)
				}
			}
		}
	}()

	q := queue.From(ctx)
	worker, err := q.Worker(q.DefaultConnection())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var jobTimes []time.Duration
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				job, err := worker.Reserve(ctx, []string{digest.Queue})
				if err != nil {
					t.Error(err)
					return
				}
				if job == nil {
					return
				}
				jobStart := time.Now()
				if _, err := worker.Process(ctx, job); err != nil {
					t.Error(err)
				}
				mu.Lock()
				jobTimes = append(jobTimes, time.Since(jobStart))
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	total := time.Since(start)
	close(done)
	after := snapshot()

	sent := len(emails.Emails()) - sentBefore
	var statuses string
	_ = db.From(ctx).QueryRowContext(ctx, `select string_agg(status || coalesce(' ' || reason, '') || ': ' || c, ', ')
		from (select status, reason, count(*) c from digest_sends group by 1, 2) s`).Scan(&statuses)
	p50, p95, top := percentiles(jobTimes)
	t.Logf("%d workers: %d emails (%s); queued in %s; last email after %s (%.1f digests/s)", workers, sent, statuses,
		queuedIn.Round(time.Millisecond), total.Round(time.Millisecond), float64(sent)/total.Seconds())
	t.Logf("  per job p50 %s p95 %s max %s", p50.Round(time.Millisecond), p95.Round(time.Millisecond), top.Round(time.Millisecond))
	t.Logf("  database: %d transactions, %d rows returned, %d fetched, %d inserted, %d buffer hits, %d reads; busy connections mean %.1f, max %d",
		after.commits-before.commits, after.returned-before.returned, after.fetched-before.fetched, after.inserted-before.inserted,
		after.hit-before.hit, after.read-before.read, float64(active.Load())/float64(max(1, samples.Load())), maxActive.Load())
	if sent != 1000 {
		t.Errorf("%d emails, want 1000", sent)
	}
}
