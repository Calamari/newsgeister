package feature_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/internal/domain"
	"app/jobs"
	"app/tests"
)

// failEnrichment fails a new item's enrichment as the last retry does.
func failEnrichment(t *testing.T, client *laraveltest.Client, sourceID int64) int64 {
	t.Helper()
	ctx := client.Context()
	id := storyItem(t, ctx, sourceID, "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())
	if err := (jobs.EnrichItem{ItemID: id}).Failed(ctx, errors.New("laya: HTTP 503")); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "failed", "failed_step": "enrichment"})

	return id
}

func TestScoringBackfillRunsANamedFailedEnrichmentAgain(t *testing.T) {
	client := tests.New(t)
	sourceID := source(t, client, "a")
	id := failEnrichment(t, client, sourceID)
	other := failEnrichment(t, client, sourceID)

	client.Command(fmt.Sprintf("scoring:backfill --item=%d", id)).AssertSuccessful().
		AssertErrorOutputContains(fmt.Sprintf("Item %d: queued for enrichment again", id)).
		AssertErrorOutputContains("Queued 1 items again")

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready", "failed_step": nil, "error": nil})
	// Only the item named.
	client.AssertDatabaseHas("items", map[string]any{"id": other, "state": "failed", "failed_step": "enrichment"})
}

func TestScoringBackfillSaysWhyAnItemIsNotRunAgain(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	sourceID := source(t, client, "a")
	failed := failEnrichment(t, client, sourceID)
	ready := storyItem(t, ctx, sourceID, "Ferry line", harbourStory, domain.StateReady, time.Now().UTC())
	elsewhere := failEnrichment(t, client, sourceID)
	exec(t, ctx, `update items set failed_step = 'translation' where id = $1`, elsewhere)

	client.Command(fmt.Sprintf("scoring:backfill --item=%d,999999 --item=%d --item %d --item=%d", failed, ready, elsewhere, failed)).
		AssertFailed().
		AssertErrorOutputContains(fmt.Sprintf("Item %d: queued for enrichment again", failed)).
		AssertErrorOutputContains("Item 999999: not found.").
		AssertErrorOutputContains(fmt.Sprintf("Item %d: not failed (it is ready)", ready)).
		AssertErrorOutputContains(fmt.Sprintf(`Item %d: failed at "translation"`, elsewhere)).
		AssertErrorOutputContains("3 of the items given were not queued")

	// The failed item was named twice and is queued once.
	client.AssertDatabaseCount("jobs", 1)
	client.AssertDatabaseHas("jobs", map[string]any{"queue": "enrich"})
	client.AssertDatabaseHas("items", map[string]any{"id": failed, "state": "extracted"})
	client.AssertDatabaseHas("items", map[string]any{"id": ready, "state": "ready"})
	client.AssertDatabaseHas("items", map[string]any{"id": elsewhere, "state": "failed", "failed_step": "translation"})

	client.Command("scoring:backfill --item=abc").AssertFailed()
	client.Command(fmt.Sprintf("scoring:backfill --item=%d --failed", failed)).AssertFailed()
}

// flakySite serves a feed of one article that answers 403 until open is
// set.
func flakySite(t *testing.T, open *atomic.Bool) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nAllow: /\n")
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Flaky Gazette</title><link>%[1]s</link>
<item><title>Night buses</title><link>%[1]s/articles/buses</link><guid>%[1]s/articles/buses</guid><pubDate>%[2]s</pubDate></item>
</channel></rss>`, server.URL, time.Now().Add(-time.Hour).UTC().Format(time.RFC1123Z))
		case "/articles/buses":
			if !open.Load() {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, article("Night buses", busStory))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	return server
}

// An item whose page answered 403 is fetched again from the start, and
// goes on through extraction and enrichment when the page answers.
func TestAFailedFetchRunsAgain(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	var open atomic.Bool
	site := flakySite(t, &open)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,enrich --stop-when-empty").AssertSuccessful()

	var id int64
	ctx := client.Context()
	if err := db.From(ctx).QueryRowContext(ctx, `select id from items`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "failed", "failed_step": nil, "error": "HTTP 403 Forbidden"})

	open.Store(true)
	client.Command(fmt.Sprintf("scoring:backfill --item=%d", id)).AssertSuccessful().
		AssertErrorOutputContains(fmt.Sprintf("Item %d: queued to be fetched and extracted again", id)).
		AssertErrorOutputContains("HTTP 403 Forbidden")
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "discovered", "error": nil})
	client.AssertDatabaseHas("jobs", map[string]any{"queue": "default"})

	client.Command("queue:work --queue=default,enrich --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready"})
	client.AssertDatabaseHas("item_contents", map[string]any{"item_id": id})
}

// An item that failed after its text was stored (dedup) goes back to
// extracted and keeps the text; one whose page was stored, to fetched.
func TestAFailedItemRunsAgainFromWhatIsStored(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	sourceID := source(t, client, "a")
	withText := storyItem(t, ctx, sourceID, "Ferry line", harbourStory, domain.StateFailed, time.Now().UTC())
	fetched := storyItem(t, ctx, sourceID, "Ferry line", harbourStory, domain.StateFailed, time.Now().UTC())
	exec(t, ctx, `delete from item_contents where item_id = $1`, fetched)
	exec(t, ctx, `update items set fetched_at = now(), error = 'store raw HTML: boom' where id = $1`, fetched)

	for _, id := range []int64{withText, fetched} {
		if _, err := jobs.RunFailedItemAgain(ctx, id); err != nil {
			t.Fatal(err)
		}
	}

	client.AssertDatabaseHas("items", map[string]any{"id": withText, "state": "extracted"})
	client.AssertDatabaseHas("item_contents", map[string]any{"item_id": withText})
	client.AssertDatabaseHas("items", map[string]any{"id": fetched, "state": "fetched", "error": nil})
	client.AssertDatabaseCount("jobs", 2)
}

func TestAnAdminRunsAFailedItemAgain(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	var logs bytes.Buffer
	var mu sync.Mutex
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lockedWriter{&mu, &logs}, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	sourceID := source(t, client, "a")
	id := failEnrichment(t, client, sourceID)
	page := fmt.Sprintf("/admin/sources/%d", sourceID)
	admin := asAdmin(client).From(page)

	// The table shows when the item failed, not when it was discovered.
	exec(t, client.Context(), `update items set created_at = '2026-11-20 07:00:00', updated_at = '2026-12-01 08:30:00' where id = $1`, id)
	failedAt := "2026-12-01T08:30:00Z"
	admin.Get(page).AssertProp("failed.total", 1.0).AssertProp("failed.data.0.id", float64(id)).
		AssertProp("failed.data.0.failedStep", "enrichment").AssertProp("items.0.failedStep", "enrichment").
		AssertProp("failed.data.0.updatedAt", failedAt)

	// The queue's record of the job that failed the item goes with the
	// run; another item's (one whose id starts the same) stays.
	failedJob := func(itemID int64) string {
		jobID := newUUID(t, client.Context())
		exec(t, client.Context(), `insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
			values ($1, 'database', 'enrich', $2, 'queue: items.enrich has run past its RetryFor', now())`,
			jobID, fmt.Sprintf(`{"version":1,"id":"%s","job":"items.enrich","data":{"item_id":%d},"dispatched_at":0}`, jobID, itemID))
		return jobID
	}
	mine, others := failedJob(id), failedJob(id*10+1)

	admin.Post(fmt.Sprintf("/admin/items/%d/runs", id), nil).AssertRedirect(page).
		AssertFlash("toast", fmt.Sprintf("Queued: item #%d runs its enrichment again.", id))
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "extracted", "failed_step": nil})
	client.AssertDatabaseMissing("failed_jobs", map[string]any{"job_id": mine})
	client.AssertDatabaseHas("failed_jobs", map[string]any{"job_id": others})
	client.AssertDatabaseCount("jobs", 1)
	client.AssertDatabaseHas("jobs", map[string]any{"queue": "enrich"})
	mu.Lock()
	logged := logs.String()
	mu.Unlock()
	if !strings.Contains(logged, "An admin ran a failed item again.") || !strings.Contains(logged, fmt.Sprintf("item=%d", id)) ||
		!strings.Contains(logged, "admin=") || !strings.Contains(logged, "step=enrichment") {
		t.Errorf("the run isn't logged with the admin's handle: %s", logged)
	}

	// A second press finds it no longer failed and queues nothing.
	admin.Post(fmt.Sprintf("/admin/items/%d/runs", id), nil).
		AssertFlash("toast", fmt.Sprintf("Item #%d isn’t failed anymore: nothing to run again.", id))
	client.AssertDatabaseCount("jobs", 1)
	admin.Get(page).AssertProp("failed.total", 0.0)

	admin.Post("/admin/items/999999/runs", nil).AssertNotFound()
	admin.Post("/admin/items/abc/runs", nil).AssertNotFound()
}

func TestOnlyAdminsRunItemsAgainAndOnlyFromOurPages(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	id := failEnrichment(t, client, source(t, client, "a"))
	reader := client.Create(factories.User)

	client.Post(fmt.Sprintf("/admin/items/%d/runs", id), nil).AssertRedirect("/login")
	client.ActingAs(&reader).Post(fmt.Sprintf("/admin/items/%d/runs", id), nil).AssertNotFound()
	asAdmin(client).WithHeader("Sec-Fetch-Site", "cross-site").Post(fmt.Sprintf("/admin/items/%d/runs", id), nil).AssertStatus(419)

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "failed"})
	client.AssertDatabaseCount("jobs", 0)
}

func TestRunningItemsAgainIsThrottled(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	admin := asAdmin(client)
	for range 30 {
		admin.Post("/admin/items/999999/runs", nil).AssertNotFound()
	}
	admin.Post("/admin/items/999999/runs", nil).AssertStatus(http.StatusTooManyRequests)
}

func TestTheSourcePageListsFailedItemsAPageAtATime(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sourceID := source(t, client, "a")
	for i := range 25 {
		id := storyItem(t, ctx, sourceID, fmt.Sprintf("Story %d", i), harbourStory, domain.StateFailed, time.Now().UTC())
		exec(t, ctx, `update items set error = 'HTTP 403 Forbidden', updated_at = now() + $2 * interval '1 second' where id = $1`, id, i)
	}
	storyItem(t, ctx, sourceID, "Ready", harbourStory, domain.StateReady, time.Now().UTC())
	admin := asAdmin(client)
	page := fmt.Sprintf("/admin/sources/%d", sourceID)

	admin.Get(page).AssertProp("failed.total", 25.0).AssertProp("failed.last_page", 2.0).
		AssertProp("failed.data.0.title", "Story 24").AssertProp("failed.data.0.failedStep", "").
		AssertProp("failed.data.0.error", "HTTP 403 Forbidden")
	admin.Get(page+"?failed=2").AssertProp("failed.current_page", 2.0).AssertProp("failed.data.4.title", "Story 0")
}

// Retry in /admin/jobs on an item job that failed for good runs its item
// again: the job alone would find the item failed and leave it.
func TestRetryingAFailedItemJobRunsItsItemAgain(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	id := failEnrichment(t, client, source(t, client, "a"))
	jobID := newUUID(t, ctx)
	exec(t, ctx, `insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
		values ($1, 'database', 'enrich', $2, 'queue: items.enrich has run past its RetryFor', now())`,
		jobID, fmt.Sprintf(`{"version":1,"id":"%s","job":"items.enrich","data":{"item_id":%d},"dispatched_at":0}`, jobID, id))

	asAdmin(client).From("/admin/jobs").Post("/admin/jobs/failed/"+jobID+"/retries", nil).
		AssertFlash("toast", "Retried: the job is back on the enrich queue.")
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "extracted", "failed_step": nil})

	client.Command("queue:work --queue=enrich --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready"})
}
