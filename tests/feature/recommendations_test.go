package feature_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/social"
	"app/stream"
	"app/tests"
)

func TestFreeRecommendationsArePublicAndReachTheInbox(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	befriend(t, client, mara, jonas)
	story := readableStory(t, client, mara, "Library repair cafe")
	asMara, asJonas := client.ActingAs(&mara), client.ActingAs(&jonas)

	asMara.GetJSON(fmt.Sprintf("/items/%d/recommendation", story)).AssertOK().
		AssertJSONPath("friends", []any{"jonas"}).AssertJSONPath("paid", false).AssertJSONPath("title", "Library repair cafe")
	// Public: false is the paid plan's choice; on free it is public anyway.
	rec := recommend(t, asMara, recommendBody{ItemID: story, Friends: []string{"jonas"}, Note: "Worth it", Public: false})
	if !rec.Public {
		t.Fatalf("a free recommendation isn't public: %+v", rec)
	}
	client.AssertDatabaseHas("events", db.Values{"user_id": mara.ID, "item_id": story, "kind": "recommend"})

	// Jonas doesn't follow the source, yet the story opens for him.
	asJonas.Get("/stream").AssertProp("friendsUnread", 1.0)
	cards := asJonas.Get("/friends").AssertOK().Prop[[]social.Card]("inbox")
	if len(cards) != 1 || cards[0].Story == nil || cards[0].Story.What == "" || !cards[0].Unread || cards[0].Note != "Worth it" {
		t.Fatalf("inbox: %+v", cards)
	}
	asJonas.Get("/stream").AssertProp("friendsUnread", 0.0)
	asJonas.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", story)).AssertFound()

	// A free recommendation without anyone is fine: it is on the page.
	recommend(t, asMara, recommendBody{ItemID: story, Note: "Again"})
	client.AssertDatabaseCount("recommendations", 2)
}

func TestThePublicPageShowsTheMinimalStorySignedOut(t *testing.T) {
	client := tests.New(t)
	mara, jonas, stranger := person(t, client, "mara"), person(t, client, "jonas"), person(t, client, "stranger")
	befriend(t, client, mara, jonas)
	story := readableStory(t, client, mara, "Harbour hearing")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Note: "See https://example.org/x"})
	client.ActingAs(&jonas).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "Agreed"}).AssertOK()

	page := client.Get("/@mara/recommends").AssertOK().AssertInertia("Recommendations/Show").
		AssertHeader("X-Robots-Tag", "noindex, nofollow")
	cards := page.Prop[[]social.Card]("cards")
	if len(cards) != 1 || cards[0].Story != nil || cards[0].Item == nil || cards[0].Comments != nil {
		t.Fatalf("signed out: %+v", cards)
	}
	if !strings.Contains(page.Body, "Harbour hearing") || strings.Contains(page.Body, "Summary of Harbour hearing") {
		t.Error("the signed-out page must show the title and no summary")
	}
	// A stranger signed in sees the same; a friend the full tile and the comments.
	strangerCards := client.ActingAs(&stranger).Get("/@mara/recommends").Prop[[]social.Card]("cards")
	if strangerCards[0].Story != nil || strangerCards[0].Comments != nil || strangerCards[0].CanComment {
		t.Errorf("stranger: %+v", strangerCards[0])
	}
	friendCards := client.ActingAs(&jonas).Get("/@MARA/recommends").Prop[[]social.Card]("cards")
	if friendCards[0].Story == nil || len(friendCards[0].Comments) != 1 || !friendCards[0].CanComment {
		t.Errorf("friend: %+v", friendCards[0])
	}
	client.Get("/@nobody_here/recommends").AssertNotFound()
	client.Get("/mara/recommends").AssertNotFound()
	client.Get("/favicon.ico").AssertOK()
}

func TestThePublicPageIsPaginated(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Paged")
	for i := range 21 {
		exec(t, client.Context(), `insert into recommendations (from_user_id, item_id, note, public, created_at)
			values ($1, $2, $3, true, now() - make_interval(mins => $4))`, mara.ID, story, fmt.Sprint(i), i)
	}
	first := client.Get("/@mara/recommends").AssertProp("more", true).Prop[[]social.Card]("cards")
	second := client.Get("/@mara/recommends?page=2").AssertProp("more", false).Prop[[]social.Card]("cards")
	if len(first) != 20 || len(second) != 1 || second[0].Note != "20" {
		t.Errorf("pages of %d and %d", len(first), len(second))
	}
}

func TestRecipientsOnlyRecommendationsOnThePaidPlan(t *testing.T) {
	client := tests.New(t)
	lea, jonas, mara := person(t, client, "lea", paid), person(t, client, "jonas"), person(t, client, "mara")
	befriend(t, client, lea, jonas)
	befriend(t, client, lea, mara)
	story := readableStory(t, client, lea, "Night bus pilot")
	asLea := client.ActingAs(&lea)

	asLea.GetJSON(fmt.Sprintf("/items/%d/recommendation", story)).AssertJSONPath("paid", true).AssertJSONPath("defaultPublic", true)
	asLea.PostJSON("/recommendations", recommendBody{ItemID: story, Public: false}).AssertInvalid("friends")
	rec := recommend(t, asLea, recommendBody{ItemID: story, Friends: []string{"jonas"}, Public: false})
	if rec.Public {
		t.Fatal("recipients-only came out public")
	}

	client.Get("/@lea/recommends").AssertProp("cards", []any{})
	client.ActingAs(&mara).Get("/@lea/recommends").AssertProp("cards", []any{})
	client.ActingAs(&mara).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "hi"}).AssertNotFound()
	mStory := client.ActingAs(&mara).WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", story))
	mStory.AssertNotFound()
	if cards := client.ActingAs(&jonas).Get("/@lea/recommends").Prop[[]social.Card]("cards"); len(cards) != 1 {
		t.Errorf("the recipient sees %d", len(cards))
	}

	// The paid combined feed: Mara is on free and sees a teaser; Jonas too.
	client.ActingAs(&mara).Get("/friends").AssertProp("feed", []any{}).AssertProp("paid", false)
	// The default follows Settings.
	exec(t, client.Context(), `update users set settings = settings || '{"recommend_private": true}' where id = $1`, lea.ID)
	lea, _ = model.Find[models.User](client.Context(), lea.ID)
	client.ActingAs(&lea).GetJSON(fmt.Sprintf("/items/%d/recommendation", story)).AssertJSONPath("defaultPublic", false)
}

func TestThePaidCombinedFeedShowsFriendsRecommendations(t *testing.T) {
	client := tests.New(t)
	lea, jonas, mara := person(t, client, "lea", paid), person(t, client, "jonas"), person(t, client, "mara")
	befriend(t, client, lea, jonas)
	befriend(t, client, lea, mara)
	story := readableStory(t, client, jonas, "Funding round")
	other := readableStory(t, client, mara, "Private one")
	recommend(t, client.ActingAs(&jonas), recommendBody{ItemID: story, Note: "Hype, but"})
	client.Command("users:plan mara paid").AssertSuccessful()
	mara, _ = model.Find[models.User](client.Context(), mara.ID)
	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: other, Friends: []string{"lea"}, Public: false})
	noLongerToLea := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: other, Friends: []string{"lea"}, Public: false})
	exec(t, client.Context(), `delete from recommendation_recipients where recommendation_id = $1`, noLongerToLea.ID)

	feed := client.ActingAs(&lea).Get("/friends").Prop[[]social.Card]("feed")
	if len(feed) != 2 {
		t.Fatalf("feed has %d, want jonas's public one and mara's to lea: %+v", len(feed), cardIDs(feed))
	}
}

func TestRecommendingAStoryYouCantSeeIsNotFound(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	story := readableStory(t, client, jonas, "Not Mara's")
	client.ActingAs(&mara).PostJSON("/recommendations", recommendBody{ItemID: story}).AssertNotFound()
	client.ActingAs(&mara).GetJSON(fmt.Sprintf("/items/%d/recommendation", story)).AssertNotFound()
	client.AssertDatabaseCount("recommendations", 0)
}

func TestRecommendationsAreLimitedPerDay(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Often")
	asMara := client.ActingAs(&mara)
	for i := range 50 {
		asMara.PostJSON("/recommendations", recommendBody{ItemID: story}).AssertOK()
		if i%10 == 9 {
			client.Travel(time.Minute + time.Second)
		}
	}
	asMara.PostJSON("/recommendations", recommendBody{ItemID: story}).AssertInvalid("note")
	client.Travel(24 * time.Hour)
	asMara.PostJSON("/recommendations", recommendBody{ItemID: story}).AssertOK()
}

func TestNotesAreCheckedAndCleaned(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Noted")
	asMara := client.ActingAs(&mara)
	asMara.PostJSON("/recommendations", recommendBody{ItemID: story, Note: strings.Repeat("ä", 501)}).AssertInvalid("note")
	recommend(t, asMara, recommendBody{ItemID: story, Note: strings.Repeat("ä", 500)})
	recommend(t, asMara, recommendBody{ItemID: story, Note: "  two\x00 lines\n\n\n\nhere\t "})
	client.AssertDatabaseHas("recommendations", db.Values{"note": "two lines\n\nhere"})
}

// Friends never influence ranking (architecture §8): the stream and its
// "Why?" lines come out byte for byte the same with friends,
// recommendations, comments, recommend events and the friends' own votes,
// saves and opens around.
func TestFriendsAndRecommendationsDoNotChangeTheStream(t *testing.T) {
	client := tests.New(t)
	reader, mara := person(t, client, "reader"), person(t, client, "mara")
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, reader.ID, bote, "filter")
	follow(t, client, mara.ID, bote, "filter")
	var ids []int64
	for i := range 9 {
		ids = append(ids, addStory(t, client, fixtureStory{Source: bote, Title: fmt.Sprint("Story ", i),
			Age: time.Duration(i+1) * time.Hour, Facts: 40 + i*5, Hype: 20 + i*3, AI: 5, Labels: []string{"local"}}))
	}
	asReader := client.ActingAs(&reader)
	asReader.PutJSON(fmt.Sprintf("/items/%d/vote", ids[3]), map[string]any{"value": 1}).AssertNoContent()

	render := func() string {
		t.Helper()
		if err := stream.Forget(client.Context(), reader.ID); err != nil {
			t.Fatal(err)
		}
		res := asReader.Get("/stream").AssertOK()
		blocks, err := json.Marshal(res.Prop[any]("blocks"))
		if err != nil {
			t.Fatal(err)
		}
		return string(blocks)
	}
	before := render()
	if !strings.Contains(before, "Story 3") || !strings.Contains(before, `"why"`) {
		t.Fatalf("the stream is missing its stories: %s", before)
	}

	befriend(t, client, reader, mara)
	asMara := client.ActingAs(&mara)
	for _, id := range []int64{ids[8], ids[7], ids[0]} {
		rec := recommend(t, asMara, recommendBody{ItemID: id, Friends: []string{"reader"}, Note: "Read this"})
		asReader.PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "ok"}).AssertOK()
	}
	recommend(t, asReader, recommendBody{ItemID: ids[5], Friends: []string{"mara"}})
	// A friend's own reading: votes, saves and opens of the same stories.
	asMara.PutJSON(fmt.Sprintf("/items/%d/vote", ids[1]), map[string]any{"value": 1}).AssertNoContent()
	asMara.PutJSON(fmt.Sprintf("/items/%d/vote", ids[6]), map[string]any{"value": -1}).AssertNoContent()
	asMara.PutJSON(fmt.Sprintf("/items/%d/save", ids[2]), nil).AssertSuccessful()
	asMara.PutJSON(fmt.Sprintf("/items/%d/save", ids[3]), nil).AssertSuccessful()
	for _, id := range []int64{ids[4], ids[2], ids[0]} {
		asMara.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", id)).AssertFound()
	}

	if after := render(); after != before {
		t.Errorf("the stream changed with friends around:\nbefore %s\nafter  %s", before, after)
	}
}
