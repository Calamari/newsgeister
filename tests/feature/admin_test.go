package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/tests"
)

// asAdmin returns client signed in as an admin.
func asAdmin(client *laraveltest.Client) *laraveltest.Client {
	admin := client.Create(factories.User.State(factories.Admin))

	return client.ActingAs(&admin)
}

func TestTheAdminAreaAsksGuestsToSignIn(t *testing.T) {
	client := tests.New(t)

	client.Get("/admin/sources").AssertRedirect("/login")
}

func TestTheAdminAreaDoesNotExistForReaders(t *testing.T) {
	client := tests.New(t)
	reader := client.Create(factories.User)

	client.ActingAs(&reader).Get("/admin/sources").AssertNotFound()
	client.ActingAs(&reader).Get("/admin/eval").AssertNotFound()
}

func TestAdminsOpenTheAdminArea(t *testing.T) {
	asAdmin(tests.New(t)).Get("/admin/sources").AssertOK().AssertInertia("Admin/Sources/Index")
}

func TestTheMakeAdminCommandGivesAndTakesAccess(t *testing.T) {
	client := tests.New(t)
	reader := client.Create(factories.User)

	client.Command("users:make-admin @" + reader.Handle).AssertSuccessful()
	client.AssertDatabaseHas("users", db.Values{"id": reader.ID, "is_admin": true})
	client.Command("users:make-admin --revoke " + reader.Handle).AssertSuccessful()
	client.AssertDatabaseHas("users", db.Values{"id": reader.ID, "is_admin": false})
	client.Command("users:make-admin nobody_here").AssertFailed()
}

func TestAnAdminURLWithANonNumericIDIsNotFound(t *testing.T) {
	admin := asAdmin(tests.New(t))

	admin.Get("/admin/sources/feeds").AssertNotFound()
	admin.Post("/admin/sources/feeds/fetches", nil).AssertNotFound()
}

func TestTheAdminCountsCoverTheLastSevenDays(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	insertItem(t, ctx, sourceID, itemRow{state: "ready"})
	old := insertItem(t, ctx, sourceID, itemRow{state: "ready"})
	if _, err := db.Exec(ctx, "update items set created_at = now() - interval '8 days' where id = $1", old); err != nil {
		t.Fatal(err)
	}

	asAdmin(client).Get("/admin/sources").
		AssertProp("windowDays", 7).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.First("sources", func(source *webtest.JSON) {
				source.Equals("itemsInWindow", 1).Equals("itemsReady", 1).Etc()
			}).Etc()
		})
}

func TestAdminsSeeTheSourcesAndTheirItems(t *testing.T) {
	client := tests.New(t)
	site := newsSite(t)
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	admin := asAdmin(client)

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
	client := tests.New(t)
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	ctx := client.Context()
	if _, err := db.From(ctx).ExecContext(ctx, "update sources set next_fetch_at = now() + interval '5 hours'"); err != nil {
		t.Fatal(err)
	}

	asAdmin(client).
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
