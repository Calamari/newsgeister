package feature_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/social"
	"app/tests"
)

type searchResults struct {
	Results []map[string]any `json:"results"`
}

func TestFriendRequestsAreSentByHandleAndAccepted(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	asMara, asJonas := client.ActingAs(&mara), client.ActingAs(&jonas)

	asMara.From("/friends").PostJSON("/friend-requests", map[string]any{"handle": "@Jonas"}).AssertRedirect("/friends")
	asMara.Get("/friends").AssertProp("requests.sent.0.handle", "jonas")
	asJonas.Get("/friends").AssertProp("requests.incoming.0.handle", "mara")

	asJonas.From("/friends").PutJSON("/friend-requests/mara", map[string]any{"accept": true}).AssertRedirect("/friends")
	asMara.Get("/friends").AssertProp("friends.total", 1.0).AssertProp("friends.list.0.handle", "jonas")
	asJonas.Get("/friends").AssertProp("friends.list.0.handle", "mara").AssertProp("requests.incoming", []any{})

	// Ending it: both edges go, for both of them.
	asJonas.From("/friends").DeleteJSON("/friends/mara").AssertRedirect("/friends")
	asMara.Get("/friends").AssertProp("friends.total", 0.0)
	client.AssertDatabaseCount("connections", 0)
	asJonas.DeleteJSON("/friends/mara").AssertNotFound()
}

func TestAskingSomeoneWhoAskedYouMakesYouFriends(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")

	client.ActingAs(&mara).PostJSON("/friend-requests", map[string]any{"handle": "jonas"})
	client.ActingAs(&jonas).PostJSON("/friend-requests", map[string]any{"handle": "mara"}).
		AssertFlash("toast", "You are friends now.")
	client.ActingAs(&mara).Get("/friends").AssertProp("friends.list.0.handle", "jonas")
}

func TestDecliningIsSilentAndCancellingTakesTheRequestBack(t *testing.T) {
	client := tests.New(t)
	mara, jonas, lea := person(t, client, "mara"), person(t, client, "jonas"), person(t, client, "lea")
	asMara := client.ActingAs(&mara).From("/friends")

	asMara.PostJSON("/friend-requests", map[string]any{"handle": "jonas"})
	client.ActingAs(&jonas).From("/friends").PutJSON("/friend-requests/mara", map[string]any{"accept": false}).AssertRedirectBack()
	// Mara still sees "requested"; asking again changes nothing.
	asMara.Get("/friends").AssertProp("requests.sent.0.handle", "jonas")
	asMara.PostJSON("/friend-requests", map[string]any{"handle": "jonas"}).AssertFlash("toast", "Request sent.")
	client.ActingAs(&jonas).Get("/friends").AssertProp("requests.incoming", []any{})
	client.AssertDatabaseHas("connections", db.Values{"from_user_id": mara.ID, "to_user_id": jonas.ID, "status": "declined"})
	// Answering it again is a 404: there is nothing waiting.
	client.ActingAs(&jonas).PutJSON("/friend-requests/mara", map[string]any{"accept": true}).AssertNotFound()

	asMara.PostJSON("/friend-requests", map[string]any{"handle": "lea"})
	asMara.DeleteJSON("/friend-requests/lea").AssertRedirectBack()
	client.ActingAs(&lea).Get("/friends").AssertProp("requests.incoming", []any{})

	asMara.PostJSON("/friend-requests", map[string]any{"handle": "nobody_here"}).AssertInvalid("handle")
	asMara.PostJSON("/friend-requests", map[string]any{"handle": "mara"}).AssertInvalid("handle")
}

func TestFriendRequestsAreLimitedPerDay(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	asMara := client.ActingAs(&mara).From("/friends")
	for i := range 30 {
		other := person(t, client, fmt.Sprintf("someone_%02d", i))
		asMara.PostJSON("/friend-requests", map[string]any{"handle": other.Handle}).AssertRedirectBack()
		if i%15 == 14 {
			client.Travel(time.Minute + time.Second) // past the per-minute throttle
		}
	}
	last := person(t, client, "one_too_many")
	asMara.PostJSON("/friend-requests", map[string]any{"handle": last.Handle}).AssertInvalid("handle")
}

func TestBlockingHidesBothPeopleEverywhere(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	stranger := person(t, client, "lea")
	befriend(t, client, mara, jonas)
	story := readableStory(t, client, mara, "Shared story")
	asMara, asJonas := client.ActingAs(&mara), client.ActingAs(&jonas)
	rec := recommend(t, asMara, recommendBody{ItemID: story, Friends: []string{"jonas"}, Note: "Look", Public: true})
	jonasStory := readableStory(t, client, jonas, "Story of Jonas")
	recommend(t, asJonas, recommendBody{ItemID: jonasStory, Note: "Worth it", Public: true})

	asJonas.From("/settings").PostJSON("/blocks", map[string]any{"handle": "mara"}).AssertRedirect("/settings")
	client.AssertDatabaseMissing("connections", db.Values{"from_user_id": mara.ID, "to_user_id": jonas.ID})

	for _, as := range []struct {
		name string
		who  string
	}{{"jonas", "mara"}, {"mara", "jonas"}} {
		viewer := asJonas
		if as.name == "mara" {
			viewer = asMara
		}
		// The page opens as it does signed out: a 404 would tell them
		// about the block.
		page := viewer.Get("/@"+as.who+"/recommends").AssertOK().AssertPropMissing("hidden").
			AssertProp("blocking", as.name == "jonas").AssertProp("friends", false)
		signedOut := client.Get("/@" + as.who + "/recommends").Prop[[]social.Card]("cards")
		if got := page.Prop[[]social.Card]("cards"); !reflect.DeepEqual(got, signedOut) {
			t.Errorf("%s sees %+v on /@%s/recommends across the block, signed out shows %+v", as.name, got, as.who, signedOut)
		}
		if as.name == "mara" {
			// Jonas blocked Mara: his page looks to her as to any stranger
			// signed in, so nothing on it tells her about the block.
			asStranger := client.ActingAs(&stranger).Get("/@jonas/recommends")
			for _, prop := range []string{"cards", "blocking", "friends", "self", "signedIn", "publicCount"} {
				if got, want := page.Prop[any](prop), asStranger.Prop[any](prop); !reflect.DeepEqual(got, want) {
					t.Errorf("Mara sees %s = %v on the page of Jonas, who blocked her; a stranger sees %v", prop, got, want)
				}
			}
			// Recommending a story from it on opens for her as for the stranger.
			dialog := fmt.Sprintf("/items/%d/recommendation", jonasStory)
			client.ActingAs(&stranger).GetJSON(dialog).AssertOK()
			asMara.GetJSON(dialog).AssertOK()
		}
		found := viewer.GetJSON("/friends/search?q=" + as.who[:3]).AssertOK().JSON[searchResults]()
		if len(found.Results) != 0 {
			t.Errorf("%s finds %v across the block", as.name, found.Results)
		}
		viewer.Get("/friends").AssertProp("friends.total", 0.0)
	}
	// Mara's public recommendation shows to Jonas as to anyone signed out:
	// no summary, no comments.
	if cards := asJonas.Get("/@mara/recommends").Prop[[]social.Card]("cards"); len(cards) != 1 ||
		cards[0].Story != nil || cards[0].Item == nil || cards[0].Comments != nil || cards[0].CanComment {
		t.Errorf("Jonas sees Mara's page across the block as %+v, want the signed-out view", cards)
	}
	// Jonas's inbox no longer shows Mara's recommendation, nor its count.
	asJonas.Get("/friends").AssertProp("inbox", []any{}).AssertProp("friendsUnread", 0.0)
	asJonas.PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "hi"}).AssertNotFound()

	// Mara's request is dropped without her knowing; Jonas's needs an unblock.
	asMara.PostJSON("/friend-requests", map[string]any{"handle": "jonas"}).AssertFlash("toast", "Request sent.")
	asJonas.Get("/friends").AssertProp("requests.incoming", []any{})
	asJonas.PostJSON("/friend-requests", map[string]any{"handle": "mara"}).AssertInvalid("handle")

	asJonas.Get("/settings").AssertProp("blocked.0.handle", "mara")
	asJonas.From("/settings").DeleteJSON("/blocks/mara").AssertRedirectBack()
	asJonas.Get("/settings").AssertProp("blocked", []any{})
	asMara.Get("/@jonas/recommends").AssertOK()
}

func TestTheHandleSearchShowsHandlesAndPublicCountsOnly(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	for i := range 25 {
		person(t, client, fmt.Sprintf("lea_%02d", i))
	}
	leo := person(t, client, "leo")
	story := readableStory(t, client, leo, "Leo's pick")
	recommend(t, client.ActingAs(&leo), recommendBody{ItemID: story, Public: true})
	unverified := person(t, client, "lena")
	exec(t, client.Context(), `update users set email_verified_at = null where id = $1`, unverified.ID)
	asMara := client.ActingAs(&mara).From("/friends")

	if r := asMara.GetJSON("/friends/search?q=l").AssertOK().JSON[searchResults](); len(r.Results) != 0 {
		t.Errorf("one letter found %d", len(r.Results))
	}
	r := asMara.GetJSON("/friends/search?q=LE").AssertOK().JSON[searchResults]()
	if len(r.Results) != 20 {
		t.Fatalf("found %d, want the first 20", len(r.Results))
	}
	for _, found := range r.Results {
		if strings.HasPrefix(found["handle"].(string), "lena") {
			t.Errorf("found an unverified account")
		}
		for key := range found {
			if key != "handle" && key != "publicRecommendations" && key != "state" {
				t.Errorf("search shows %q", key)
			}
		}
	}
	leoFound := asMara.GetJSON("/friends/search?q=@leo").JSON[searchResults]()
	if len(leoFound.Results) != 1 || leoFound.Results[0]["publicRecommendations"] != 1.0 {
		t.Errorf("leo: %v", leoFound.Results)
	}
	// The pattern characters of LIKE are only characters.
	if r := asMara.GetJSON("/friends/search?q=__").JSON[searchResults](); len(r.Results) != 0 {
		t.Errorf("__ found %d", len(r.Results))
	}
	client.GetJSON("/friends/search?q=le").AssertUnauthorized()
}

func TestRequestStateShowsInTheSearch(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	client.ActingAs(&jonas).PostJSON("/friend-requests", map[string]any{"handle": "mara"})
	r := client.ActingAs(&mara).GetJSON("/friends/search?q=jo").JSON[searchResults]()
	if len(r.Results) != 1 || r.Results[0]["state"] != "asked" {
		t.Errorf("results: %v", r.Results)
	}
	r = client.ActingAs(&jonas).GetJSON("/friends/search?q=ma").JSON[searchResults]()
	if len(r.Results) != 1 || r.Results[0]["state"] != "requested" {
		t.Errorf("results: %v", r.Results)
	}
}

func TestTheSocialSeedLoadsOnceAndNeverInProduction(t *testing.T) {
	client := tests.New(t)

	client.Command("db:seed social").AssertSuccessful()

	for _, handle := range []string{"mara", "jonas", "lea", "spammy"} {
		client.AssertDatabaseHas("users", db.Values{"handle": handle})
	}
	client.AssertDatabaseHas("users", db.Values{"handle": "lea", "plan": "paid"})
	client.AssertDatabaseHas("connections", db.Values{"status": "blocked"})
	client.AssertDatabaseHas("connections", db.Values{"status": "pending"})
	client.AssertDatabaseHas("invites", db.Values{"accepted_at": nil})
	client.Command("db:seed social").AssertFailed()

	production := tests.New(t, laraveltest.Env(legalEnv), laraveltest.Env(map[string]string{"APP_ENV": "production", "QUEUE_CONNECTION": "database",
		"EMAIL_HMAC_KEY": "base64:cHJvZHVjdGlvbi1lbWFpbC1rZXktZm9yLXRoZS10ZXN0"}))
	production.Command("db:seed social").AssertFailed()
	production.AssertDatabaseMissing("users", db.Values{"handle": "mara"})
}
