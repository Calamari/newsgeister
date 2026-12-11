package feature_test

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/tests"
)

// TestSocialBenchmark measures the social lists on 10,000 people, 200,000
// recommendations and 500,000 comments, for a person with 1,000 friends
// (phase 5: friends' feed and inbox p95 below 100 ms, the public page signed
// out below 80 ms, handle search below 50 ms). It needs an empty database of
// its own, which it fills once:
//
//	SOCIAL_BENCH_DATABASE_URL=postgres://…/newsgeister_social_bench go test ./tests/feature -run SocialBenchmark -v -timeout 30m
func TestSocialBenchmark(t *testing.T) {
	url := os.Getenv("SOCIAL_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set SOCIAL_BENCH_DATABASE_URL to an empty database to run the social benchmark")
	}
	client := tests.NewOn(t, url)
	ctx := client.Context()

	var benchID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'bench'").Scan(&benchID); err != nil {
		start := time.Now()
		for _, statement := range socialBenchSeed {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		t.Logf("seeded in %s", time.Since(start).Round(time.Second))
		if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'bench'").Scan(&benchID); err != nil {
			t.Fatal(err)
		}
	}
	for _, check := range []struct {
		name  string
		query string
	}{
		{"people", "select count(*) from users"},
		{"friends of @bench", "select count(*) from connections where from_user_id = (select id from users where handle = 'bench') and status = 'accepted'"},
		{"recommendations", "select count(*) from recommendations"},
		{"recipients", "select count(*) from recommendation_recipients"},
		{"comments", "select count(*) from comments"},
		{"@bench's inbox", "select count(*) from recommendation_recipients where user_id = (select id from users where handle = 'bench')"},
		{"friends' recommendations @bench may see", `select count(*) from recommendations r where r.from_user_id in (
			select to_user_id from connections where from_user_id = (select id from users where handle = 'bench') and status = 'accepted')
			and (r.public or exists (select from recommendation_recipients rr where rr.recommendation_id = r.id
				and rr.user_id = (select id from users where handle = 'bench')))`},
		{"@popular's public recommendations", "select count(*) from recommendations where public and from_user_id = (select id from users where handle = 'popular')"},
	} {
		var n int
		if err := db.From(ctx).QueryRowContext(ctx, check.query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		t.Logf("%-42s %d", check.name, n)
	}

	user, err := model.Find[models.User](ctx, benchID)
	if err != nil {
		t.Fatal(err)
	}
	st := services.From(ctx).Store
	var popularID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = 'popular'").Scan(&popularID); err != nil {
		t.Fatal(err)
	}

	// measure times fn runs times after two warm-ups; before runs outside
	// the timing (the throttles' counters are cleared there).
	measure := func(name string, runs int, before func(), fn func() int) time.Duration {
		t.Helper()
		for range 2 {
			before()
			fn()
		}
		times := make([]time.Duration, runs)
		var n int
		for i := range runs {
			before()
			start := time.Now()
			n = fn()
			times[i] = time.Since(start)
		}
		slices.Sort(times)
		p95 := times[runs*95/100]
		t.Logf("%-44s n=%-5d p50 %-9s p95 %-9s max %s", name, n,
			times[runs/2].Round(100*time.Microsecond), p95.Round(100*time.Microsecond), times[runs-1].Round(100*time.Microsecond))

		return p95
	}
	nothing := func() {}
	limits := func() {
		if err := cache.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	must := func(n int, err error) int {
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	// In process: the store's queries.
	measure("store: friends' feed, page 1", 100, nothing, func() int {
		rows, err := st.FriendsFeed(ctx, benchID, 11, 0)
		return must(len(rows), err)
	})
	measure("store: friends' feed, page 10", 100, nothing, func() int {
		rows, err := st.FriendsFeed(ctx, benchID, 11, 90)
		return must(len(rows), err)
	})
	measure("store: inbox, page 1", 100, nothing, func() int {
		rows, err := st.Inbox(ctx, benchID, 11, 0)
		return must(len(rows), err)
	})
	measure("store: unread count", 100, nothing, func() int {
		return must(st.UnreadCount(ctx, benchID))
	})
	measure("store: friend cards, page 1 of 1,000", 100, nothing, func() int {
		friends, _, err := st.Friends(ctx, benchID, 24, 0)
		return must(len(friends), err)
	})
	measure("store: public page signed out, page 1", 100, nothing, func() int {
		rows, err := st.PersonsRecommendations(ctx, 0, popularID, 21, 0)
		return must(len(rows), err)
	})
	measure("store: public page signed out, page 100", 100, nothing, func() int {
		rows, err := st.PersonsRecommendations(ctx, 0, popularID, 21, 1980)
		return must(len(rows), err)
	})
	measure("store: handle search 'ma'", 100, nothing, func() int {
		rows, err := st.SearchHandles(ctx, benchID, "ma", 20)
		return must(len(rows), err)
	})

	// Through HTTP, as the browser asks.
	reader := client.ActingAs(&user)
	page := reader.Get("/friends").AssertOK()
	visitor := client.Get("/@popular/recommends").AssertOK()
	results := map[string]time.Duration{}
	results["feed"] = measure("GET /friends, partial reload: feed", 100, limits, func() int {
		page.ReloadOnly("feed", "feedPage", "feedMore").AssertOK()
		return 10
	})
	deep := reader.Get("/friends?feed=10").AssertOK()
	measure("GET /friends?feed=10, partial reload: feed", 100, limits, func() int {
		deep.ReloadOnly("feed", "feedPage", "feedMore").AssertOK()
		return 10
	})
	results["inbox"] = measure("GET /friends, partial reload: inbox", 100, func() {
		limits()
		// Ten unread again, as if they had just arrived.
		exec(t, ctx, `update recommendation_recipients set read_at = null where (user_id, recommendation_id) in (
			select user_id, recommendation_id from recommendation_recipients where user_id = $1
			order by created_at desc, recommendation_id desc limit 10)`, benchID)
	}, func() int {
		page.ReloadOnly("inbox", "inboxMore", "friendsUnread").AssertOK()
		return 10
	})
	measure("GET /friends, whole page (HTML)", 50, limits, func() int {
		reader.Get("/friends").AssertOK()
		return 1
	})
	results["public"] = measure("GET /@popular/recommends, signed out (HTML)", 100, limits, func() int {
		client.Get("/@popular/recommends").AssertOK()
		return 20
	})
	measure("same, Inertia JSON", 100, limits, func() int {
		visitor.Reload().AssertOK()
		return 20
	})
	measure("same, page 100", 100, limits, func() int {
		client.Get("/@popular/recommends?page=100").AssertOK()
		return 20
	})
	measure("GET /@popular/recommends as a friend", 100, limits, func() int {
		reader.Get("/@popular/recommends").AssertOK()
		return 20
	})
	results["search"] = measure("GET /friends/search?q=ma", 100, limits, func() int {
		reader.GetJSON("/friends/search?q=ma").AssertOK()
		return 20
	})
	measure("GET /friends/search?q=mara_12", 100, limits, func() int {
		reader.GetJSON("/friends/search?q=mara_12").AssertOK()
		return 20
	})

	for name, limit := range map[string]time.Duration{
		"feed": 100 * time.Millisecond, "inbox": 100 * time.Millisecond,
		"public": 80 * time.Millisecond, "search": 50 * time.Millisecond,
	} {
		if results[name] > limit {
			t.Errorf("%s p95 %s is above %s", name, results[name], limit)
		}
	}
}

// TestSocialBenchmarkEdgeCases measures the review's edge cases on the
// social benchmark's database (TestSocialBenchmark seeds it; run both with
// -run SocialBenchmark): @bench blocking the people who comment most on its
// friends' recommendations, an inbox of 30,000 with 5,000 unread (the
// shared unread count must stay below 1 ms), 20,000 public
// recommendations on one page, and huge page numbers.
func TestSocialBenchmarkEdgeCases(t *testing.T) {
	url := os.Getenv("SOCIAL_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set SOCIAL_BENCH_DATABASE_URL to run the social benchmark")
	}
	client := tests.NewOn(t, url)
	ctx := client.Context()
	q := func(sql string, args ...any) int64 {
		t.Helper()
		var n int64
		if err := db.From(ctx).QueryRowContext(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
		return n
	}
	if q(`select count(*) from users where handle = 'bench'`) == 0 {
		t.Skip("run TestSocialBenchmark first: it seeds the database")
	}
	benchID := q(`select id from users where handle = 'bench'`)
	first := q(`select min(id) from users`)
	inboxerID, megaID, quietID := first+5000, first+6000, first+7000

	if q(`select count(*) from users where handle = 'mega'`) == 0 {
		start := time.Now()
		for _, s := range []string{
			// @bench blocks the 150 people who comment most on its
			// friends' recommendations (not friends), and 50 more of them
			// block @bench.
			fmt.Sprintf(`create temp table top_commenters as
				select c.user_id, count(*) n from comments c join recommendations r on r.id = c.recommendation_id
				where r.from_user_id in (select to_user_id from connections where from_user_id = %[1]d and status = 'accepted')
				and c.user_id not in (select to_user_id from connections where from_user_id = %[1]d)
				and c.user_id not in (select from_user_id from connections where to_user_id = %[1]d)
				and c.user_id <> %[1]d
				group by c.user_id order by n desc limit 200`, benchID),
			fmt.Sprintf(`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at)
				select %d, user_id, 'friend', 'blocked', now(), now() from (select user_id from top_commenters order by n desc limit 150) x`, benchID),
			fmt.Sprintf(`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at)
				select user_id, %d, 'friend', 'blocked', now(), now() from (select user_id from top_commenters order by n desc offset 150) x`, benchID),
			// @inboxer: 30,000 recommendations in the inbox, 5,000 unread.
			fmt.Sprintf(`update users set handle = 'inboxer' where id = %d`, inboxerID),
			fmt.Sprintf(`insert into recommendation_recipients (recommendation_id, user_id, created_at, read_at)
				select r.id, %[1]d, r.created_at, case when row_number() over (order by r.created_at desc) > 5000 then now() end
				from (select * from recommendations where from_user_id <> %[1]d order by random() limit 30000) r
				on conflict do nothing`, inboxerID),
			// @mega: 20,000 public recommendations.
			fmt.Sprintf(`update users set handle = 'mega' where id = %d`, megaID),
			fmt.Sprintf(`insert into recommendations (from_user_id, item_id, note, public, created_at)
				select %d, (select min(id) from items) + (random() * 19999)::int, 'Mega note ' || g, true,
					now() - random() * interval '180 days' from generate_series(1, 20000) g`, megaID),
			`vacuum analyze`,
		} {
			if _, err := db.Exec(ctx, s); err != nil {
				t.Fatalf("%v\n%s", err, s)
			}
		}
		t.Logf("edge cases set up in %s", time.Since(start).Round(time.Second))
	}
	t.Logf("@bench blocks %d, is blocked by %d; @inboxer's inbox %d (unread %d); @mega's public %d",
		q(`select count(*) from connections where from_user_id = $1 and status = 'blocked'`, benchID),
		q(`select count(*) from connections where to_user_id = $1 and status = 'blocked'`, benchID),
		q(`select count(*) from recommendation_recipients where user_id = $1`, inboxerID),
		q(`select count(*) from recommendation_recipients where user_id = $1 and read_at is null`, inboxerID),
		q(`select count(*) from recommendations where from_user_id = $1 and public`, megaID))

	measure := func(name string, runs int, before, fn func()) time.Duration {
		t.Helper()
		for range 3 {
			before()
			fn()
		}
		times := make([]time.Duration, runs)
		for i := range runs {
			before()
			start := time.Now()
			fn()
			times[i] = time.Since(start)
		}
		slices.Sort(times)
		p95 := times[runs*95/100]
		t.Logf("%-56s p50 %-9s p95 %-9s max %s", name, times[runs/2].Round(100*time.Microsecond),
			p95.Round(100*time.Microsecond), times[runs-1].Round(100*time.Microsecond))

		return p95
	}
	nothing := func() {}
	flush := func() {
		if err := cache.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	find := func(id int64) *models.User {
		u, err := model.Find[models.User](ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return &u
	}
	st := services.From(ctx).Store
	asBench, asInboxer, asQuiet := client.ActingAs(find(benchID)), client.ActingAs(find(inboxerID)), client.ActingAs(find(quietID))

	page := asBench.Get("/friends").AssertOK()
	measure("blocked commenters: feed partial reload, page 1", 100, flush, func() { page.ReloadOnly("feed", "feedPage", "feedMore").AssertOK() })
	deep := asBench.Get("/friends?feed=10").AssertOK()
	measure("blocked commenters: feed partial reload, page 10", 100, flush, func() { deep.ReloadOnly("feed", "feedPage", "feedMore").AssertOK() })
	measure("blocked commenters: GET /friends, whole page", 50, flush, func() { asBench.Get("/friends").AssertOK() })
	measure("GET /friends?feed=922337203685477581 (clamped to 50)", 30, flush, func() {
		asBench.Get("/friends?feed=922337203685477581").AssertOK()
	})

	inbox := asInboxer.Get("/friends").AssertOK()
	measure("inbox of 30,000: partial reload (10 unread again)", 100, func() {
		flush()
		exec(t, ctx, `update recommendation_recipients set read_at = null where (user_id, recommendation_id) in (
			select user_id, recommendation_id from recommendation_recipients where user_id = $1
			order by created_at desc, recommendation_id desc limit 10)`, inboxerID)
	}, func() { inbox.ReloadOnly("inbox", "inboxMore", "friendsUnread").AssertOK() })
	measure("inbox of 30,000: GET /friends, whole page", 50, flush, func() { asInboxer.Get("/friends").AssertOK() })
	unread := measure("store: UnreadCount, 5,000 unread (capped)", 200, nothing, func() {
		if _, err := st.UnreadCount(ctx, inboxerID); err != nil {
			t.Fatal(err)
		}
	})
	measure("inbox of 30,000: GET /settings (shared unread count)", 100, flush, func() { asInboxer.Get("/settings").AssertOK() })
	measure("quiet person: GET /settings", 100, flush, func() { asQuiet.Get("/settings").AssertOK() })
	measure("@bench: GET /settings (blocked list of 150)", 100, flush, func() { asBench.Get("/settings").AssertOK() })

	measure("GET /@mega/recommends signed out (20,000 public)", 100, flush, func() { client.Get("/@mega/recommends").AssertOK() })
	measure("GET /@mega/recommends?page=900 signed out", 100, flush, func() { client.Get("/@mega/recommends?page=900").AssertOK() })
	measure("GET /@mega/recommends?page=922337203685477581", 30, flush, func() {
		client.Get("/@mega/recommends?page=922337203685477581").AssertOK()
	})
	measure("GET /@mega/recommends as a stranger", 100, flush, func() { asBench.Get("/@mega/recommends").AssertOK() })

	var item int64
	if err := db.From(ctx).QueryRowContext(ctx, `select item_id from recommendations group by item_id order by count(*) desc limit 1`).Scan(&item); err != nil {
		t.Fatal(err)
	}
	measure("store: ItemVisible, most recommended story, stranger", 100, nothing, func() {
		if _, err := st.ItemVisible(ctx, quietID, item); err != nil {
			t.Fatal(err)
		}
	})

	if unread > time.Millisecond {
		t.Errorf("UnreadCount with 5,000 unread: p95 %s, want below 1 ms", unread)
	}
}

// socialBenchSeed makes 10,000 verified people (@bench on the paid plan,
// @popular with 3,000 public recommendations among them), 20 sources with
// 20,000 scored stories over 180 days (half with a summary), 1,000 friends
// for @bench and about 25,000 more friendships, 30 requests waiting at
// @bench, blocks both ways, 200,000 recommendations (three in four public,
// half with a note; the rest from random people), 300,000 recipients
// (3,000 in @bench's inbox, 200 unread) and 500,000 comments, half of them
// on 20,000 busy recommendations.
var socialBenchSeed = []string{
	`insert into users (handle, email, password, email_verified_at, plan, created_at, updated_at)
		select case g when 1 then 'bench' when 3 then 'popular'
			else (array['mara','jonas','lea','max','anna','tom','sara','paul','nina','ben'])[1 + g % 10] || '_' || g end,
			'b' || g || '@example.com', 'x', now(), case g when 1 then 'paid' else 'free' end, now(), now()
		from generate_series(1, 10000) g`,
	`create table bench_ids as select
		(select id from users where handle = 'bench') as bench,
		(select id from users where handle = 'popular') as popular,
		(select min(id) from users) as first_user`,
	`insert into sources (kind, url, title, activated_at, created_at, updated_at)
		select 'rss', 'https://social' || g || '.example/feed.xml', 'Social ' || g, now(), now(), now() from generate_series(1, 20) g`,
	`insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		select (select min(id) from sources) + g % 20, 'https://social.example/' || g, 'Story ' || g,
			now() - random() * interval '180 days', 'ready', 'en', 'A short teaser of story ' || g, 3, now(), now()
		from generate_series(1, 20000) g`,
	`insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences, type, labels, scorer, model, rubric_version)
		select id, 20 + (random() * 75)::int, 20 + (random() * 75)::int, (random() * 100)::int, (random() * 100)::int,
			'{}'::jsonb, 'news', '{}', 'llm-sonnet', 'bench', 'v1' from items`,
	`insert into item_summaries (item_id, language, what, model, created_at)
		select id, 'en', 'What story ' || id || ' reports, in one sentence.', 'bench', now() from items where id % 2 = 0`,
	// @bench and 1,000 friends (the people 2..1001 after @bench, both edges).
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
		select b.bench, u.id, 'friend', 'accepted', now(), now(), now()
		from bench_ids b join users u on u.id between b.first_user + 1 and b.first_user + 1000`,
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
		select to_user_id, from_user_id, 'friend', 'accepted', now(), now(), now()
		from connections where from_user_id = (select bench from bench_ids)`,
	// Other friendships between random people.
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
		select one, other, 'friend', 'accepted', now(), now(), now() from (
			select ids.first_user + (random() * 9999)::int as one, ids.first_user + (random() * 9999)::int as other
			from bench_ids ids, generate_series(1, 25000)
		) p where one <> other and one <> (select bench from bench_ids) and other <> (select bench from bench_ids)
		on conflict do nothing`,
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
		select to_user_id, from_user_id, 'friend', 'accepted', now(), now(), now() from connections
		where from_user_id <> (select bench from bench_ids) and to_user_id <> (select bench from bench_ids)
		on conflict do nothing`,
	// 30 requests waiting at @bench; @bench blocks 20 people, 10 block @bench.
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at)
		select u.id, b.bench, 'friend', 'pending', now(), now()
		from bench_ids b join users u on u.id between b.first_user + 2001 and b.first_user + 2030`,
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at)
		select b.bench, u.id, 'friend', 'blocked', now(), now()
		from bench_ids b join users u on u.id between b.first_user + 3001 and b.first_user + 3020`,
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at)
		select u.id, b.bench, 'friend', 'blocked', now(), now()
		from bench_ids b join users u on u.id between b.first_user + 3021 and b.first_user + 3030`,
	// 197,000 recommendations by random people, 3,000 public ones by @popular.
	`insert into recommendations (from_user_id, item_id, note, public, created_at)
		select b.first_user + (random() * 9999)::int, (select min(id) from items) + (random() * 19999)::int,
			case when g % 2 = 0 then 'Worth reading, note ' || g end, g % 4 <> 0, now() - random() * interval '180 days'
		from bench_ids b, generate_series(1, 197000) g`,
	`insert into recommendations (from_user_id, item_id, note, public, created_at)
		select b.popular, (select min(id) from items) + (random() * 19999)::int, 'Popular note ' || g, true,
			now() - random() * interval '180 days'
		from bench_ids b, generate_series(1, 3000) g`,
	// 3,000 of @bench's friends' recommendations in @bench's inbox, the
	// newest 200 unread; 297,000 more recipients at random.
	`insert into recommendation_recipients (recommendation_id, user_id, created_at, read_at)
		select r.id, b.bench, r.created_at, case when row_number() over (order by r.created_at desc) > 200 then now() end
		from bench_ids b join (
			select r.* from recommendations r join connections c on c.to_user_id = r.from_user_id
			where c.from_user_id = (select bench from bench_ids) and c.status = 'accepted' order by random() limit 3000
		) r on true`,
	`insert into recommendation_recipients (recommendation_id, user_id, created_at, read_at)
		select (select min(id) from recommendations) + (random() * 199999)::int, b.first_user + (random() * 9999)::int,
			now() - random() * interval '180 days', case when random() < 0.9 then now() end
		from bench_ids b, generate_series(1, 297000)
		on conflict do nothing`,
	`delete from recommendation_recipients rr using recommendations r
		where r.id = rr.recommendation_id and r.from_user_id = rr.user_id`,
	// 500,000 comments: half spread over all, half on 20,000 busy ones.
	`insert into comments (recommendation_id, user_id, body, created_at)
		select (select min(id) from recommendations) + (random() * 199999)::int, b.first_user + (random() * 9999)::int,
			'A comment, number ' || g || '. https://example.org/' || g, now() - random() * interval '180 days'
		from bench_ids b, generate_series(1, 250000) g`,
	`insert into comments (recommendation_id, user_id, body, created_at)
		select (select min(id) from recommendations) + (random() * 19999)::int * 10, b.first_user + (random() * 9999)::int,
			'A comment on a busy one, number ' || g || '.', now() - random() * interval '180 days'
		from bench_ids b, generate_series(1, 250000) g`,
	`update users set email_hmac = sha256(email::bytea)`,
	`drop table bench_ids`,
	`vacuum analyze`,
}
