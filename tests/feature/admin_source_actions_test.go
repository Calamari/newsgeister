package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/internal/domain"
	"app/tests"
)

func TestTheAdminSourcesListCountsReadersAndAllFailedItems(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	sourceID := source(t, client, "a")
	for range 3 {
		subscribeTo(t, client, client.Create(factories.User), sourceID)
	}
	exec(t, ctx, `update subscriptions set paused = true where id = (select min(id) from subscriptions)`)
	// A failure older than the page's window still counts for Retry failed.
	old := failEnrichment(t, client, sourceID)
	exec(t, ctx, `update items set created_at = now() - interval '30 days' where id = $1`, old)
	failEnrichment(t, client, sourceID)
	// One that failed at a step Retry can't run doesn't count.
	elsewhere := failEnrichment(t, client, sourceID)
	exec(t, ctx, `update items set failed_step = 'translation' where id = $1`, elsewhere)

	asAdmin(client).Get("/admin/sources").AssertInertiaMatches(func(props *webtest.JSON) {
		props.First("sources", func(source *webtest.JSON) {
			source.Equals("readers", 2).Equals("pausedReaders", 1).
				Equals("itemsFailed", 2).Equals("failedItems", 2).Etc()
		}).Etc()
	})
}

func TestAnAdminDeletesSourcesWithTheirItems(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	gone, alsoGone, kept := source(t, client, "a"), source(t, client, "b"), source(t, client, "c")
	reader := client.Create(factories.User)
	subscribeTo(t, client, reader, gone)
	subscribeTo(t, client, reader, kept)
	item := storyItem(t, ctx, gone, "Ferry line", harbourStory, domain.StateReady, time.Now().UTC())
	keptItem := storyItem(t, ctx, kept, "Ferry line", harbourStory, domain.StateReady, time.Now().UTC())
	exec(t, ctx, `insert into saves (user_id, item_id, created_at) values ($1, $2, now()), ($1, $3, now())`,
		reader.ID, item, keptItem)

	asAdmin(client).From("/admin/sources").
		DeleteJSON("/admin/sources", map[string]any{"sources": []int64{gone, alsoGone}}).
		AssertRedirect("/admin/sources").
		AssertFlash("toast", "Deleted 2 sources.")

	client.AssertDatabaseMissing("sources", db.Values{"id": gone})
	client.AssertDatabaseMissing("sources", db.Values{"id": alsoGone})
	client.AssertDatabaseMissing("items", db.Values{"id": item})
	client.AssertDatabaseMissing("saves", db.Values{"item_id": item})
	client.AssertDatabaseMissing("subscriptions", db.Values{"source_id": gone})
	client.AssertDatabaseHas("sources", db.Values{"id": kept})
	client.AssertDatabaseHas("saves", db.Values{"item_id": keptItem})
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": reader.ID, "source_id": kept})

	asAdmin(client).From("/admin/sources").
		DeleteJSON("/admin/sources", map[string]any{"sources": []int64{gone}}).
		AssertFlash("toast", "Deleted 0 sources.")
}

func TestAnAdminRunsTheFailedItemsOfSourcesAgain(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	a, b, other := source(t, client, "a"), source(t, client, "b"), source(t, client, "c")
	first, second := failEnrichment(t, client, a), failEnrichment(t, client, b)
	elsewhere := failEnrichment(t, client, a)
	exec(t, ctx, `update items set failed_step = 'translation' where id = $1`, elsewhere)
	untouched := failEnrichment(t, client, other)
	admin := asAdmin(client).From("/admin/sources")

	admin.PostJSON("/admin/sources/item-runs", map[string]any{"sources": []int64{a, b}}).
		AssertRedirect("/admin/sources").
		AssertFlash("toast", "Queued 2 failed items to run again.")

	client.AssertDatabaseHas("items", db.Values{"id": first, "state": "extracted", "failed_step": nil})
	client.AssertDatabaseHas("items", db.Values{"id": second, "state": "extracted", "failed_step": nil})
	client.AssertDatabaseHas("items", db.Values{"id": elsewhere, "state": "failed"})
	client.AssertDatabaseHas("items", db.Values{"id": untouched, "state": "failed"})
	client.AssertDatabaseCount("jobs", 2)

	admin.PostJSON("/admin/sources/item-runs", map[string]any{"sources": []int64{a, b}}).
		AssertFlash("toast", "No failed items to run again in these sources.")
	client.AssertDatabaseCount("jobs", 2)
}

func TestSourceBulkActionsNeedAnAdminAndASelection(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	sourceID := source(t, client, "a")
	reader := client.Create(factories.User)
	body := map[string]any{"sources": []int64{sourceID}}

	client.ActingAs(&reader).DeleteJSON("/admin/sources", body).AssertNotFound()
	client.ActingAs(&reader).PostJSON("/admin/sources/item-runs", body).AssertNotFound()
	client.AssertDatabaseHas("sources", db.Values{"id": sourceID})

	admin := asAdmin(client)
	admin.DeleteJSON("/admin/sources", map[string]any{"sources": []int64{}}).AssertStatus(422)
	admin.PostJSON("/admin/sources/item-runs", map[string]any{}).AssertStatus(422)
}
