package feature_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/database/factories"
	"app/internal/domain"
	"app/jobs"
	"app/models"
	"app/services"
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
	// Scorer wrote the signals; an LLM scorer unless set.
	Scorer string
	// LabelConf is the scorer's confidence in each label; none unless set.
	LabelConf float64
	// Language is the article's; "en" unless set.
	Language string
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
	if s.Language == "" {
		s.Language = "en"
	}
	var id int64
	err := db.From(ctx).QueryRowContext(ctx, `
		insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		values ($1, 'https://example.org/' || md5(random()::text), $2, $3, 'ready', $5, $4, 3, now(), now())
		returning id`,
		s.Source, s.Title, time.Now().Add(-s.Age).UTC(), s.Feed, s.Language).Scan(&id)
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
		if s.Scorer == "" {
			s.Scorer = "llm-sonnet"
		}
		labels := s.Labels
		if labels == nil {
			labels = []string{}
		}
		confidences := map[string]float64{"ai_likelihood": s.AIConf}
		if s.LabelConf > 0 {
			confidences["type"] = s.LabelConf
			for _, l := range labels {
				confidences["label_"+l] = s.LabelConf
			}
		}
		confidencesJSON, err := json.Marshal(confidences)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, ctx, `
			insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences,
				type, labels, embedding, embedding_model, scorer, model, rubric_version)
			values ($1, $2, $2, $3, $4, $5::jsonb, 'news', $6, $7::vector, case when $7::text is not null then 'voyage-4' end, $8, 'test', 'v1')`,
			id, s.Facts, s.Hype, s.AI, string(confidencesJSON), labels, embedding, s.Scorer)
		// Stories an LLM scored got their labels from the LLM labeller too.
		if strings.HasPrefix(s.Scorer, "llm-") {
			exec(t, ctx, `update item_enrichments set trusted_labels = $2,
				labels_checked = array(select key from labels where active order by key) where item_id = $1`, id, labels)
		}
	}
	for language, what := range s.Summaries {
		exec(t, ctx, `insert into item_summaries (item_id, language, what, model, created_at) values ($1, $2, $3, 'test', now())`,
			id, language, what)
	}
	if err := services.From(ctx).Store.RefreshMatchWords(ctx, id); err != nil {
		t.Fatal(err)
	}

	return id
}

type streamStory struct {
	ID           int64          `json:"id"`
	Title        string         `json:"title"`
	Source       string         `json:"source"`
	Type         string         `json:"type"`
	Labels       []string       `json:"labels"`
	LabelTitles  []string       `json:"labelTitles"`
	What         string         `json:"what"`
	WhatKind     string         `json:"whatKind"`
	WhatLanguage string         `json:"whatLanguage"`
	Why          string         `json:"why"`
	Signals      domain.Signals `json:"signals"`
	Read         bool           `json:"read"`
	Saved        bool           `json:"saved"`
	Vote         int            `json:"vote"`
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
		AssertProp("total", 5).AssertProp("unread", 5).AssertProp("hasMore", false).AssertProp("hasSources", true)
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
	// Two stories of a source per block, while the other source has any
	// left: the unscored Stadtbote story waits behind Volt Weekly's.
	if want := []int64{topic, fresh, unsureAI, hyped, unscored}; !slices.Equal(ids, want) {
		t.Errorf("stream = %v, want %v", ids, want)
	}

	if got := byID[topic]; got.Why != `Your topic “night bus”.` || got.What != "Six night lines start in spring." || got.WhatKind != "summary" {
		t.Errorf("topic story = %+v", got)
	}
	if got := byID[hyped].Why; got != "New from Volt Weekly. High hype, so ranked low." {
		t.Errorf("hyped why = %q", got)
	}
	// Each language ranks into its own cache entry.
	german := client.ActingAs(&user).WithHeader("Accept-Language", "de")
	if got := streamOf(t, german, "/stream")[0].Why; got != "Dein Thema „night bus“." {
		t.Errorf("German why = %q", got)
	}
	if got := streamOf(t, reader, "/stream")[0].Why; got != `Your topic “night bus”.` {
		t.Errorf("English why after German = %q", got)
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

func TestSummariesAreInTheArticlesLanguageWhateverTheReaderChose(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	exec(t, client.Context(), `update users set settings = '{"summary_language": "de"}' where id = $1`, user.ID)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	// A German summary of an English article, written before summaries
	// followed the article, doesn't show.
	english := addStory(t, client, fixtureStory{Source: bote, Title: "Night bus", Facts: 80, Hype: 10, AI: 5, Age: time.Hour,
		Summaries: map[string]string{"en": "Six night lines start in spring.", "de": "Im Frühjahr starten sechs Nachtlinien."}})
	german := addStory(t, client, fixtureStory{Source: bote, Title: "Nachtbus", Facts: 80, Hype: 10, AI: 5, Age: 2 * time.Hour, Language: "de",
		Summaries: map[string]string{"de": "Die Stadt baut ein neues Bad."}})
	user, _ = model.Find[models.User](client.Context(), user.ID)

	stories := streamOf(t, client.ActingAs(&user), "/stream")
	want := map[int64]string{english: "Six night lines start in spring.", german: "Die Stadt baut ein neues Bad."}
	if len(stories) != 2 {
		t.Fatalf("stories = %+v", stories)
	}
	for _, s := range stories {
		if s.WhatKind != "summary" || s.What != want[s.ID] || s.WhatLanguage != map[int64]string{english: "en", german: "de"}[s.ID] {
			t.Errorf("story %d: %s %q, want %q", s.ID, s.WhatKind, s.What, want[s.ID])
		}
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
	// A link from another site leads to the article but marks nothing read.
	reader.WithoutRedirects().WithHeader("Sec-Fetch-Site", "cross-site").Get(fmt.Sprintf("/items/%d/open", first)).AssertHeaderContains("Location", "https://example.org/")
	client.AssertDatabaseMissing("events", db.Values{"user_id": user.ID, "item_id": first, "kind": "open"})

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
	reader.Get("/stream").AssertOK().AssertProp("hasSources", false).AssertProp("total", 0).AssertProp("blocks", []any{})

	// Following a source fills the stream within the same visit.
	bote := streamSource(t, client, "Stadtbote")
	addStory(t, client, fixtureStory{Source: bote, Title: "Night bus", Facts: 80, Hype: 10, AI: 5})
	reader.PostJSON("/subscriptions", map[string]any{"sourceId": bote}).AssertRedirect("/sources")
	reader.Get("/stream").AssertProp("total", 1)

	reader.PatchJSON(fmt.Sprintf("/subscriptions/%d", bote), map[string]any{"paused": true})
	reader.Get("/stream").AssertProp("total", 0)

	client.Get("/stream").AssertRedirect("/login")
}

func TestTheWelcomeNamesPopularSources(t *testing.T) {
	client := tests.New(t)
	newcomer := client.Create(factories.User)
	reader := client.ActingAs(&newcomer)

	reader.Get("/stream").AssertOK().AssertProp("hasSources", false).AssertProp("popular", []any{})

	readers := client.CreateMany(3, factories.User)
	sources := []int64{}
	for _, title := range []string{"Stadtbote", "Abendblatt", "Morgenpost"} {
		id := streamSource(t, client, title)
		sources = append(sources, id)
		for _, u := range readers {
			follow(t, client, u.ID, id, "filter")
		}
	}
	reader.Get("/stream").AssertProp("popular", []any{"Abendblatt", "Morgenpost", "Stadtbote"})

	// Once the person follows a source, the welcome is gone.
	follow(t, client, newcomer.ID, sources[0], "filter")
	reader.Get("/stream").AssertProp("hasSources", true).AssertProp("popular", []any{})

	// Paused sources still count: the stream says nothing is new instead.
	reader.PatchJSON(fmt.Sprintf("/subscriptions/%d", sources[0]), map[string]any{"paused": true})
	reader.Get("/stream").AssertProp("hasSources", true).AssertProp("popular", []any{})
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

func repeated(first, more []int64) []int64 {
	var both []int64
	for _, id := range more {
		if slices.Contains(first, id) {
			both = append(both, id)
		}
	}

	return both
}

func TestShowMoreContinuesAfterTheSubscriptionsChange(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	alpha, beta := streamSource(t, client, "Alpha"), streamSource(t, client, "Beta")
	follow(t, client, user.ID, alpha, "filter")
	for i := range 14 {
		addStory(t, client, fixtureStory{Source: alpha, Title: fmt.Sprintf("A %d", i), Facts: 80, Hype: 10, AI: 5, Age: time.Duration(10+i) * time.Hour})
	}
	for i := range 7 {
		addStory(t, client, fixtureStory{Source: beta, Title: fmt.Sprintf("B %d", i), Facts: 80, Hype: 10, AI: 5, Age: time.Duration(i+1) * time.Minute})
	}
	reader := client.ActingAs(&user)

	first := storyIDs(streamOf(t, reader, "/stream"))
	reader.PostJSON("/subscriptions", map[string]any{"sourceId": beta}).AssertRedirect("/sources")
	more := streamOf(t, reader, "/stream?page=2")
	if both := repeated(first, storyIDs(more)); len(both) > 0 || len(more) != 7 {
		t.Errorf("page 1 %v, page 2 %v: %v repeated", first, storyIDs(more), both)
	}
	if !slices.ContainsFunc(more, func(s streamStory) bool { return s.Source == "Beta" }) {
		t.Error("the new source should show from the next block on")
	}
}

func TestShowMoreContinuesWhenTheRankingExpiresInALongVisit(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	alpha := streamSource(t, client, "Alpha")
	follow(t, client, user.ID, alpha, "filter")
	var older []int64
	for i := range 14 {
		older = append(older, addStory(t, client, fixtureStory{Source: alpha, Title: fmt.Sprintf("A %d", i), Facts: 80, Hype: 10, AI: 5, Age: time.Duration(10+i) * time.Hour}))
	}
	reader := client.ActingAs(&user)

	first := storyIDs(streamOf(t, reader, "/stream"))
	for range 3 {
		client.Travel(25 * time.Minute)
		reader.PostJSON("/events", map[string]any{"impressions": first[:1]}).AssertNoContent()
	}
	// Published during the visit: they wait for the next one.
	for i := range 7 {
		addStory(t, client, fixtureStory{Source: alpha, Title: fmt.Sprintf("New %d", i), Facts: 80, Hype: 10, AI: 5, Age: -time.Duration(i+1) * time.Minute})
	}
	more := storyIDs(streamOf(t, reader, "/stream?page=2"))
	if both := repeated(first, more); len(both) > 0 || len(more) != 7 {
		t.Errorf("page 1 %v, page 2 %v: %v repeated", first, more, both)
	}
	for _, id := range more {
		if !slices.Contains(older, id) {
			t.Errorf("story %d was published after the visit started", id)
		}
	}
}

func TestTwoDevicesKeepTheirOwnStream(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	alpha := streamSource(t, client, "Alpha")
	follow(t, client, user.ID, alpha, "filter")
	for i := range 14 {
		addStory(t, client, fixtureStory{Source: alpha, Title: fmt.Sprintf("A %d", i), Facts: 80, Hype: 10, AI: 5, Age: time.Duration(10+i) * time.Hour})
	}
	laptop := client.ActingAs(&user)
	phone := client.NewBrowser().ActingAs(&user)

	first := storyIDs(streamOf(t, laptop, "/stream"))
	client.Travel(10 * time.Minute)
	addStory(t, client, fixtureStory{Source: alpha, Title: "Fresh", Facts: 90, Hype: 10, AI: 5, Age: -5 * time.Minute})
	if got := streamOf(t, phone, "/stream"); got[0].Title != "Fresh" {
		t.Errorf("the phone's new visit should start with the fresh story: %v", storyIDs(got))
	}
	more := storyIDs(streamOf(t, laptop, "/stream?page=2"))
	if both := repeated(first, more); len(both) > 0 || len(more) != 7 {
		t.Errorf("laptop page 1 %v, page 2 %v: %v repeated", first, more, both)
	}
}

func TestAStoryIsReadOnceAnyCopyOfItWasOpened(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	alpha, beta := streamSource(t, client, "Alpha"), streamSource(t, client, "Beta")
	follow(t, client, user.ID, alpha, "filter")
	follow(t, client, user.ID, beta, "filter")
	older := addStory(t, client, fixtureStory{Source: alpha, Title: "Night bus approved", Facts: 80, Hype: 10, AI: 5, Age: 3 * time.Hour})
	reader := client.ActingAs(&user)
	reader.Get("/stream").AssertProp("unread", 1)
	reader.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", older))

	// A copy in another source, better ranked, now stands for the story.
	addStory(t, client, fixtureStory{Source: beta, Title: "Night buses: council says yes", Facts: 90, Hype: 10, AI: 5, Age: time.Hour, Cluster: older})
	client.Travel(31 * time.Minute)
	reader.Get("/stream").AssertProp("total", 1).AssertProp("unread", 0)
}

func TestOnlyALanguageModelsAIValueHidesAStory(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	byLLM := addStory(t, client, fixtureStory{Source: bote, Title: "Likely AI, says the LLM", Facts: 80, Hype: 10, AI: 95})
	byLaya := addStory(t, client, fixtureStory{Source: bote, Title: "Likely AI, says Laya", Facts: 80, Hype: 10, AI: 95, AIConf: 0.99, Scorer: "laya-multilingual"})
	reader := client.ActingAs(&user)

	stories := streamOf(t, reader, "/stream")
	if got := storyIDs(stories); !slices.Equal(got, []int64{byLaya}) {
		t.Fatalf("stream = %v, want only %d, not %d", got, byLaya, byLLM)
	}
	if s := stories[0].Signals; !s.AIUnsure || *s.AI != 95 {
		t.Errorf("Laya's AI value should show as unsure: %+v", s)
	}
}

func TestOnlyTheLanguageModelLabellersLabelsShowOnTiles(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	addStory(t, client, fixtureStory{Source: bote, Title: "LLM", Facts: 80, Hype: 10, AI: 5, Labels: []string{"local"}, LabelConf: 0.6})
	addStory(t, client, fixtureStory{Source: bote, Title: "Laya, sure", Facts: 80, Hype: 10, AI: 5, Labels: []string{"local"}, LabelConf: 0.9, Scorer: "laya-multilingual", Age: 2 * time.Hour})
	addStory(t, client, fixtureStory{Source: bote, Title: "Laya, unsure", Facts: 80, Hype: 10, AI: 5, Labels: []string{"local"}, LabelConf: 0.6, Scorer: "laya-multilingual", Age: 3 * time.Hour})
	addStory(t, client, fixtureStory{Source: bote, Title: "Laya, no confidence", Facts: 80, Hype: 10, AI: 5, Labels: []string{"local"}, Scorer: "laya-multilingual", Age: 4 * time.Hour})
	reader := client.ActingAs(&user)

	labels, types := map[string]bool{}, map[string]bool{}
	for _, s := range streamOf(t, reader, "/stream") {
		labels[s.Title], types[s.Title] = len(s.Labels) > 0, s.Type != ""
	}
	if want := map[string]bool{"LLM": true, "Laya, sure": false, "Laya, unsure": false, "Laya, no confidence": false}; !maps.Equal(labels, want) {
		t.Errorf("labels shown %v, want %v", labels, want)
	}
	if want := map[string]bool{"LLM": true, "Laya, sure": true, "Laya, unsure": false, "Laya, no confidence": false}; !maps.Equal(types, want) {
		t.Errorf("types shown %v, want %v", types, want)
	}
}

func TestATasteUpdateDoesNotWaitBehindIngest(t *testing.T) {
	client := tests.New(t)
	jobsQueued := queuetest.New(client, queuetest.Only(jobs.UpdateTaste{}))
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	liked := addStory(t, client, fixtureStory{Source: bote, Title: "Liked", Facts: 80, Hype: 10, AI: 5, Axis: 3})

	client.ActingAs(&user).PutJSON(fmt.Sprintf("/items/%d/vote", liked), map[string]any{"value": 1}).AssertNoContent()
	jobsQueued.AssertPushed(func(j queuetest.Job[jobs.UpdateTaste]) bool {
		return j.Job.UserID == user.ID && j.Queue == jobs.QueueReading
	})
}
