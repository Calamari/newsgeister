package feature_test

import (
	"os"
	"slices"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/rank"
	"app/internal/store"
	"app/models"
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
			Since: now.Add(-svc.Stream.Window), Until: now, Language: settings.SummaryLanguage,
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
// (random 1,024-dim embeddings, a tenth in clusters of two, half with a
// summary) and a user with 30 subscriptions, a taste, votes and events.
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
	`update items set cluster_id = case when id % 10 = 0 then id - 1 else id end`,
	`insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences, type, labels, embedding, embedding_model, scorer, model, rubric_version)
		select i.id, 20 + (random() * 75)::int, 20 + (random() * 75)::int, (random() * 100)::int, (random() * 100)::int,
			jsonb_build_object('ai_likelihood', random()), 'news',
			case when i.id % 7 = 0 then array['housing', 'local'] else array['economy'] end,
			(select array_agg(random() - 0.5)::vector from generate_series(1, 1024) d where i.id > 0), 'voyage-4', 'llm-sonnet', 'bench', 'v1'
		from items i`,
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
