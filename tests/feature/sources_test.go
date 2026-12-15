package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/internal/domain"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/tests"
)

// discover posts an address to "Add a source" and returns the page path
// it leads to.
func discover(t *testing.T, client *laraveltest.Client, address string) string {
	t.Helper()
	res := client.WithoutRedirects().Post("/sources/discoveries", url.Values{"url": {address}}).AssertRedirectContains("/sources/add?discovery=")

	return res.Header.Get("Location")
}

func TestAddingASourceFindsTheFeedOfAPage(t *testing.T) {
	client := tests.New(t)
	site := newsSite(t)
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)

	page := discover(t, reader, site.URL+"/")
	var sourceID int64
	reader.Get(page).AssertOK().AssertInertia("Sources/Add").
		AssertProp("discovery.status", "done").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("discovery.options", 1).
				First("discovery.options", func(o *webtest.JSON) {
					o.Equals("title", "Test Gazette").Equals("url", site.URL+"/feed.xml").Equals("known", false).Etc()
				}).
				Count("preview", 2). // the third entry is a copy of the first
				Etc()
		})
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		"select id from sources where url = $1 and activated_at is null", site.URL+"/feed.xml").Scan(&sourceID); err != nil {
		t.Fatalf("the found feed is not a preview source: %v", err)
	}

	// A preview source is neither fetched nor in the catalogue.
	client.Command("fetcher:run --once").AssertSuccessful()
	client.AssertDatabaseHas("sources", db.Values{"id": sourceID, "last_fetched_at": nil})
	reader.Get("/sources/catalogue").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("sources", 0).Etc()
	})

	reader.Post("/subscriptions", url.Values{
		"sourceId": {fmt.Sprint(sourceID)}, "mode": {"strong_only"}, "topics": {"Harbour,  city council , harbour"},
	}).AssertRedirect("/sources")
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "source_id": sourceID, "mode": "strong_only"})
	var topics string
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		"select array_to_string(topics, '|') from subscriptions where source_id = $1", sourceID).Scan(&topics); err != nil {
		t.Fatal(err)
	}
	if topics != "harbour|city council" {
		t.Errorf("topics = %q", topics)
	}

	client.Command("fetcher:run --once").AssertSuccessful()
	reader.Get("/sources").AssertOK().AssertInertia("Sources/Index").
		AssertProp("count", 1).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.First("sources", func(s *webtest.JSON) {
				s.Equals("id", sourceID).Equals("subscribed", true).Equals("paused", false).Etc()
			}).Etc()
		})
}

func TestAddingAKnownSourceReusesIt(t *testing.T) {
	client := tests.New(t)
	site := newsSite(t)
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)

	for _, address := range []string{site.URL + "/feed.xml", site.URL + "/"} {
		reader.Get(discover(t, reader, address)).AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("discovery.options", 1).
				First("discovery.options", func(o *webtest.JSON) {
					o.Equals("sourceId", sourceID).Equals("known", true).Etc()
				}).Etc()
		})
	}
	client.AssertDatabaseCount("sources", 1)
	client.AssertDatabaseCount("items", 0)
}

func TestAddingASourceRefusesPrivateAddresses(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"INGEST_ALLOW_PRIVATE_NETWORKS": "false"}))
	site := newsSite(t)
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)

	reader.Get(discover(t, reader, site.URL+"/feed.xml")).AssertOK().
		AssertProp("discovery.status", "failed").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Where("discovery.error", func(message string) bool {
				return strings.Contains(message, "private or local network")
			}).Etc()
		})
	if site.requests() != 0 {
		t.Errorf("the site got %d requests", site.requests())
	}
	client.AssertDatabaseCount("sources", 0)
}

func TestAddingASourceExplainsWhatWentWrong(t *testing.T) {
	client := tests.New(t)
	site := newsSite(t)
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)

	reader.Get(discover(t, reader, site.URL+"/missing")).AssertOK().
		AssertProp("discovery.status", "failed").
		AssertProp("discovery.error", "The site answered HTTP 404 Not Found.")
	reader.Get(discover(t, reader, "ftp://example.com/feed")).AssertOK().
		AssertProp("discovery.error", "That is not a web address. It should start with https:// or http://.")
}

func TestAddingSourcesIsRateLimited(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)

	for range 5 {
		discover(t, reader, "ftp://example.com/feed")
	}
	reader.Post("/sources/discoveries", url.Values{"url": {"ftp://example.com/feed"}}).AssertInvalid("url")
}

func TestDiscoveriesAreSeenOnlyByThoseWhoStartedThem(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	other := client.Create(factories.User)

	page := discover(t, client.ActingAs(&user), "ftp://example.com/feed")
	client.ActingAs(&other).Get(page).AssertNotFound()
}

func TestPeoplePauseAndRemoveTheirSources(t *testing.T) {
	client := tests.New(t)
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)
	path := fmt.Sprintf("/subscriptions/%d", sourceID)

	reader.Post("/subscriptions", url.Values{"sourceId": {fmt.Sprint(sourceID)}}).AssertRedirect("/sources")
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "source_id": sourceID, "mode": "filter", "paused": false})

	reader.WithoutRedirects().PatchJSON(path, map[string]any{"paused": true}).AssertFound()
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "paused": true})
	reader.Get("/sources").AssertInertiaMatches(func(props *webtest.JSON) {
		props.First("sources", func(s *webtest.JSON) { s.Equals("paused", true).Etc() }).Etc()
	})
	reader.PatchJSON(path, map[string]any{"paused": false})
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "paused": false})

	reader.WithoutRedirects().Delete(path).AssertFound()
	client.AssertDatabaseCount("subscriptions", 0)
	reader.Delete(path).AssertNotFound()
	reader.Post("/subscriptions", url.Values{"sourceId": {"999999"}}).AssertNotFound()
}

func TestTheCatalogueCountsReadersAnonymously(t *testing.T) {
	client := tests.New(t)
	busy := addSource(t, client, "https://busy.example/feed.xml")
	quiet := addSource(t, client, "https://quiet.example/feed.xml")
	quieter := addSource(t, client, "https://another.example/feed.xml")
	readers := client.CreateMany(6, factories.User)
	for i, u := range readers {
		subscribeTo(t, client, u, busy)
		if i < 2 {
			subscribeTo(t, client, u, quiet)
		}
		if i < 1 {
			subscribeTo(t, client, u, quieter)
		}
	}
	newcomer := client.Create(factories.User)

	client.ActingAs(&newcomer).Get("/sources/catalogue").AssertOK().AssertInertia("Sources/Catalogue").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("sources", 3).
			First("sources", func(s *webtest.JSON) {
				s.Equals("id", busy).Equals("readers", 6).Equals("fewReaders", false).Etc()
			}).
			// "A few readers" sort by title, whatever their exact count.
			Where("sources.1.id", func(id float64) bool { return int64(id) == quieter }).
			Where("sources.2.id", func(id float64) bool { return int64(id) == quiet }).
			Where("sources.1.readers", func(n float64) bool { return n == 0 }).
			Where("sources.1.fewReaders", func(few bool) bool { return few }).
			Etc()
	})
	client.ActingAs(&newcomer).Get("/sources/catalogue?q=quiet").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("sources", 1).Etc()
	})
	// Only busy has three readers, so nothing is suggested yet.
	client.ActingAs(&newcomer).Get("/sources").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("popular", 0).Etc()
	})
	// The catalogue's old address, from before it had a page of its own.
	client.ActingAs(&newcomer).WithoutRedirects().Get("/sources?tab=catalogue").AssertRedirect("/sources/catalogue")
}

// Seeded sources bring their category; an admin sets or clears others'.
func TestTheCatalogueShowsEachSourcesCategory(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	err := services.From(ctx).Store.UpsertSource(ctx, store.SeedSource{
		URL: "https://science.example/feed.xml", Title: "Science Daily", Kind: domain.KindRSS, Category: "science",
	})
	if err != nil {
		t.Fatal(err)
	}
	other := addSource(t, client, "https://other.example/feed.xml")
	reader := client.Create(factories.User)

	client.ActingAs(&reader).Get("/sources/catalogue").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Where("sources", func(list []any) bool {
			categories := map[string]string{}
			for _, s := range list {
				row := s.(map[string]any)
				categories[row["url"].(string)] = row["category"].(string)
			}
			return categories["https://science.example/feed.xml"] == "science" && categories["https://other.example/feed.xml"] == ""
		}).Etc()
	})

	page := fmt.Sprintf("/admin/sources/%d", other)
	admin := asAdmin(client).From(page)
	admin.PatchJSON(page, map[string]any{"category": "tech"}).AssertRedirect(page)
	client.AssertDatabaseHas("sources", db.Values{"id": other, "category": "tech", "show_images": true})
	admin.PatchJSON(page, map[string]any{"category": "gossip"}).AssertInvalid("category")
	client.AssertDatabaseHas("sources", db.Values{"id": other, "category": "tech"})
	admin.PatchJSON(page, map[string]any{"category": "none"}).AssertRedirect(page)
	client.AssertDatabaseHas("sources", db.Values{"id": other, "category": nil})
	client.ActingAs(&reader).PatchJSON(page, map[string]any{"category": "tech"}).AssertNotFound()
}

func TestTheCatalogueSuggestsSourcesOnceTwoHaveThreeReaders(t *testing.T) {
	client := tests.New(t)
	busy := addSource(t, client, "https://busy.example/feed.xml")
	busier := addSource(t, client, "https://busier.example/feed.xml")
	quiet := addSource(t, client, "https://quiet.example/feed.xml")
	readers := client.CreateMany(4, factories.User)
	for i, u := range readers {
		subscribeTo(t, client, u, busier)
		if i < 2 {
			subscribeTo(t, client, u, busy)
			subscribeTo(t, client, u, quiet)
		}
	}
	newcomer := client.Create(factories.User)

	client.ActingAs(&newcomer).Get("/sources").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("popular", 0).Etc()
	})
	// "Add a source" still offers the whole catalogue.
	client.ActingAs(&newcomer).Get("/sources/add").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("catalogue", 3).Etc()
	})

	subscribeTo(t, client, readers[2], busy)
	client.ActingAs(&newcomer).Get("/sources").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("popular", 2).
			Where("popular.0.id", func(id float64) bool { return int64(id) != quiet }).
			Where("popular.1.id", func(id float64) bool { return int64(id) != quiet }).
			Etc()
	})

	// Someone who already reads one of them has too few left to suggest.
	client.ActingAs(&readers[3]).Get("/sources").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("popular", 0).Etc()
	})
}

func subscribeTo(t *testing.T, client *laraveltest.Client, user models.User, sourceID int64) {
	t.Helper()
	client.ActingAs(&user).Post("/subscriptions", url.Values{"sourceId": {fmt.Sprint(sourceID)}}).AssertRedirect("/sources")
}
