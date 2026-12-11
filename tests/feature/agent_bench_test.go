package feature_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/internal/ai"
	"app/internal/ai/decide"
	"app/internal/ai/enrich"
	"app/internal/rank"
	"app/internal/rules"
	"app/jobs"
	"app/models"
	"app/services"
	"app/stream"
	"app/tests"
)

func timed(t *testing.T, name string, runs int, fn func() int) time.Duration {
	t.Helper()
	for range 2 {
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
	p95 := times[runs*95/100]
	t.Logf("%-36s n=%-7d p50 %-9s p95 %-9s max %s", name, n,
		times[runs/2].Round(100*time.Microsecond), p95.Round(100*time.Microsecond), times[runs-1].Round(100*time.Microsecond))

	return p95
}

// benchRules are 20 rules of every kind the agent makes: signals, labels,
// topics, types, sources and groups, with every action.
var benchRules = []string{
	`{"version":1,"name":"r1","enabled":true,"when":{"all":[{"signal":"ai","gt":80},{"signal":"facts","lt":40}]},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
	`{"version":1,"name":"r2","enabled":true,"when":{"label":"economy"},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.3}}`,
	`{"version":1,"name":"r3","enabled":true,"when":{"topic":"transit"},"scope":{"sources":[%[1]d]},"action":{"type":"always_show"}}`,
	`{"version":1,"name":"r4","enabled":true,"when":{"signal":"hype","gt":90},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
	`{"version":1,"name":"r5","enabled":true,"when":{"any":[{"label":"housing"},{"topic":"housing"}]},"scope":{"sources":"any"},"action":{"type":"boost","factor":1.5}}`,
	`{"version":1,"name":"r6","enabled":true,"when":{"not":{"signal":"facts","gte":30}},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`,
	`{"version":1,"name":"r7","enabled":true,"when":{"type":"opinion"},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.7}}`,
	`{"version":1,"name":"r8","enabled":true,"when":{"language":"de"},"scope":{"sources":"any"},"action":{"type":"boost","factor":1.2}}`,
	`{"version":1,"name":"r9","enabled":true,"when":{"signal":"hype","gt":70},"scope":{"sources":[%[1]d,%[2]d]},"action":{"type":"hide"}}`,
	`{"version":1,"name":"r10","enabled":true,"when":{},"scope":{"sources":[%[3]d]},"action":{"type":"downrank","factor":0.4}}`,
	`{"version":1,"name":"r11","enabled":true,"when":{"label":"local"},"scope":{"sources":[%[4]d]},"action":{"type":"boost","factor":2}}`,
	`{"version":1,"name":"r12","enabled":true,"when":{"topic":"night bus"},"scope":{"sources":"any"},"action":{"type":"boost","factor":1.3}}`,
	`{"version":1,"name":"r13","enabled":true,"when":{"all":[{"signal":"ai","gt":60},{"label":"economy"}]},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.6}}`,
	`{"version":1,"name":"r14","enabled":true,"when":{"signal":"facts","gt":85},"scope":{"sources":"any"},"action":{"type":"boost","factor":1.4}}`,
	`{"version":1,"name":"r15","enabled":true,"when":{"any":[{"topic":"election"},{"topic":"budget"}]},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.8}}`,
	`{"version":1,"name":"r16","enabled":true,"when":{"label":"funding_announcement"},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
	`{"version":1,"name":"r17","enabled":true,"when":{"signal":"hype","lt":10},"scope":{"sources":"any"},"action":{"type":"boost","factor":1.1}}`,
	`{"version":1,"name":"r18","enabled":true,"when":{"source":%[5]d},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.9}}`,
	`{"version":1,"name":"r19","enabled":true,"when":{"not":{"label":"economy"}},"scope":{"sources":[%[6]d]},"action":{"type":"boost","factor":1.2}}`,
	`{"version":1,"name":"r20","enabled":true,"when":{"all":[{"signal":"hype","gt":50},{"signal":"ai","gt":50},{"signal":"facts","lt":60}]},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`,
}

// TestRulesBenchmark adds 20 enabled rules to the stream benchmark's
// person (STREAM_BENCH_DATABASE_URL, see TestStreamBenchmark, which seeds
// it) and measures ranking with them, a simulation over 7 days and a
// label backfill with the fake labeller.
func TestRulesBenchmark(t *testing.T) {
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
	var sources []any
	rows, err := db.From(ctx).QueryContext(ctx, `select source_id from subscriptions where user_id = $1 order by source_id limit 6`, userID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		sources = append(sources, id)
	}
	rows.Close()
	var n int
	_ = db.From(ctx).QueryRowContext(ctx, `select count(*) from rules where user_id = $1`, userID).Scan(&n)
	if n == 0 {
		for _, r := range benchRules {
			if strings.Contains(r, "%[") {
				r = fmt.Sprintf(r, sources...)
			}
			if _, err := rules.Parse([]byte(r)); err != nil {
				t.Fatal(err, r)
			}
			exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, $2::jsonb ->> 'name', $2, true, now() - interval '3 days', now())`, userID, r)
		}
	}
	user, err := model.Find[models.User](ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	svc := services.From(ctx)
	now := date.Now(ctx)
	enabled, err := svc.Store.EnabledRules(ctx, userID)
	if err != nil || len(enabled) != 20 {
		t.Fatalf("%d rules, %v", len(enabled), err)
	}
	set := rules.Compile(enabled)
	settings := user.StreamSettings()

	var candidates []rank.Candidate
	timed(t, "candidates query, 20 rules", 40, func() int {
		candidates, err = stream.Candidates(ctx, &user, now.Add(-svc.Stream.Window), now, set, false)
		if err != nil {
			t.Fatal(err)
		}
		return len(candidates)
	})
	timed(t, "scoring in Go, 20 rules", 40, func() int {
		return len(rank.Rank(candidates, rank.LimitsOf(settings), rank.DefaultWeights, set, now))
	})
	if p95 := timed(t, "rank (all of it), 20 rules", 100, func() int {
		ranking, err := stream.Rank(ctx, &user, now, nil)
		if err != nil {
			t.Fatal(err)
		}
		return ranking.Total
	}); p95 > 150*time.Millisecond {
		t.Errorf("rank p95 %s is above 150 ms", p95)
	}
	proposed := rules.Rule{Version: 1, Name: "Hide hype above 60", When: rules.Condition{Signal: rules.Hype, Gt: new(60)},
		Action: rules.Action{Type: rules.Hide}}
	// Cold, reading the stories of 7 days, and on stories already read
	// (the agent reads them ahead and shares them, stream.SharedSimulator).
	timed(t, "simulate a rule over 7 days, cold", 40, func() int {
		effect, err := stream.Simulate(ctx, &user, proposed, 0, now.Add(-stream.SimulationWindow), now)
		if err != nil {
			t.Fatal(err)
		}
		return effect.Hidden
	})
	sim, err := stream.NewSimulator(ctx, &user, 0, now.Add(-stream.SimulationWindow), now)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		name string
		gt   int
	}{{"narrow (hype above 80)", 80}, {"broad (hype above 30)", 30}} {
		rule := proposed
		rule.When.Gt = new(r.gt)
		if p95 := timed(t, "simulate on stories read, "+r.name, 40, func() int {
			effect, err := sim.Simulate(ctx, rule)
			if err != nil {
				t.Fatal(err)
			}
			return effect.Hidden
		}); p95 > 300*time.Millisecond {
			t.Errorf("simulation p95 %s is above 300 ms", p95)
		}
	}

	// The backfill of a new label, with the keyword fake as labeller.
	exec(t, ctx, `insert into labels (key, description, created_at) values ('bench_transit', 'About transit.', now()) on conflict do nothing`)
	labeller := decide.Keywords{Scorer: "llm-fake", Gateway: svc.AI.Gateway, Task: ai.TaskLabels}
	ids, err := svc.Store.LabelBackfillBatch(ctx, "bench_transit", now.Add(-7*24*time.Hour), labeller.Name(), 2000)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for _, id := range ids {
		if err := enrich.Label(ctx, svc.Store, labeller, id); err != nil {
			t.Fatal(err)
		}
	}
	took := time.Since(start)
	t.Logf("label backfill, fake labeller: %d stories in %s, %.0f stories/s", len(ids), took.Round(time.Millisecond), float64(len(ids))/took.Seconds())

}

// TestLayaLabellerBenchmark times Laya as a labeller of all active labels
// in one call, over 20 real articles of the database at
// LAYA_LABELS_DATABASE_URL (the dev database; only ai_calls are written). Laya's
// labels are stored only, never shown or matched.
func TestLayaLabellerBenchmark(t *testing.T) {
	url := os.Getenv("LAYA_LABELS_DATABASE_URL")
	if url == "" {
		t.Skip("set LAYA_LABELS_DATABASE_URL to a database with articles, and run make laya")
	}
	client := tests.NewOn(t, url, laraveltest.Env(map[string]string{"AI_FAKE": "false"}))
	ctx := client.Context()
	svc := services.From(ctx)
	{
		laya, err := svc.AI.Decider("laya-multilingual", ai.TaskLabels)
		if err != nil {
			t.Fatal(err)
		}
		texts := []string{}
		rows, err := db.From(ctx).QueryContext(ctx, `select i.title || E'\n\n' || coalesce(c.text, i.feed_content, '') from items i
			join item_contents c on c.item_id = i.id where i.state = 'ready' order by i.id desc limit 20`)
		if err == nil {
			for rows.Next() {
				var s string
				_ = rows.Scan(&s)
				texts = append(texts, s)
			}
			rows.Close()
		}
		labels, err := svc.Store.ActiveLabels(ctx)
		if err != nil || len(texts) == 0 {
			t.Fatalf("%d texts, %v", len(texts), err)
		}
		i := 0
		timed(t, fmt.Sprintf("Laya, %d labels per call", len(labels)), len(texts)-2, func() int {
			_, err := laya.Decide(ctx, texts[i%len(texts)], enrich.LabelQuestions(labels))
			i++
			if err != nil {
				t.Fatal(err)
			}
			return len(labels)
		})
	}
}

// TestStatsBenchmark seeds a heavy reader (50 sources, a year of stories
// and about 2 million events) and 1,000 other people in an empty database
// (STATS_BENCH_DATABASE_URL), rolls up the year, and times the rollup of
// one day for everyone and the Stats queries per period.
func TestStatsBenchmark(t *testing.T) {
	url := os.Getenv("STATS_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set STATS_BENCH_DATABASE_URL to an empty database to run the stats benchmark")
	}
	client := tests.NewOn(t, url)
	ctx := client.Context()
	var userID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'heavy'").Scan(&userID); err != nil {
		start := time.Now()
		if err := services.From(ctx).Store.EnsureEventPartitions(ctx, date.Now(ctx).AddDate(0, -13, 0), 15); err != nil {
			t.Fatal(err)
		}
		for _, statement := range statsSeed {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		t.Logf("seeded in %s", time.Since(start).Round(time.Second))
		if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'heavy'").Scan(&userID); err != nil {
			t.Fatal(err)
		}
		start = time.Now()
		if err := rollUpEverything(ctx); err != nil {
			t.Fatal(err)
		}
		t.Logf("first rollup (a year, everyone) in %s", time.Since(start).Round(time.Second))
	}
	var events, rows int
	_ = db.From(ctx).QueryRowContext(ctx, `select count(*) from events where user_id = $1`, userID).Scan(&events)
	_ = db.From(ctx).QueryRowContext(ctx, `select count(*) from stats_daily`).Scan(&rows)
	t.Logf("heavy reader: %d events; stats_daily: %d rows", events, rows)

	st := services.From(ctx).Store
	var everyone []int64
	r, err := db.From(ctx).QueryContext(ctx, `select distinct user_id from subscriptions`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		var id int64
		_ = r.Scan(&id)
		everyone = append(everyone, id)
	}
	r.Close()
	yesterday := date.Now(ctx).UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
	timed(t, fmt.Sprintf("rollup of one day, %d people", len(everyone)), 10, func() int {
		n, err := st.RollUpStats(ctx, everyone, yesterday, yesterday.AddDate(0, 0, 1), services.From(ctx).Stream.Window)
		if err != nil {
			t.Fatal(err)
		}
		return int(n)
	})
	today := yesterday.AddDate(0, 0, 1)
	timed(t, "live stats of today, heavy reader", 40, func() int {
		live, err := st.LiveStats(ctx, userID, today, date.Now(ctx), services.From(ctx).Stream.Window)
		if err != nil {
			t.Fatal(err)
		}
		return len(live)
	})
	for _, days := range []int{7, 30, 400} {
		timed(t, fmt.Sprintf("rolled stats of %d days", days), 40, func() int {
			rolled, err := st.RolledStats(ctx, userID, today.AddDate(0, 0, -days), today)
			if err != nil {
				t.Fatal(err)
			}
			return len(rolled)
		})
	}
	heavy, err := model.Find[models.User](ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	reader := client.ActingAs(&heavy)
	for _, period := range []string{"7d", "30d", "all"} {
		if p95 := timed(t, "GET /stats?period="+period, 60, func() int {
			reader.Get("/stats?period=" + period).AssertOK()
			return 1
		}); p95 > 200*time.Millisecond {
			t.Errorf("GET /stats?period=%s p95 %s is above 200 ms", period, p95)
		}
	}
}

// rollUpEverything runs the rollup job's first run: every day for
// everyone, in pieces of people and days.
func rollUpEverything(ctx context.Context) error {
	if _, err := db.Exec(ctx, `delete from stats_rollups`); err != nil {
		return err
	}

	return (jobs.RollUpStats{}).Handle(ctx)
}

// statsSeed: 50 sources with 30 stories a day each for a year (547,500
// ready items, scored), a heavy reader following all 50 for a year with
// about 2 million events (impressions and opens) and 4,000 votes, and
// 1,000 people following 30 sources each since 40 days, with a few events.
var statsSeed = []string{
	`insert into users (handle, email, password, email_verified_at, created_at, updated_at)
		values ('heavy', 'heavy@example.com', 'x', now(), now() - interval '1 year', now())`,
	`insert into users (handle, email, password, email_verified_at, created_at, updated_at)
		select 'reader' || g, 'reader' || g || '@example.com', 'x', now(), now() - interval '40 days', now() from generate_series(1, 1000) g`,
	`insert into sources (kind, url, title, activated_at, created_at, updated_at)
		select 'rss', 'https://stats' || g || '.example/feed.xml', 'Stats ' || g, now(), now(), now() from generate_series(1, 50) g`,
	`insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
		select u.id, s.id, 'filter', '{}', now() - interval '366 days', now() from users u cross join sources s where u.handle = 'heavy'`,
	`insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
		select u.id, s.id, 'filter', '{}', now() - interval '40 days', now()
		from users u cross join sources s where u.handle like 'reader%' and (s.id + u.id) % 5 <> 0 and (s.id + u.id) % 5 <> 1`,
	`insert into items (source_id, url, title, published_at, state, language, created_at, updated_at)
		select (select min(id) from sources) + g % 50, 'https://stats.example/' || g, 'Story ' || g,
			now() - (g::float / 547500) * interval '365 days', 'ready', 'en', now(), now()
		from generate_series(1, 547500) g`,
	`update items set cluster_id = case when id % 10 = 0 then id - 1 else id end`,
	`insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences, type, labels, scorer, model, rubric_version, trusted_labels, labels_checked)
		select i.id, 20 + (i.id * 7) % 75, 20 + (i.id * 11) % 75, (i.id * 13) % 100, (i.id * 17) % 100,
			jsonb_build_object('ai_likelihood', ((i.id * 19) % 100) / 100.0), 'news', '{}',
			case when i.id % 3 = 0 then 'llm-sonnet' else 'laya-multilingual' end, 'bench', 'v1',
			case when i.id % 7 = 0 then array['economy'] else '{}' end, array['economy']
		from items i`,
	// About 2 million events of the heavy reader: impressions of 9 in 10
	// stories, four times each, and opens of 1 in 10.
	`insert into events (user_id, item_id, kind, at)
		select u.id, i.id, 'impression', i.published_at + (r * interval '5 hours')
		from users u, items i, generate_series(1, 4) r where u.handle = 'heavy' and i.id % 10 < 9`,
	`insert into events (user_id, item_id, kind, at)
		select u.id, i.id, 'open', i.published_at + interval '7 hours'
		from users u, items i where u.handle = 'heavy' and i.id % 10 = 1`,
	`insert into votes (user_id, item_id, value, created_at, updated_at)
		select u.id, i.id, case when i.id % 3 = 0 then -1 else 1 end, i.published_at, i.published_at
		from users u, items i where u.handle = 'heavy' and i.id % 137 = 0`,
	`insert into events (user_id, item_id, kind, at)
		select u.id, i.id, 'impression', i.published_at + interval '2 hours'
		from users u join subscriptions s on s.user_id = u.id join items i on i.source_id = s.source_id
		where u.handle like 'reader%' and i.published_at > now() - interval '3 days' and (i.id + u.id) % 50 = 0`,
	`analyze`,
}
