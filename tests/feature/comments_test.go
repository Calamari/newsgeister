package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/social"
	"app/tests"
)

type commentAnswer struct {
	Comment social.Comment `json:"comment"`
}

func TestFriendsCommentOnRecommendationsAndDeleteThem(t *testing.T) {
	client := tests.New(t)
	mara, jonas, lea := person(t, client, "mara"), person(t, client, "jonas"), person(t, client, "lea")
	stranger := person(t, client, "stranger")
	befriend(t, client, mara, jonas)
	befriend(t, client, mara, lea)
	story := readableStory(t, client, mara, "Toaster")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Friends: []string{"jonas"}})
	path := fmt.Sprintf("/recommendations/%d/comments", rec.ID)

	// Lea, a friend but no recipient, may comment on a public one.
	jonasSays := client.ActingAs(&jonas).PostJSON(path, map[string]any{"body": "Lovely, see https://example.org"}).
		AssertOK().JSON[commentAnswer]().Comment
	leaSays := client.ActingAs(&lea).PostJSON(path, map[string]any{"body": "Same"}).AssertOK().JSON[commentAnswer]().Comment
	client.ActingAs(&stranger).PostJSON(path, map[string]any{"body": "Me too"}).AssertNotFound()
	client.PostJSON(path, map[string]any{"body": "Anonymous"}).AssertUnauthorized()

	client.ActingAs(&jonas).PostJSON(path, map[string]any{"body": strings.Repeat("x", 1001)}).AssertInvalid("body")
	client.ActingAs(&jonas).PostJSON(path, map[string]any{"body": " \n "}).AssertInvalid("body")

	// The author deletes theirs; the recommender any; nobody else.
	client.ActingAs(&lea).DeleteJSON(fmt.Sprintf("/comments/%d", jonasSays.ID)).AssertNotFound()
	client.ActingAs(&jonas).DeleteJSON(fmt.Sprintf("/comments/%d", jonasSays.ID)).AssertNoContent()
	client.ActingAs(&mara).DeleteJSON(fmt.Sprintf("/comments/%d", leaSays.ID)).AssertNoContent()
	client.AssertDatabaseCount("comments", 0)
}

func TestAfterUnfriendingTheInboxStaysButTheCommentsGo(t *testing.T) {
	client := tests.New(t)
	lea, jonas := person(t, client, "lea", paid), person(t, client, "jonas")
	befriend(t, client, lea, jonas)
	story := readableStory(t, client, lea, "Kept")
	rec := recommend(t, client.ActingAs(&lea), recommendBody{ItemID: story, Friends: []string{"jonas"}, Public: false})
	client.ActingAs(&jonas).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "Thanks"}).AssertOK()

	client.ActingAs(&lea).From("/friends").DeleteJSON("/friends/jonas").AssertRedirect("/friends")

	cards := client.ActingAs(&jonas).Get("/friends").Prop[[]social.Card]("inbox")
	if len(cards) != 1 || cards[0].Comments != nil || cards[0].CanComment {
		t.Fatalf("after unfriending: %+v", cards)
	}
	client.ActingAs(&jonas).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "Still?"}).AssertNotFound()
	// The story still opens for him: it was sent to him.
	client.ActingAs(&jonas).WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", story)).AssertFound()
}

func TestCommentsAreThrottled(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	befriend(t, client, mara, jonas)
	story := readableStory(t, client, mara, "Busy")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story})
	path := fmt.Sprintf("/recommendations/%d/comments", rec.ID)
	asJonas := client.ActingAs(&jonas)
	for i := range 10 {
		asJonas.PostJSON(path, map[string]any{"body": fmt.Sprint("comment ", i)}).AssertOK()
	}
	asJonas.PostJSON(path, map[string]any{"body": "eleven"}).AssertInvalid("body")
	client.Travel(time.Minute + time.Second)
	asJonas.PostJSON(path, map[string]any{"body": "later"}).AssertOK()
}

func TestBlockedPeoplesCommentsAreHidden(t *testing.T) {
	client := tests.New(t)
	mara, jonas, lea := person(t, client, "mara"), person(t, client, "jonas"), person(t, client, "lea")
	befriend(t, client, mara, jonas)
	befriend(t, client, mara, lea)
	story := readableStory(t, client, mara, "Crowded")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story})
	client.ActingAs(&jonas).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "From jonas"}).AssertOK()
	client.ActingAs(&lea).From("/friends").PostJSON("/blocks", map[string]any{"handle": "jonas"}).AssertRedirect("/friends")

	cards := client.ActingAs(&lea).Get("/@mara/recommends").Prop[[]social.Card]("cards")
	if len(cards) != 1 || len(cards[0].Comments) != 0 {
		t.Errorf("lea sees %+v", cards[0].Comments)
	}
	client.AssertDatabaseHas("comments", db.Values{"body": "From jonas"})
}
