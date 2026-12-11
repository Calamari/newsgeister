package feature_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/rate"

	"app/internal/rank"
	"app/internal/rules"
	"app/internal/store"
	"app/models"
	"app/security"
	"app/services"
	"app/stream"
	"app/tests"
)

// TestStreamBenchmark measures ranking a stream of 50,000 items in the
// window from 30 subscriptions (phase 3: p95 below 150 ms). It needs an
// empty database of its own, which it fills once:
//
//	STREAM_BENCH_DATABASE_URL=postgres://…/newsgeister_bench go test ./tests/feature -run StreamBenchmark -v
func TestStreamBenchmark(t *testing.T) {
	url := os.Getenv("STREAM_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set STREAM_BENCH_DATABASE_URL to an empty database to run the stream benchmark")
	}
	client := tests.NewOn(t, url)
	ctx := client.Context()

	var userID int64
	err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'bench'").Scan(&userID)
	if err != nil {
		start := time.Now()
		for _, statement := range benchSeed {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		// The match words, as MarkReady and SaveSummary keep them.
		ids, err := db.Select[int64](ctx, "select id from items order by id")
		if err != nil {
			t.Fatal(err)
		}
		for chunk := range slices.Chunk(ids, 5000) {
			if err := services.From(ctx).Store.RefreshMatchWords(ctx, chunk...); err != nil {
				t.Fatal(err)
			}
		}
		// The updates above stand in for what the pipeline writes as an
		// item goes along, between autovacuum's rounds: the tables are
		// compacted to the live rows, as inserting them would have left them.
		for _, statement := range []string{"vacuum full items", "vacuum full item_enrichments", "analyze"} {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("seeded in %s", time.Since(start).Round(time.Second))
		if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'bench'").Scan(&userID); err != nil {
			t.Fatal(err)
		}
	}
	user, err := model.Find[models.User](ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	svc := services.From(ctx)
	now := date.Now(ctx)
	settings := user.StreamSettings()

	measure := func(name string, runs int, fn func() int) {
		for range 3 {
			fn()
		}
		times := make([]time.Duration, runs)
		var n int
		for i := range runs {
			start := time.Now()
			n = fn()
			times[i] = time.Since(start)
		}
		slices.Sort(times)
		t.Logf("%-28s n=%-6d p50 %-8s p95 %-8s max %s", name, n,
			times[runs/2].Round(100*time.Microsecond), times[runs*95/100].Round(100*time.Microsecond), times[runs-1].Round(100*time.Microsecond))
		if name == "rank (all of it)" && times[runs*95/100] > 150*time.Millisecond {
			t.Errorf("p95 %s is above 150 ms", times[runs*95/100])
		}
	}

	var candidates []rank.Candidate
	measure("candidates query", 40, func() int {
		candidates, err = svc.Store.StreamCandidates(ctx, userID, store.CandidateQuery{
			Since: now.Add(-svc.Stream.Window), Until: now,
			Limits: rank.LimitsOf(settings), Weights: rank.DefaultWeights, TasteModel: svc.Stream.TasteModel,
		})
		if err != nil {
			t.Fatal(err)
		}
		return len(candidates)
	})
	measure("scoring in Go", 40, func() int {
		return len(rank.Rank(candidates, rank.LimitsOf(settings), rank.DefaultWeights, nil, now))
	})
	measure("affinities and read items", 40, func() int {
		affinities, err := svc.Store.SourceAffinities(ctx, userID, now.Add(-stream.AffinityWindow))
		if err != nil {
			t.Fatal(err)
		}
		read, err := svc.Store.ReadClusters(ctx, userID, now.Add(-svc.Stream.Window), now)
		if err != nil {
			t.Fatal(err)
		}
		return len(affinities) + len(read)
	})
	var ranking stream.Ranking
	measure("rank (all of it)", 100, func() int {
		ranking, err = stream.Rank(ctx, &user, now, nil)
		if err != nil {
			t.Fatal(err)
		}
		return ranking.Total
	})
	measure("tiles of a block", 40, func() int {
		stories, err := stream.Stories(ctx, &user, ranking.Block(0))
		if err != nil {
			t.Fatal(err)
		}
		return len(stories)
	})
}

// benchSeed makes 30 sources with 50,000 ready items in the last three days
// and 67,000 older ones of the four days before (117,000 in the 7 days
// simulations read; random 1,024-dim embeddings, a tenth in clusters of
// two, half with a summary) and a user with 30 subscriptions, a taste,
// votes and events.
var benchSeed = []string{
	`insert into users (handle, email, password, email_verified_at, created_at, updated_at)
		values ('bench', 'bench@example.com', 'x', now(), now(), now())`,
	`insert into sources (kind, url, title, activated_at, created_at, updated_at)
		select 'rss', 'https://bench' || g || '.example/feed.xml', 'Bench ' || g, now(), now(), now() from generate_series(1, 30) g`,
	`insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
		select u.id, s.id, case when s.id % 5 = 0 then 'strong_only' else 'filter' end,
			case when s.id % 3 = 0 then array['transit', 'housing'] else '{}' end, now(), now()
		from users u cross join sources s where u.handle = 'bench'`,
	`insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		select (select min(id) from sources) + g % 30, 'https://bench.example/' || g,
			'Story ' || g || case when g % 17 = 0 then ' about transit' else '' end,
			now() - random() * interval '71 hours', 'ready', 'en', 'A short teaser of story ' || g, 3, now(), now()
		from generate_series(1, 50000) g`,
	`insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		select (select min(id) from sources) + g % 30, 'https://bench.example/older/' || g,
			'Older story ' || g || case when g % 17 = 0 then ' about transit' else '' end,
			now() - interval '73 hours' - random() * interval '94 hours', 'ready', 'en', 'A short teaser of older story ' || g, 3, now(), now()
		from generate_series(1, 67000) g`,
	`update items set cluster_id = case when id % 10 = 0 then id - 1 else id end`,
	`insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences, type, labels, embedding, embedding_model, scorer, model, rubric_version)
		select i.id, 20 + (random() * 75)::int, 20 + (random() * 75)::int, (random() * 100)::int, (random() * 100)::int,
			jsonb_build_object('ai_likelihood', random()), 'news',
			case when i.id % 7 = 0 then array['housing', 'local'] else array['economy'] end,
			(select array_agg(random() - 0.5)::vector from generate_series(1, 1024) d where i.id > 0), 'voyage-4', 'llm-sonnet', 'bench', 'v1'
		from items i`,
	// The LLM labeller's labels: the seed's labels, all labels asked.
	`update item_enrichments set trusted_labels = labels, labels_checked = array(select key from labels where active order by key)`,
	`update items set language = case when id % 4 = 0 then 'de' else 'en' end`,
	`insert into item_summaries (item_id, language, what, model, created_at)
		select id, 'en', 'What story ' || id || ' reports, in one sentence.', 'bench', now() from items where id % 2 = 0`,
	`insert into user_tastes (user_id, vector, votes, updated_at)
		select u.id, (select array_agg(random() - 0.5)::vector from generate_series(1, 1024)), 200, now() from users u where u.handle = 'bench'`,
	`insert into votes (user_id, item_id, value, created_at, updated_at)
		select u.id, i.id, case when i.id % 3 = 0 then -1 else 1 end, now(), now()
		from users u cross join (select id from items order by random() limit 200) i where u.handle = 'bench'`,
	`insert into events (user_id, item_id, kind, at)
		select u.id, i.id, case when i.n <= 500 then 'open' else 'impression' end, now() - random() * interval '48 hours'
		from users u cross join (select id, row_number() over () as n from (select id from items order by random() limit 3000) r) i
		where u.handle = 'bench'`,
	`analyze`,
}

// realisticRules are five rules a person makes early on: two on labels, a
// topic, two on signals.
var realisticRules = []string{
	`{"version":1,"name":"q1","enabled":true,"when":{"signal":"ai","gt":80},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
	`{"version":1,"name":"q2","enabled":true,"when":{"label":"economy"},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`,
	`{"version":1,"name":"q3","enabled":true,"when":{"label":"funding_announcement"},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
	`{"version":1,"name":"q4","enabled":true,"when":{"topic":"transit"},"scope":{"sources":[%[1]d]},"action":{"type":"always_show"}}`,
	`{"version":1,"name":"q5","enabled":true,"when":{"signal":"hype","gt":70},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.6}}`,
}

// TestStreamHTTPBenchmark times GET /stream for the stream benchmark's
// person (STREAM_BENCH_DATABASE_URL, see TestStreamBenchmark, which seeds
// it), with the cached ranking forgotten before each request, with 0, 5
// and 20 rules; then GET /rules with 20 rules and its counts not cached,
// and a simulation over 7 days.
func TestStreamHTTPBenchmark(t *testing.T) {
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
	user, err := model.Find[models.User](ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := db.Select[int64](ctx, `select source_id from subscriptions where user_id = $1 order by source_id limit 6`, userID)
	if err != nil {
		t.Fatal(err)
	}
	args := make([]any, len(sources))
	for i, id := range sources {
		args[i] = id
	}
	setRules := func(dsl []string) {
		exec(t, ctx, `delete from rules where user_id = $1`, userID)
		for _, r := range dsl {
			if strings.Contains(r, "%[") {
				r = fmt.Sprintf(r, args...)
			}
			exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at)
				values ($1, $2::jsonb ->> 'name', $2, true, now() - interval '3 days', now())`, userID, r)
		}
	}
	t.Cleanup(func() { exec(t, context.WithoutCancel(ctx), `delete from rules where user_id = $1`, userID) })
	reader := client.ActingAs(&user)
	now := date.Now(ctx)

	for _, set := range []struct {
		name  string
		rules []string
		limit time.Duration
	}{{"0 rules", nil, 150 * time.Millisecond}, {"5 rules", realisticRules, 150 * time.Millisecond}, {"20 rules", benchRules, 180 * time.Millisecond}} {
		setRules(set.rules)
		get := func() int {
			if err := stream.Forget(ctx, userID); err != nil {
				t.Fatal(err)
			}
			reader.Get("/stream").AssertOK()
			return len(set.rules)
		}
		// PostgreSQL's buffers warm to the new rules' columns first; the
		// ranking cache misses on every request.
		for range 5 {
			get()
		}
		p95 := timed(t, "GET /stream, cache miss, "+set.name, 100, get)
		if p95 > set.limit {
			t.Errorf("GET /stream p95 %s with %s is above %s", p95, set.name, set.limit)
		}
	}

	// benchRules are still the person's.
	if p95 := timed(t, "GET /rules, counts not cached, 20 rules", 30, func() int {
		if err := cache.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		reader.Get("/rules").AssertOK().LoadDeferredProps()
		return 20
	}); p95 > 300*time.Millisecond {
		t.Errorf("GET /rules p95 %s is above 300 ms", p95)
	}
	proposed := rules.Rule{Version: 1, Name: "Hide hype above 60", When: rules.Condition{Signal: rules.Hype, Gt: new(60)},
		Action: rules.Action{Type: rules.Hide}}
	// Cold: nothing read before. Recorded, not held to the 300 ms; the
	// agent reads the stories ahead (below).
	timed(t, "simulate a rule over 7 days, cold", 40, func() int {
		effect, err := stream.Simulate(ctx, &user, proposed, 0, now.Add(-stream.SimulationWindow), now)
		if err != nil {
			t.Fatal(err)
		}
		return effect.Hidden
	})
	// As configured outside tests: the agent's simulations share what
	// they read for 2 minutes.
	services.From(ctx).Stream.SimulationTTL = 2 * time.Minute
	// The person opens the agent for a story, which reads the stories of
	// the last 7 days in the background, and picks a quick answer a second
	// later: POST /agent/messages simulates its three proposals. 17
	// requests stay within the 20 a minute.
	var item int64
	if err := db.From(ctx).QueryRowContext(ctx, `select i.id from items i join subscriptions s on s.source_id = i.source_id
		where s.user_id = $1 and i.state = 'ready' order by i.published_at desc limit 1`, userID).Scan(&item); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		exec(t, context.WithoutCancel(ctx), `delete from agent_conversations where user_id = $1`, userID)
	})
	var answers []time.Duration
	for i := range 17 {
		if err := stream.Forget(ctx, userID); err != nil {
			t.Fatal(err)
		}
		// The handler's own limit is 10 a minute.
		if err := rate.Clear(ctx, fmt.Sprintf("agent-messages:%d", userID)); err != nil {
			t.Fatal(err)
		}
		reader.Get(fmt.Sprintf("/agent?item=%d", item)).AssertOK()
		time.Sleep(time.Second)
		start := time.Now()
		reader.From("/agent").PostJSON("/agent/messages", map[string]any{"item": item, "quick": "hype"}).
			AssertRedirectContains("/agent?conversation=")
		if i >= 2 {
			answers = append(answers, time.Since(start))
		}
	}
	var quick int
	_ = db.From(ctx).QueryRowContext(ctx, `select count(*) from agent_messages m join agent_conversations c on c.id = m.conversation_id
		where c.user_id = $1 and m.role = 'quick'`, userID).Scan(&quick)
	if quick != 17 {
		t.Fatalf("%d quick answers, want 17", quick)
	}
	slices.Sort(answers)
	p95 := answers[len(answers)*95/100]
	t.Logf("%-36s n=%-7d p50 %-9s p95 %-9s max %s", "quick answer, agent page open 1 s", 3,
		answers[len(answers)/2].Round(100*time.Microsecond), p95.Round(100*time.Microsecond), answers[len(answers)-1].Round(100*time.Microsecond))
	if p95 > 300*time.Millisecond {
		t.Errorf("quick answer p95 %s is above 300 ms", p95)
	}
	// The proposals of one answer share the stories and the ranking with
	// the person's rules: a quick answer's three rules.
	timed(t, "simulate 3 rules of one answer", 20, func() int {
		sim, err := stream.NewSimulator(ctx, &user, 0, now.Add(-stream.SimulationWindow), now)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, gt := range []int{60, 70, 80} {
			r := proposed
			r.When.Gt = new(gt)
			effect, err := sim.Simulate(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			n += effect.Hidden
		}
		return n
	})
}

// TestStreamCSPBenchmark times GET /stream (cache miss, no rules) with and
// without the security headers middleware, on the stream benchmark's
// database (see TestStreamBenchmark), in alternating rounds so both see
// the same buffers: phase 8a, no regression from the CSP nonce.
func TestStreamCSPBenchmark(t *testing.T) {
	url := os.Getenv("STREAM_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set STREAM_BENCH_DATABASE_URL to the stream benchmark's database")
	}
	with := tests.NewOn(t, url)
	without := tests.NewOnWith(t, url, func(o *laravel.Options) {
		middleware := o.Middleware
		o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
			middleware(m, cfg)
			m.Global.Remove(security.Headers{})
		}
	})
	ctx := with.Context()
	var userID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'bench'").Scan(&userID); err != nil {
		t.Fatal("run TestStreamBenchmark first to seed the database: ", err)
	}
	user, err := model.Find[models.User](ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, ctx, `delete from rules where user_id = $1`, userID)
	readers := map[string]*laraveltest.Client{"with": with.ActingAs(&user), "without": without.ActingAs(&user)}
	// Each app has its own cache: forget the ranking in the one asked.
	contexts := map[string]context.Context{"with": with.Context(), "without": without.Context()}
	readers["with"].Get("/stream").AssertOK().AssertHeaderPresent("Content-Security-Policy")
	readers["without"].Get("/stream").AssertOK().AssertHeaderMissing("Content-Security-Policy")
	times := map[string][]time.Duration{}
	for round := range 200 {
		for _, name := range []string{"with", "without"} {
			if round%2 == 1 {
				name = map[string]string{"with": "without", "without": "with"}[name]
			}
			if err := stream.Forget(contexts[name], userID); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			readers[name].Get("/stream").AssertOK()
			if round >= 10 {
				times[name] = append(times[name], time.Since(start))
			}
		}
	}
	p95 := map[string]time.Duration{}
	for name, d := range times {
		slices.Sort(d)
		p95[name] = d[len(d)*95/100]
		t.Logf("GET /stream %-8s CSP: n=%d p50 %s p95 %s", name, len(d), d[len(d)/2].Round(100*time.Microsecond), p95[name].Round(100*time.Microsecond))
	}
	// Noise between rounds is a few ms; a nonce and six headers cost microseconds.
	if p95["with"] > p95["without"]+10*time.Millisecond {
		t.Errorf("GET /stream p95 with CSP %s, without %s", p95["with"], p95["without"])
	}
}
