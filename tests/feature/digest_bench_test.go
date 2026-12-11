package feature_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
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

	return digestBenchClientWith(t, func(*laravel.Options) {}, with...)
}

// digestBenchClientWith is digestBenchClient on options changed from
// bootstrap.Options (a mailer of the benchmark's own).
func digestBenchClientWith(t *testing.T, change func(*laravel.Options), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	url := os.Getenv("DIGEST_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set DIGEST_BENCH_DATABASE_URL to the stream benchmark's database to run the digest benchmarks")
	}
	client := tests.NewOnWith(t, url, change, with...)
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

// digestBench200Seed adds 150 sources of 500 items each (in the 3-day
// window, scored, a tenth in clusters, half summarised) and a person who
// follows those and the 50 of the digest benchmark: 200 subscriptions.
var digestBench200Seed = []string{
	`insert into sources (kind, url, title, activated_at, created_at, updated_at)
		select 'rss', 'https://wide' || g || '.example/feed.xml', 'Wide ' || g, now(), now(), now() from generate_series(1, 150) g`,
	`insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		select s.id, 'https://wide.example/more/' || s.id || '/' || g, 'Wide story ' || g,
			now() - random() * interval '71 hours', 'ready', 'en', 'A short teaser of wide story ' || g, 3, now(), now()
		from sources s cross join generate_series(1, 500) g where s.title like 'Wide %'`,
	`update items set cluster_id = case when id % 10 = 0 then id - 1 else id end where cluster_id is null`,
	`insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences, type, labels, embedding, embedding_model, scorer, model, rubric_version)
		select i.id, 20 + (random() * 75)::int, 20 + (random() * 75)::int, (random() * 100)::int, (random() * 100)::int,
			jsonb_build_object('ai_likelihood', random()), 'news', array['economy'],
			(select array_agg(random() - 0.5)::vector from generate_series(1, 1024) d where i.id > 0), 'voyage-4', 'llm-sonnet', 'bench', 'v1'
		from items i where not exists (select from item_enrichments e where e.item_id = i.id)`,
	`update item_enrichments set trusted_labels = labels, labels_checked = array(select key from labels where active order by key)
		where trusted_labels is null`,
	`insert into item_summaries (item_id, language, what, model, created_at)
		select id, 'en', 'What story ' || id || ' reports.', 'bench', now() from items i
		where id % 2 = 0 and not exists (select from item_summaries s where s.item_id = i.id)`,
	`insert into users (handle, email, password, email_verified_at, created_at, updated_at)
		values ('digest_bench200', 'digest_bench200@example.com', 'x', now(), now(), now())`,
	`insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
		select u.id, s.id, 'filter', '{}', now(), now()
		from users u cross join sources s where u.handle = 'digest_bench200' and (s.title like 'Bench %' or s.title like 'Wide %')`,
	`insert into user_tastes (user_id, vector, votes, updated_at)
		select u.id, t.vector, 200, now() from users u, user_tastes t join users b on b.id = t.user_id and b.handle = 'digest_bench'
		where u.handle = 'digest_bench200'`,
	`vacuum analyze items`, `vacuum analyze item_enrichments`, `analyze`,
}

// TestDigestBuildBenchmark times building one digest (candidates, ranking,
// the tiles, recommendations) and rendering its email, for a person with
// 50 subscriptions (p95 below 500 ms) and one with 200, each on a usual
// morning and back after 14 days away (the last digest covered until
// then, so the whole 3-day window is new).
func TestDigestBuildBenchmark(t *testing.T) {
	client := digestBenchClient(t)
	ctx := client.Context()
	var n int
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from users where handle = 'digest_bench200'").Scan(&n)
	if n == 0 {
		start := time.Now()
		for _, statement := range digestBench200Seed {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		exec(t, ctx, `update items set ready_at = published_at + interval '10 minutes' where ready_at is distinct from published_at + interval '10 minutes'`)
		t.Logf("added 150 sources in %s", time.Since(start).Round(time.Second))
	}
	for _, handle := range []string{"digest_bench", "digest_bench200"} {
		for _, away := range []bool{false, true} {
			name := handle + ", a usual morning"
			if away {
				name = handle + ", 14 days away"
			}
			t.Run(name, func(t *testing.T) {
				exec(t, ctx, `delete from digest_sends where user_id = (select id from users where handle = $1)`, handle)
				if away {
					exec(t, ctx, `insert into digest_sends (user_id, local_date, due_at, status, covers_until, created_at, updated_at)
						select id, (now() - interval '14 days')::date, now() - interval '14 days', 'sent', now() - interval '14 days', now(), now()
						from users where handle = $1`, handle)
				}
				r95 := timeDigest(t, client, handle)
				exec(t, ctx, `delete from digest_sends where user_id = (select id from users where handle = $1)`, handle)
				if handle == "digest_bench" && !away && r95 > 500*time.Millisecond {
					t.Errorf("p95 %s is above 500 ms", r95)
				}
			})
		}
	}
}

// timeDigest builds and renders the person's digest 40 times and returns
// the p95.
func timeDigest(t *testing.T, client *laraveltest.Client, handle string) time.Duration {
	t.Helper()
	ctx := client.Context()
	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = $1", handle).Scan(&id); err != nil {
		t.Fatal(err)
	}
	user, err := model.Find[models.User](ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var subscriptions, ready, window int
	_ = db.From(ctx).QueryRowContext(ctx, `select (select count(*) from subscriptions where user_id = $1),
		(select count(*) from items i join subscriptions s on s.source_id = i.source_id
			where s.user_id = $1 and i.ready_at > now() - interval '24 hours'),
		(select count(*) from items i join subscriptions s on s.source_id = i.source_id
			where s.user_id = $1 and coalesce(i.published_at, i.created_at) > now() - interval '3 days')`, id).
		Scan(&subscriptions, &ready, &window)
	t.Logf("%d subscriptions; %d items ready in the last 24 hours, %d in the 3-day window", subscriptions, ready, window)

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

	return r95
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

// TestDigestLostQueryBenchmark times the scheduler's look for lost
// digests on 3 million records (100,000 people, 30 days each, all sent)
// with 1,000 of today's queued or sending, with the partial index on open
// records and, for comparison, without it: p95 below 50 ms with it.
func TestDigestLostQueryBenchmark(t *testing.T) {
	client := digestBenchClient(t)
	ctx := client.Context()
	st := services.From(ctx).Store
	var n int
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from users where handle like 'due\\_%'").Scan(&n)
	if n < 100_000 {
		exec(t, ctx, `insert into users (handle, email, password, email_verified_at, created_at, updated_at)
			select 'due_' || g, 'due_' || g || '@example.com', 'x', now(), now(), now() from generate_series(1, 100000) g`)
	}
	now := date.Now(ctx).UTC()
	var sends int
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from digest_sends").Scan(&sends)
	if sends < 3_000_000 {
		start := time.Now()
		exec(t, ctx, `delete from digest_sends`)
		exec(t, ctx, `
			insert into digest_sends (user_id, local_date, due_at, status, stories, covers_until, created_at, updated_at, sent_at)
			select u.id, ($1::timestamp - d * interval '1 day')::date, $1::timestamp - d * interval '1 day', 'sent', 7,
				$1::timestamp - d * interval '1 day', $1::timestamp - d * interval '1 day', $1::timestamp - d * interval '1 day',
				$1::timestamp - d * interval '1 day'
			from users u cross join generate_series(1, 30) d where u.handle like 'due\_%'`, now)
		exec(t, ctx, `vacuum analyze digest_sends`)
		t.Logf("added 3,000,000 digest records in %s", time.Since(start).Round(time.Second))
	}
	// Today: 1,000 open records an hour old (500 queued, 500 sending after
	// a failure); the rest of today's are sent.
	exec(t, ctx, `delete from digest_sends where local_date = $1::date`, now)
	exec(t, ctx, `
		insert into digest_sends (user_id, local_date, due_at, status, attempts, created_at, updated_at)
		select id, $1::date, $1::timestamp - interval '1 hour', case when n % 2 = 0 then 'queued' else 'sending' end, n % 2,
			$1::timestamp - interval '1 hour', $1::timestamp - interval '1 hour'
		from (select id, row_number() over (order by id) n from users where handle like 'due\_%' order by id limit 1000) u`, now)
	exec(t, ctx, `analyze digest_sends`)
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from digest_sends").Scan(&sends)
	t.Logf("%d digest records", sends)

	measure := func(name string, dropIndex bool) {
		var times []time.Duration
		var plan []string
		for i := range 53 {
			var elapsed time.Duration
			err := db.Transaction(ctx, func(ctx context.Context) error {
				if dropIndex {
					if _, err := db.Exec(ctx, "drop index digest_sends_open_index"); err != nil {
						return err
					}
				}
				if i == 0 {
					rows, err := db.Select[string](ctx, `explain (analyze, buffers, costs off)
						select id from digest_sends
						where status in ('queued', 'sending') and due_at > $1::timestamp - interval '48 hours'
							and (delivering_until is null or delivering_until < $1::timestamp)
							and updated_at < case when status = 'sending' and attempts > 0 then $1::timestamp - interval '40 minutes'
								else $1::timestamp - interval '10 minutes' end
						order by due_at limit 500 for update skip locked`, now)
					if err != nil {
						return err
					}
					plan = rows
				}
				start := time.Now()
				lost, err := st.LostDigests(ctx, now, 10*time.Minute, 40*time.Minute, 500)
				elapsed = time.Since(start)
				if err != nil {
					return err
				}
				if len(lost) != 500 {
					return fmt.Errorf("%d lost, want 500", len(lost))
				}
				return errRollback
			})
			if err != errRollback {
				t.Fatal(err)
			}
			if i >= 3 {
				times = append(times, elapsed)
			}
		}
		p50, p95, top := percentiles(times)
		t.Logf("%-36s p50 %-8s p95 %-8s max %s", name, p50.Round(10*time.Microsecond), p95.Round(10*time.Microsecond), top.Round(10*time.Microsecond))
		for _, line := range plan {
			t.Logf("    %s", line)
		}
		if !dropIndex && p95 > 50*time.Millisecond {
			t.Errorf("%s: p95 %s is above 50 ms", name, p95)
		}
	}
	measure("lost query, with the open index", false)
	measure("lost query, without it", true)
	exec(t, ctx, `delete from digest_sends`)
}

var errRollback = fmt.Errorf("rolled back")

// latencyMail is a mailer that takes latency for each email, as a
// provider's HTTPS call does, and counts what it sent.
type latencyMail struct {
	latency time.Duration
	sent    *atomic.Int64
}

func (m latencyMail) Send(ctx context.Context, _ *mail.Email) error {
	select {
	case <-time.After(m.latency):
	case <-ctx.Done():
		return ctx.Err()
	}
	m.sent.Add(1)

	return nil
}

// benchList reads a comma-separated list from the environment.
func benchList[T any](t *testing.T, name, fallback string, parse func(string) (T, error)) []T {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		raw = fallback
	}
	var out []T
	for part := range strings.SplitSeq(raw, ",") {
		v, err := parse(strings.TrimSpace(part))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, v)
	}

	return out
}

// TestDigestPeakBenchmark: 1,000 people due in the same minute, each with
// 30 of the 50 sources and a taste. The scheduler queues them on the
// database queue; a worker with DIGEST_BENCH_SLOTS slots on the digest
// queue (2, the default worker's) builds and sends them through a mailer
// that takes DIGEST_BENCH_MAIL_LATENCY per email (0 and 300 ms). It
// reports the time to the last email and what the database did meanwhile.
// With DIGEST_BENCH_MARKER set it writes "start" and "done" to that file,
// for a load script measuring the stream meanwhile.
func TestDigestPeakBenchmark(t *testing.T) {
	var sent atomic.Int64
	mailer := &latencyMail{sent: &sent}
	client := digestBenchClientWith(t, func(o *laravel.Options) {
		register := o.Register
		o.Register = func(app *laravel.Registrar) error {
			if err := register(app); err != nil {
				return err
			}
			app.Mailer("latency", mailer)
			return nil
		}
	}, laraveltest.Env(map[string]string{"QUEUE_CONNECTION": "database", "MAIL_MAILER": "latency"}))
	ctx := client.Context()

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
	for _, latency := range benchList(t, "DIGEST_BENCH_MAIL_LATENCY", "0s,300ms", time.ParseDuration) {
		for _, slots := range benchList(t, "DIGEST_BENCH_SLOTS", "2", strconv.Atoi) {
			t.Run(fmt.Sprintf("%s mailer, %d slots", latency, slots), func(t *testing.T) {
				mailer.latency = latency
				peakRound(t, client, &sent, slots)
			})
		}
	}
}

func peakRound(t *testing.T, client *laraveltest.Client, sentCount *atomic.Int64, workers int) {
	ctx := client.Context()
	sentBefore := sentCount.Load()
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
	marker := os.Getenv("DIGEST_BENCH_MARKER")
	if marker != "" {
		_ = os.WriteFile(marker, []byte("start\n"), 0o644)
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

	// Sample the busy connections, and those idle in a transaction (none
	// should wait on the mailer), while the workers run.
	var active, idle, samples, maxActive, maxIdle atomic.Int64
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(100 * time.Millisecond):
				var a, it int64
				_ = db.From(ctx).QueryRowContext(ctx, `select count(*) filter (where state = 'active') - 1,
					count(*) filter (where state = 'idle in transaction')
					from pg_stat_activity where datname = current_database()`).Scan(&a, &it)
				active.Add(a)
				idle.Add(it)
				samples.Add(1)
				if a > maxActive.Load() {
					maxActive.Store(a)
				}
				if it > maxIdle.Load() {
					maxIdle.Store(it)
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
	if marker != "" {
		_ = os.WriteFile(marker, []byte("done\n"), 0o644)
	}

	sent := sentCount.Load() - sentBefore
	var statuses string
	_ = db.From(ctx).QueryRowContext(ctx, `select string_agg(status || coalesce(' ' || reason, '') || ': ' || c, ', ')
		from (select status, reason, count(*) c from digest_sends group by 1, 2) s`).Scan(&statuses)
	p50, p95, top := percentiles(jobTimes)
	rate := float64(sent) / total.Seconds()
	t.Logf("%d slots: %d emails (%s); queued in %s; last email after %s (%.1f digests/s; 10,000 would take %s)", workers, sent, statuses,
		queuedIn.Round(time.Millisecond), total.Round(time.Millisecond), rate, (time.Duration(10_000/rate) * time.Second).Round(time.Second))
	t.Logf("  per job p50 %s p95 %s max %s", p50.Round(time.Millisecond), p95.Round(time.Millisecond), top.Round(time.Millisecond))
	t.Logf("  database: %d transactions, %d rows returned, %d fetched, %d inserted, %d buffer hits, %d reads; busy connections mean %.1f, max %d; idle in a transaction mean %.1f, max %d",
		after.commits-before.commits, after.returned-before.returned, after.fetched-before.fetched, after.inserted-before.inserted,
		after.hit-before.hit, after.read-before.read, float64(active.Load())/float64(max(1, samples.Load())), maxActive.Load(),
		float64(idle.Load())/float64(max(1, samples.Load())), maxIdle.Load())
	if sent != 1000 {
		t.Errorf("%d emails, want 1000", sent)
	}
}
