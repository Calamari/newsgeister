package feature_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/tests"
)

var adminCredentials = laraveltest.Env(map[string]string{"ADMIN_USER": "admin", "ADMIN_PASSWORD": "secret"})

func basicAuth(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

func TestTheAdminAreaDoesNotExistWithoutCredentials(t *testing.T) {
	client := tests.New(t)

	client.Get("/admin/sources").AssertNotFound()
	client.WithHeader("Authorization", basicAuth("", "")).Get("/admin/sources").AssertNotFound()
}

func TestTheAdminAreaAsksForCredentials(t *testing.T) {
	client := tests.New(t, adminCredentials)

	client.Get("/admin/sources").AssertUnauthorized().AssertHeaderContains("WWW-Authenticate", "Basic")
	client.WithHeader("Authorization", basicAuth("admin", "wrong")).Get("/admin/sources").AssertUnauthorized()
}

func TestWrongAdminCredentialsAreRateLimited(t *testing.T) {
	client := tests.New(t, adminCredentials)
	guesser := client.WithHeader("Authorization", basicAuth("admin", "guess"))

	for range 5 {
		guesser.Get("/admin/sources").AssertUnauthorized()
	}
	guesser.Get("/admin/sources").AssertStatus(http.StatusTooManyRequests)
	client.WithHeader("Authorization", basicAuth("admin", "secret")).Get("/admin/sources").AssertStatus(http.StatusTooManyRequests)
}

func TestAnAdminURLWithANonNumericIDIsNotFound(t *testing.T) {
	admin := tests.New(t, adminCredentials).WithHeader("Authorization", basicAuth("admin", "secret"))

	admin.Get("/admin/sources/feeds").AssertNotFound()
	admin.Post("/admin/sources/feeds/fetches", nil).AssertNotFound()
}

func TestTheAdminCountsCoverTheLastSevenDays(t *testing.T) {
	client := tests.New(t, adminCredentials)
	ctx := client.Context()
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	insertItem(t, ctx, sourceID, itemRow{state: "ready"})
	old := insertItem(t, ctx, sourceID, itemRow{state: "ready"})
	if _, err := db.Exec(ctx, "update items set created_at = now() - interval '8 days' where id = $1", old); err != nil {
		t.Fatal(err)
	}

	client.WithHeader("Authorization", basicAuth("admin", "secret")).Get("/admin/sources").
		AssertProp("windowDays", 7).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.First("sources", func(source *webtest.JSON) {
				source.Equals("itemsInWindow", 1).Equals("itemsReady", 1).Etc()
			}).Etc()
		})
}

func TestAdminsSeeTheSourcesAndTheirItems(t *testing.T) {
	client := tests.New(t, adminCredentials)
	site := newsSite(t)
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	admin := client.WithHeader("Authorization", basicAuth("admin", "secret"))

	admin.Get("/admin/sources").AssertOK().AssertInertia("Admin/Sources/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("sources", 1).First("sources", func(source *webtest.JSON) {
				source.Equals("title", "Test Gazette").
					Equals("health", "ok").
					Equals("itemsInWindow", 3).
					Equals("itemsReady", 2).
					Equals("itemsDuplicate", 1).
					Etc()
			}).Etc()
		})

	admin.Get(fmt.Sprintf("/admin/sources/%d", sourceID)).AssertOK().AssertInertia("Admin/Sources/Show").
		AssertProp("source.id", sourceID).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("items", 3).Etc()
		})

	admin.Get("/admin/sources/999999").AssertNotFound()
}

func TestAdminsCanFetchASourceNow(t *testing.T) {
	client := tests.New(t, adminCredentials)
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	ctx := client.Context()
	if _, err := db.From(ctx).ExecContext(ctx, "update sources set next_fetch_at = now() + interval '5 hours'"); err != nil {
		t.Fatal(err)
	}

	client.WithHeader("Authorization", basicAuth("admin", "secret")).
		Post(fmt.Sprintf("/admin/sources/%d/fetches", sourceID), nil).
		AssertRedirect(fmt.Sprintf("/admin/sources/%d", sourceID)).
		AssertFlash("toast", "Queued: the fetcher picks this source up in its next round.")

	var due bool
	if err := db.From(ctx).QueryRowContext(ctx, "select next_fetch_at <= clock_timestamp() from sources").Scan(&due); err != nil {
		t.Fatal(err)
	}
	if !due {
		t.Error("the source is not due after fetch now")
	}
}
