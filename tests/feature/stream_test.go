package feature_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/internal/domain"
	"app/jobs"
	"app/models"
	"app/tests"
)

// fixtureStory is an item of the stream fixtures, ready unless Unscored
// leaves out its enrichment.
type fixtureStory struct {
	Source   int64
	Title    string
	Age      time.Duration
	Facts    int // facts_density and facts_sourcing
	Hype     int
	AI       int
	AIConf   float64
	Labels   []string
	Cluster  int64
	Axis     int // the embedding is the unit vector of this axis, from 1
	Feed     string
	Unscored bool
	// Summaries by language.
	Summaries map[string]string
}

func exec(t *testing.T, ctx context.Context, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}

func axisVector(axis int) string {
	values := make([]string, 1024)
	for i := range values {
		values[i] = "0"
	}
	values[axis-1] = "1"

	return "[" + strings.Join(values, ",") + "]"
}

func streamSource(t *testing.T, client *laraveltest.Client, title string) int64 {
	t.Helper()
	var id int64
	err := db.From(client.Context()).QueryRowContext(client.Context(), `
		insert into sources (kind, url, title, activated_at, created_at, updated_at)
		values ('rss', $1, $2, now(), now(), now()) returning id`,
		"https://"+strings.ToLower(strings.ReplaceAll(title, " ", ""))+".example/feed.xml", title).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func follow(t *testing.T, client *laraveltest.Client, userID, sourceID int64, mode string, topics ...string) {
	t.Helper()
	if topics == nil {
		topics = []string{}
	}
	exec(t, client.Context(), `
		insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
		values ($1, $2, $3, $4, now(), now())`, userID, sourceID, mode, topics)
}

func addStory(t *testing.T, client *laraveltest.Client, s fixtureStory) int64 {
	t.Helper()
	ctx := client.Context()
	if s.Age == 0 {
		s.Age = time.Hour
	}
	var id int64
	err := db.From(ctx).QueryRowContext(ctx, `
		insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		values ($1, 'https://example.org/' || md5(random()::text), $2, $3, 'ready', 'en', $4, 3, now(), now())
		returning id`,
		s.Source, s.Title, time.Now().Add(-s.Age).UTC(), s.Feed).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	cluster := s.Cluster
	if cluster == 0 {
		cluster = id
	}
	exec(t, ctx, `update items set cluster_id = $2 where id = $1`, id, cluster)

	if !s.Unscored {
		if s.AIConf == 0 {
			s.AIConf = 0.9
		}
		var embedding any
		if s.Axis > 0 {
			embedding = axisVector(s.Axis)
		}
		labels := s.Labels
		if labels == nil {
			labels = []string{}
		}
		exec(t, ctx, `
			insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences,
				type, labels, embedding, model, rubric_version)
			values ($1, $2, $2, $3, $4, jsonb_build_object('ai_likelihood', $5::float8), 'news', $6, $7::vector, 'test', 'v1')`,
			id, s.Facts, s.Hype, s.AI, s.AIConf, labels, embedding)
	}
	for language, what := range s.Summaries {
		exec(t, ctx, `insert into item_summaries (item_id, language, what, model, created_at) values ($1, $2, $3, 'test', now())`,
			id, language, what)
	}

	return id
}

type streamStory struct {
	ID       int64          `json:"id"`
	What     string         `json:"what"`
	WhatKind string         `json:"whatKind"`
	Why      string         `json:"why"`
	Signals  domain.Signals `json:"signals"`
	Read     bool           `json:"read"`
	Saved    bool           `json:"saved"`
	Vote     int            `json:"vote"`
}

type streamBlock struct {
	Page    int           `json:"page"`
	Stories []streamStory `json:"stories"`
}

func streamOf(t *testing.T, reader *laraveltest.Client, path string) []streamStory {
	t.Helper()
	blocks := reader.Get(path).AssertOK().Prop[[]streamBlock]("blocks")
	var stories []streamStory
	for _, b := range blocks {
		stories = append(stories, b.Stories...)
	}

	return stories
}

func storyIDs(stories []streamStory) []int64 {
	ids := make([]int64, len(stories))
	for i, s := range stories {
		ids[i] = s.ID
	}

	return ids
}

func TestTheStreamShowsOneRankedStoryPerClusterWithinTheFilters(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote, volt, other := streamSource(t, client, "Stadtbote"), streamSource(t, client, "Volt Weekly"), streamSource(t, client, "Elsewhere")
	follow(t, client, user.ID, bote, "filter", "night bus")
	follow(t, client, user.ID, volt, "filter")

	topic := addStory(t, client, fixtureStory{Source: bote, Title: "Night bus pilot approved", Facts: 80, Hype: 10, AI: 5, Age: 3 * time.Hour,
		Summaries: map[string]string{"en": "Six night lines start in spring."}})
	copyOfTopic := addStory(t, client, fixtureStory{Source: volt, Title: "Night buses: council says yes", Facts: 70, Hype: 10, AI: 5, Age: 5 * time.Hour, Cluster: topic})
	fresh := addStory(t, client, fixtureStory{Source: bote, Title: "Library opens a repair café", Facts: 60, Hype: 20, AI: 10, Age: time.Hour})
	unsureAI := addStory(t, client, fixtureStory{Source: volt, Title: "Ten habits", Facts: 50, Hype: 30, AI: 95, AIConf: 0.2, Age: 2 * time.Hour})
	hyped := addStory(t, client, fixtureStory{Source: volt, Title: "Revolutionary battery", Facts: 45, Hype: 90, AI: 10, Age: time.Hour})
	unscored := addStory(t, client, fixtureStory{Source: bote, Title: "Not scored yet", Unscored: true, Age: 4 * time.Hour,
		Feed: "<p>The council met on Tuesday to talk about the harbour.</p>"})
	addStory(t, client, fixtureStory{Source: bote, Title: "Few facts", Facts: 10, Hype: 10, AI: 5})
	addStory(t, client, fixtureStory{Source: volt, Title: "Likely written by AI", Facts: 60, Hype: 10, AI: 95})
	addStory(t, client, fixtureStory{Source: other, Title: "Not subscribed", Facts: 80, Hype: 10, AI: 5})
	addStory(t, client, fixtureStory{Source: bote, Title: "Too old", Facts: 80, Hype: 10, AI: 5, Age: 4 * 24 * time.Hour})

	reader := client.ActingAs(&user)
	reader.Get("/stream").AssertOK().AssertInertia("Stream/Index").
		AssertProp("total", 5).AssertProp("unread", 5).AssertProp("hasMore", false).AssertProp("sources", 2)
	stories := streamOf(t, reader, "/stream")

	ids := storyIDs(stories)
	want := map[int64]bool{topic: true, fresh: true, unsureAI: true, hyped: true, unscored: true}
	if len(ids) != len(want) || ids[0] != topic {
		t.Fatalf("stream = %v, want the topic story %d first and %v", ids, topic, want)
	}
	byID := map[int64]streamStory{}
	for _, s := range stories {
		if !want[s.ID] {
			t.Errorf("story %d should not be in the stream", s.ID)
		}
		byID[s.ID] = s
	}
	if byID[copyOfTopic].ID != 0 {
		t.Error("the copy of a story in another source shows too")
	}
	if ids[len(ids)-1] != hyped {
		t.Errorf("the hyped story should rank last: %v", ids)
	}

	if got := byID[topic]; got.Why != `Your topic "night bus".` || got.What != "Six night lines start in spring." || got.WhatKind != "summary" {
		t.Errorf("topic story = %+v", got)
	}
	if got := byID[hyped].Why; got != "New from Volt Weekly. High hype, so ranked low." {
		t.Errorf("hyped why = %q", got)
	}
	if got := byID[unsureAI].Signals; !got.AIUnsure || *got.AI != 95 {
		t.Errorf("unsure AI signals = %+v", got)
	}
	if got := byID[unscored]; got.Signals.Scored() || got.WhatKind != "excerpt" || got.What != "The council met on Tuesday to talk about the harbour." {
		t.Errorf("unscored story = %+v", got)
	}
}

func TestTheStreamFollowsTheSettings(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	addStory(t, client, fixtureStory{Source: bote, Title: "Thin", Facts: 35, Hype: 10, AI: 5})
	addStory(t, client, fixtureStory{Source: bote, Title: "Solid", Facts: 80, Hype: 10, AI: 5})
	reader := client.ActingAs(&user)
	reader.Get("/stream").AssertProp("total", 2).AssertProp("showWhyEverywhere", true)

	form := settingsForm(user)
	form["factsMin"] = 50
	form["showWhyEverywhere"] = false
	reader.PutJSON("/settings", form).AssertRedirect("/settings")

	// The test client keeps the user it was given; the app reads it afresh.
	// Changed settings apply within the visit.
	user, _ = model.Find[models.User](client.Context(), user.ID)
	client.ActingAs(&user).Get("/stream").AssertProp("total", 1).AssertProp("showWhyEverywhere", false)
}

func TestSummariesFallBackToTheArticlesLanguageWhileTranslated(t *testing.T) {
	client := tests.New(t) // AI_FAKE: translations by the fake translator
	user := client.Create(factories.User)
	exec(t, client.Context(), `update users set settings = '{"summary_language": "de"}' where id = $1`, user.ID)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	id := addStory(t, client, fixtureStory{Source: bote, Title: "Night bus", Facts: 80, Hype: 10, AI: 5,
		Summaries: map[string]string{"en": "Six night lines start in spring."}})
	user, _ = model.Find[models.User](client.Context(), user.ID)
	reader := client.ActingAs(&user)

	stories := streamOf(t, reader, "/stream")
	if len(stories) != 1 || stories[0].WhatKind != "original" || stories[0].What != "Six night lines start in spring." {
		t.Fatalf("stories = %+v", stories)
	}
	client.AssertDatabaseHas("item_summaries", db.Values{"item_id": id, "language": "de", "what": "[de] Six night lines start in spring."})

	client.Travel(time.Hour)
	stories = streamOf(t, reader, "/stream")
	if stories[0].WhatKind != "summary" || stories[0].What != "[de] Six night lines start in spring." {
		t.Errorf("translated story = %+v", stories[0])
	}
}

func TestOpeningAStoryRecordsItAndLeadsToTheArticle(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	first := addStory(t, client, fixtureStory{Source: bote, Title: "First", Facts: 80, Hype: 10, AI: 5, Age: time.Hour})
	second := addStory(t, client, fixtureStory{Source: bote, Title: "Second", Facts: 80, Hype: 10, AI: 5, Age: 2 * time.Hour})
	var url string
	if err := db.From(client.Context()).QueryRowContext(client.Context(), "select url from items where id = $1", second).Scan(&url); err != nil {
		t.Fatal(err)
	}
	reader := client.ActingAs(&user)
	reader.Get("/stream").AssertProp("unread", 2)

	reader.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", second)).AssertRedirect(url)
	client.AssertDatabaseHas("events", db.Values{"user_id": user.ID, "item_id": second, "kind": "open"})
	reader.Get("/items/999999/open").AssertNotFound()

	// Within the visit the order stays; the next visit puts what was read last.
	if got := storyIDs(streamOf(t, reader, "/stream")); got[0] != first || got[1] != second {
		t.Errorf("same visit = %v", got)
	}
	client.Travel(31 * time.Minute)
	reader.Get("/stream").AssertProp("unread", 1).AssertProp("total", 2)
	if got := streamOf(t, reader, "/stream"); got[0].ID != first || got[1].ID != second || !got[1].Read {
		t.Errorf("next visit = %+v", got)
	}
}

func TestImpressionsAreTakenInBatchesAndReadOnTheNextVisit(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	seen := addStory(t, client, fixtureStory{Source: bote, Title: "Seen", Facts: 80, Hype: 10, AI: 5, Age: time.Hour})
	unseen := addStory(t, client, fixtureStory{Source: bote, Title: "Not seen", Facts: 80, Hype: 10, AI: 5, Age: 3 * time.Hour})
	reader := client.ActingAs(&user)
	reader.Get("/stream").AssertProp("unread", 2)

	reader.PostJSON("/events", map[string]any{"impressions": []int64{seen, seen, 999999}}).AssertNoContent()
	client.AssertDatabaseCount("events", 1)
	client.AssertDatabaseHas("events", db.Values{"user_id": user.ID, "item_id": seen, "kind": "impression"})

	tooMany := make([]int64, 101)
	reader.PostJSON("/events", map[string]any{"impressions": tooMany}).AssertUnprocessable()
	reader.PostJSON("/events", map[string]any{"impressions": []int64{}}).AssertUnprocessable()

	reader.Get("/stream").AssertProp("unread", 2)
	client.Travel(31 * time.Minute)
	reader.Get("/stream").AssertProp("unread", 1)
	if got := storyIDs(streamOf(t, reader, "/stream")); got[0] != unseen || got[1] != seen {
		t.Errorf("unread first: %v", got)
	}
}

func TestVotesUpdateTheTasteVector(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote, volt := streamSource(t, client, "Stadtbote"), streamSource(t, client, "Volt Weekly")
	follow(t, client, user.ID, bote, "filter")
	follow(t, client, user.ID, volt, "strong_only")
	liked := addStory(t, client, fixtureStory{Source: bote, Title: "Liked", Facts: 80, Hype: 10, AI: 5, Axis: 3})
	disliked := addStory(t, client, fixtureStory{Source: bote, Title: "Disliked", Facts: 80, Hype: 10, AI: 5, Axis: 5})
	closeBy := addStory(t, client, fixtureStory{Source: volt, Title: "Close", Facts: 80, Hype: 10, AI: 5, Axis: 3, Age: 2 * time.Hour})
	addStory(t, client, fixtureStory{Source: volt, Title: "Far", Facts: 80, Hype: 10, AI: 5, Axis: 7})
	reader := client.ActingAs(&user)

	// Without a taste, "only strong matches" shows nothing of Volt Weekly.
	reader.Get("/stream").AssertProp("total", 2)

	reader.PutJSON(fmt.Sprintf("/items/%d/vote", liked), map[string]any{"value": 1}).AssertNoContent()
	reader.PutJSON(fmt.Sprintf("/items/%d/vote", disliked), map[string]any{"value": -1}).AssertNoContent()
	reader.PutJSON(fmt.Sprintf("/items/%d/vote", liked), map[string]any{"value": 2}).AssertUnprocessable()
	reader.PutJSON("/items/999999/vote", map[string]any{"value": 1}).AssertNotFound()

	client.AssertDatabaseHas("votes", db.Values{"user_id": user.ID, "item_id": liked, "value": 1})
	client.AssertDatabaseHas("events", db.Values{"user_id": user.ID, "item_id": disliked, "kind": "vote"})
	var likedCos, dislikedCos float64
	var votes int
	err := db.From(client.Context()).QueryRowContext(client.Context(), `
		select 1 - (t.vector <=> l.embedding), 1 - (t.vector <=> d.embedding), t.votes from user_tastes t
		join item_enrichments l on l.item_id = $2 join item_enrichments d on d.item_id = $3
		where t.user_id = $1`, user.ID, liked, disliked).Scan(&likedCos, &dislikedCos, &votes)
	if err != nil {
		t.Fatal(err)
	}
	if votes != 2 || likedCos < 0.7 || dislikedCos > -0.7 {
		t.Errorf("taste: %d votes, cos liked %.2f, disliked %.2f", votes, likedCos, dislikedCos)
	}

	client.Travel(31 * time.Minute)
	stories := streamOf(t, reader, "/stream")
	if got := storyIDs(stories); len(got) != 3 || got[2] != disliked || !slices.Contains(got, closeBy) {
		t.Errorf("stream after votes = %v", got)
	}
	for _, s := range stories {
		if s.ID == closeBy && s.Why != "Close to stories you liked." {
			t.Errorf("close why = %q", s.Why)
		}
		if s.ID == liked && s.Vote != 1 {
			t.Errorf("liked vote = %d", s.Vote)
		}
	}

	reader.PutJSON(fmt.Sprintf("/items/%d/vote", liked), map[string]any{"value": 0}).AssertNoContent()
	client.AssertDatabaseMissing("votes", db.Values{"user_id": user.ID, "item_id": liked})
}

func TestSavedStoriesAreListedUntilTakenOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	story := addStory(t, client, fixtureStory{Source: bote, Title: "Keep me", Facts: 80, Hype: 10, AI: 5})
	reader := client.ActingAs(&user)
	reader.Get("/saved").AssertOK().AssertInertia("Stream/Saved").AssertProp("total", 0)

	reader.PutJSON(fmt.Sprintf("/items/%d/save", story), nil).AssertNoContent()
	reader.PutJSON(fmt.Sprintf("/items/%d/save", story), nil).AssertNoContent()
	client.AssertDatabaseCount("events", 1)
	saved := streamOf(t, reader, "/saved")
	if len(saved) != 1 || saved[0].ID != story || !saved[0].Saved {
		t.Fatalf("saved = %+v", saved)
	}
	if stories := streamOf(t, reader, "/stream"); !stories[0].Saved {
		t.Error("the stream doesn't show the story as saved")
	}

	reader.DeleteJSON(fmt.Sprintf("/items/%d/save", story), nil).AssertNoContent()
	client.AssertDatabaseHas("events", db.Values{"user_id": user.ID, "item_id": story, "kind": "unsave"})
	reader.Get("/saved").AssertProp("total", 0)
}

func TestShowMoreLoadsTheNextBlock(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	for i := range 9 {
		addStory(t, client, fixtureStory{Source: bote, Title: fmt.Sprintf("Story %d", i), Facts: 80, Hype: 10, AI: 5, Age: time.Duration(i+1) * time.Hour})
	}
	reader := client.ActingAs(&user)

	first := streamOf(t, reader, "/stream")
	reader.Get("/stream").AssertProp("hasMore", true).AssertProp("page", 1)
	more := streamOf(t, reader, "/stream?page=2")
	reader.Get("/stream?page=2").AssertProp("hasMore", false).AssertProp("blocks.0.page", 2)
	if len(first) != 7 || len(more) != 2 {
		t.Fatalf("blocks of %d and %d", len(first), len(more))
	}
	for _, s := range more {
		if slices.Contains(storyIDs(first), s.ID) {
			t.Errorf("story %d shows twice", s.ID)
		}
	}
}

func TestAnEmptyStreamPointsToSources(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	reader := client.ActingAs(&user)
	reader.Get("/stream").AssertOK().AssertProp("sources", 0).AssertProp("total", 0).AssertProp("blocks", []any{})

	// Following a source fills the stream within the same visit.
	bote := streamSource(t, client, "Stadtbote")
	addStory(t, client, fixtureStory{Source: bote, Title: "Night bus", Facts: 80, Hype: 10, AI: 5})
	reader.PostJSON("/subscriptions", map[string]any{"sourceId": bote}).AssertRedirect("/sources")
	reader.Get("/stream").AssertProp("total", 1)

	reader.PatchJSON(fmt.Sprintf("/subscriptions/%d", bote), map[string]any{"paused": true})
	reader.Get("/stream").AssertProp("total", 0)

	client.Get("/stream").AssertRedirect("/login")
}

func TestEventPartitionsAreAddedAhead(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2027, 5, 20, 4, 0, 0, 0, time.UTC))

	if err := (jobs.CreateEventPartitions{}).Handle(client.Context()); err != nil {
		t.Fatal(err)
	}
	for _, month := range []string{"events_2027_05", "events_2027_06", "events_2027_07"} {
		var exists bool
		if err := db.From(client.Context()).QueryRowContext(client.Context(), "select to_regclass($1) is not null", month).Scan(&exists); err != nil || !exists {
			t.Errorf("partition %s is missing (%v)", month, err)
		}
	}
}
