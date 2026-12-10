package feature_test

import (
	"fmt"
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/tests"
)

func previewSource(t *testing.T, client *laraveltest.Client, title string) int64 {
	t.Helper()
	var id int64
	err := db.From(client.Context()).QueryRowContext(client.Context(), `
		insert into sources (kind, url, title, created_at, updated_at)
		values ('rss', 'https://' || $1 || '.example/feed.xml', $1, now(), now()) returning id`, title).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func TestStoriesOfSourcesSomeoneDoesNotFollowStayOutOfReach(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	preview := previewSource(t, client, "somebodys-preview")
	catalogue := streamSource(t, client, "Catalogue Only")
	hidden := addStory(t, client, fixtureStory{Source: preview, Title: "Not yours", Facts: 80})
	unfollowed := addStory(t, client, fixtureStory{Source: catalogue, Title: "Not followed", Facts: 80})
	reader := client.ActingAs(&user)

	for _, id := range []int64{hidden, unfollowed} {
		reader.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", id)).AssertNotFound()
		reader.PutJSON(fmt.Sprintf("/items/%d/vote", id), map[string]any{"value": 1}).AssertNotFound()
		reader.PutJSON(fmt.Sprintf("/items/%d/save", id), nil).AssertNotFound()
	}
	reader.PostJSON("/events", map[string]any{"impressions": []int64{hidden, unfollowed}}).AssertNoContent()
	client.AssertDatabaseMissing("events", db.Values{"user_id": user.ID})
	client.AssertDatabaseMissing("votes", db.Values{"user_id": user.ID})
	client.AssertDatabaseMissing("saves", db.Values{"user_id": user.ID})

	reader.Post("/subscriptions", url.Values{"sourceId": {fmt.Sprint(preview)}}).AssertNotFound()
	client.AssertDatabaseMissing("subscriptions", db.Values{"user_id": user.ID})
	client.AssertDatabaseHas("sources", db.Values{"id": preview, "activated_at": nil})
}

func TestAPreviewIsOpenToThePersonWhoseDiscoveryFoundIt(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	preview := previewSource(t, client, "found-it")
	story := addStory(t, client, fixtureStory{Source: preview, Title: "Found", Facts: 80})
	exec(t, client.Context(), `
		insert into source_discoveries (user_id, url, status, options, created_at, updated_at)
		values ($1, 'https://found-it.example', 'done', jsonb_build_array(jsonb_build_object('sourceId', $2::bigint)), now(), now())`,
		user.ID, preview)
	reader := client.ActingAs(&user)

	reader.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", story)).AssertHeaderContains("Location", "https://example.org/")
	reader.PostJSON("/subscriptions", map[string]any{"sourceId": preview}).AssertRedirect("/sources")
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "source_id": preview})
}

func TestSavedStoriesStayOpenAfterUnfollowing(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	bote := streamSource(t, client, "Stadtbote")
	follow(t, client, user.ID, bote, "filter")
	story := addStory(t, client, fixtureStory{Source: bote, Title: "Keep", Facts: 80})
	reader := client.ActingAs(&user)
	reader.PutJSON(fmt.Sprintf("/items/%d/save", story), nil).AssertNoContent()

	reader.DeleteJSON(fmt.Sprintf("/subscriptions/%d", bote), nil)
	reader.PutJSON(fmt.Sprintf("/items/%d/vote", story), map[string]any{"value": 1}).AssertNoContent()
}
