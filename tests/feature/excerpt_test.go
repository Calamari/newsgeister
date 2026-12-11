package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"go.laravel.com/mailtest"

	"app/digest"
	"app/internal/domain"
	"app/social"
	"app/tests"
)

// TestNoViewShowsMoreOfAnArticleThanAnExcerpt checks every place that
// shows stored text of an article without a summary of ours: stream tiles,
// the story's page (the agent), a friend's recommendation, the public page
// and the digest (ADR 0009).
func TestNoViewShowsMoreOfAnArticleThanAnExcerpt(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	long := strings.Repeat("Every word of this article belongs to its publisher, who wrote it at length. ", 30)
	ana := newDigestReader(t, client, "ana")
	mara := person(t, client, "mara")
	befriend(t, client, ana.User, mara)
	follow(t, client, mara.ID, ana.Sources[0], "filter")

	ids := readyStories(t, client, ana,
		fixtureStory{Source: ana.Sources[0], Title: "From the feed", Facts: 80, Hype: 10, AI: 5, Feed: "<p>" + long + "</p>"},
		fixtureStory{Source: ana.Sources[0], Title: "From the page", Facts: 70, Hype: 10, AI: 5})
	// The second has its full text stored, as an extracted article.
	exec(t, client.Context(), `insert into item_contents (item_id, text, html, extracted_at, extractor_version)
		values ($1, $2, '', now(), 'test')`, ids[1], long)

	check := func(view, what string) {
		t.Helper()
		if n := utf8.RuneCountInString(what); n == 0 || n > domain.ExcerptLength {
			t.Errorf("%s shows %d characters of the article: %q", view, n, what)
		}
	}

	reader := client.ActingAs(&ana.User)
	shown := 0
	for _, s := range streamOf(t, reader, "/stream") {
		if s.ID == ids[0] || s.ID == ids[1] {
			check("the stream", s.What)
			shown++
		}
	}
	if shown != 2 {
		t.Fatalf("the stream shows %d of the two stories", shown)
	}
	for _, id := range ids {
		story := reader.Get(fmt.Sprintf("/agent?item=%d", id)).AssertOK().Prop[struct {
			What string `json:"what"`
		}]("story")
		check("the story's page", story.What)
	}

	// A friend's recommendation shows the tile; the public page no text.
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: ids[1], Friends: []string{"ana"}, Note: "Read this"})
	seen := false
	for _, card := range reader.Get("/friends").Prop[[]social.Card]("inbox") {
		if card.ID == rec.ID && card.Story != nil {
			check("a recommendation", card.Story.What)
			seen = true
		}
	}
	if !seen {
		t.Error("ana's inbox has no tile of the recommendation")
	}
	page := client.Get("/@mara/recommends").AssertOK().Body
	if strings.Contains(page, "belongs to its publisher") {
		t.Error("the public page shows the article's text")
	}

	turnOn(t, client, ana.ID, digest.Choice{Stories: 10})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 {
		t.Fatalf("sent %d digests", len(sent))
	}
	for _, s := range sent[0].Mailable.Stories {
		check("the digest", s.What)
	}
}
