package feature_test

import (
	"context"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/database/factories"
	"app/internal/store"
	"app/jobs"
	"app/services"
	"app/tests"
)

type statsTotals struct {
	Arrived  int `json:"arrived"`
	Sources  int `json:"sources"`
	Shown    int `json:"shown"`
	Read     int `json:"read"`
	Voted    int `json:"voted"`
	Liked    int `json:"liked"`
	Disliked int `json:"disliked"`
	Saved    int `json:"saved"`
}

func record(t *testing.T, ctx context.Context, userID, itemID int64, kind string) {
	t.Helper()
	err := services.From(ctx).Store.RecordEvents(ctx, []store.Event{{UserID: userID, ItemID: itemID, Kind: kind, At: time.Now().UTC()}})
	if err != nil {
		t.Fatal(err)
	}
}

func rollUp(t *testing.T, ctx context.Context) {
	t.Helper()
	if err := (jobs.RollUpStats{}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
}

type rolled struct{ rows, arrived, shown, opened, liked, disliked int }

func rolledStats(t *testing.T, ctx context.Context, userID int64) rolled {
	t.Helper()
	var r rolled
	err := db.From(ctx).QueryRowContext(ctx, `
		select count(*), coalesce(sum(arrived), 0), coalesce(sum(shown), 0), coalesce(sum(opened), 0),
			coalesce(sum(liked), 0), coalesce(sum(disliked), 0) from stats_daily where user_id = $1`, userID).
		Scan(&r.rows, &r.arrived, &r.shown, &r.opened, &r.liked, &r.disliked)
	if err != nil {
		t.Fatal(err)
	}

	return r
}

func TestStatsCountWhatArrivedWasShownReadAndVoted(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	reader, other := client.Create(factories.User), client.Create(factories.User)
	bote, loop := streamSource(t, client, "Stadtbote"), streamSource(t, client, "LifeLoop")
	follow(t, client, reader.ID, bote, "filter")
	follow(t, client, reader.ID, loop, "filter")
	follow(t, client, other.ID, bote, "filter")
	exec(t, ctx, `update subscriptions set created_at = now() - interval '10 days'`)
	day := 24 * time.Hour

	// Two days ago: a story of both sources (one story, arrived with its
	// first item) and one of LifeLoop. Five days ago one more; today one.
	s1 := addStory(t, client, fixtureStory{Source: bote, Title: "Tram", Facts: 80, Hype: 10, AI: 5, Age: 2*day + time.Hour})
	s1copy := addStory(t, client, fixtureStory{Source: loop, Title: "Tram too", Facts: 80, Hype: 10, AI: 5, Age: 2 * day, Cluster: s1})
	s2 := addStory(t, client, fixtureStory{Source: loop, Title: "Funding", Facts: 40, Hype: 70, AI: 60, Age: 2 * day})
	s3 := addStory(t, client, fixtureStory{Source: bote, Title: "Council", Facts: 60, Hype: 20, AI: 10, Age: 5 * day})
	s4 := addStory(t, client, fixtureStory{Source: loop, Title: "Today", Facts: 70, Hype: 50, AI: 30, Age: time.Minute})
	// Published before the subscription, within the stream window (3
	// days): it arrived when the person subscribed, ten days ago. One
	// published before the window never reached the stream.
	addStory(t, client, fixtureStory{Source: bote, Title: "Backlog", Facts: 50, Hype: 30, AI: 20, Age: 12 * day})
	addStory(t, client, fixtureStory{Source: bote, Title: "Too old", Facts: 50, Hype: 30, AI: 20, Age: 14 * day})
	// A paused source sends nothing to the stream, so nothing arrives.
	paused := streamSource(t, client, "Paused")
	follow(t, client, reader.ID, paused, "filter")
	exec(t, ctx, `update subscriptions set paused = true, created_at = now() - interval '10 days' where source_id = $1`, paused)
	addStory(t, client, fixtureStory{Source: paused, Title: "Not in the stream", Facts: 50, Hype: 30, AI: 20, Age: 3 * day})

	for _, id := range []int64{s1copy, s2, s3, s4} {
		record(t, ctx, reader.ID, id, store.EventImpression)
	}
	record(t, ctx, reader.ID, s1, store.EventOpen)
	record(t, ctx, reader.ID, s4, store.EventOpen)
	exec(t, ctx, `insert into votes (user_id, item_id, value, created_at, updated_at) values ($1, $2, 1, now(), now()), ($1, $3, -1, now(), now())`,
		reader.ID, s1copy, s2)
	exec(t, ctx, `insert into saves (user_id, item_id, created_at) values ($1, $2, now())`, reader.ID, s3)
	// Someone else's reading counts only for them.
	record(t, ctx, other.ID, s3, store.EventOpen)
	exec(t, ctx, `insert into votes (user_id, item_id, value, created_at, updated_at) values ($1, $2, -1, now(), now())`, other.ID, s3)

	rollUp(t, ctx)
	// Up to yesterday: the backlog story, the two of two days ago and the
	// one of five days ago. Today's comes live.
	if got, want := rolledStats(t, ctx, reader.ID), (rolled{rows: 4, arrived: 4, shown: 3, opened: 1, liked: 1, disliked: 1}); got != want {
		t.Fatalf("rolled up %+v, want %+v", got, want)
	}
	rollUp(t, ctx)
	if got := rolledStats(t, ctx, reader.ID); got.rows != 4 || got.arrived != 4 {
		t.Fatalf("a second run changed the rows: %+v", got)
	}

	page := client.ActingAs(&reader).Get("/stats").AssertOK().AssertInertia("Stats/Index")
	week := page.Prop[statsTotals]("totals")
	if want := (statsTotals{Arrived: 4, Sources: 2, Shown: 4, Read: 2, Voted: 2, Liked: 1, Disliked: 1, Saved: 1}); week != want {
		t.Errorf("7 days %+v, want %+v", week, want)
	}
	signals := page.Prop[[]struct {
		Signal   string `json:"signal"`
		Read     int    `json:"read"`
		Arrived  int    `json:"arrived"`
		ArrivedN int    `json:"arrivedN"`
	}]("signals")
	if signals[0].Arrived != 63 || signals[0].Read != 75 || signals[0].ArrivedN != 4 {
		t.Errorf("facts %+v", signals[0])
	}
	sources := page.Prop[[]struct {
		Name    string `json:"name"`
		Arrived int    `json:"arrived"`
		Read    int    `json:"read"`
	}]("sources")
	if len(sources) != 2 || sources[0].Name != "LifeLoop" || sources[0].Arrived != 2 || sources[1].Read != 1 {
		t.Errorf("sources %+v", sources)
	}
	if bars := page.Prop[[]struct{ Arrived int }]("bars"); len(bars) != 7 {
		t.Errorf("%d bars for 7 days", len(bars))
	}
	for _, period := range []string{"30d", "all"} {
		if got := client.ActingAs(&reader).Get("/stats?period=" + period).AssertOK().Prop[statsTotals]("totals"); got.Arrived != 5 || got.Read != 2 {
			t.Errorf("%s: %+v", period, got)
		}
	}

	// Reading an older story later updates its day at the next run.
	client.Travel(time.Minute)
	record(t, ctx, reader.ID, s3, store.EventOpen)
	rollUp(t, ctx)
	if got := rolledStats(t, ctx, reader.ID); got.opened != 2 || got.rows != 4 {
		t.Errorf("after reading the older story: %+v", got)
	}

	theirs := client.ActingAs(&other).Get("/stats").AssertOK().Prop[statsTotals]("totals")
	if want := (statsTotals{Arrived: 2, Sources: 1, Shown: 0, Read: 1, Voted: 1, Disliked: 1}); theirs != want {
		t.Errorf("the other person's %+v, want %+v", theirs, want)
	}
}

func TestTheStatsRollupCoversEveryoneAndIsIdempotent(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	bote := streamSource(t, client, "Stadtbote")
	var users []int64
	for range 5 {
		u := client.Create(factories.User)
		follow(t, client, u.ID, bote, "filter")
		users = append(users, u.ID)
	}
	exec(t, ctx, `update subscriptions set created_at = now() - interval '3 days'`)
	for i := range 4 {
		addStory(t, client, fixtureStory{Source: bote, Title: "Story", Facts: 50, Hype: 20, AI: 5, Age: time.Duration(i+1) * 20 * time.Hour})
	}
	rollUp(t, ctx)
	rollUp(t, ctx)
	for _, id := range users {
		if got := rolledStats(t, ctx, id); got.arrived == 0 || got.arrived > 4 {
			t.Errorf("user %d: %+v", id, got)
		}
	}
}
