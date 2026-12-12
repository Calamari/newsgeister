package feature_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/laraveltest"
	"go.laravel.com/schedule"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/tests"
)

// payloadMarker stands for what a job's payload can hold (an encrypted
// address, a person's data): the admin must never show it.
const payloadMarker = "PAYLOADMARKER7731"

// job is a row in the jobs table, for the counts.
type job struct {
	queue, name          string
	attempts             int
	available, reserved  time.Time
	started              time.Time
	createdAgo, dataSize int
}

func insertJob(t *testing.T, ctx context.Context, j job) {
	t.Helper()

	payload := fmt.Sprintf(`{"version":1,"id":"%s","job":"%s","data":{"secret":"%s%s"},"dispatched_at":0}`,
		newUUID(t, ctx), j.name, payloadMarker, strings.Repeat("x", j.dataSize))
	var reserved, started any
	if !j.reserved.IsZero() {
		reserved = j.reserved.UTC()
	}
	if !j.started.IsZero() {
		started = j.started.UTC()
	}
	_, err := db.Exec(ctx, `insert into jobs (queue, payload, attempts, reserved_at, available_at, created_at, started_at)
		values ($1, $2, $3, $4, $5, least($5::timestamp, now()::timestamp), $6)`, j.queue, payload, j.attempts, reserved, j.available.UTC(), started)
	if err != nil {
		t.Fatal(err)
	}
}

func insertFailedJob(t *testing.T, ctx context.Context, queue, name, message string, failedAt time.Time) string {
	t.Helper()

	id := newUUID(t, ctx)
	payload := fmt.Sprintf(`{"version":1,"id":"%s","job":"%s","data":{"secret":"%s"},"dispatched_at":0}`, id, name, payloadMarker)
	_, err := db.Exec(ctx, `insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
		values ($1, 'database', $2, $3, $4, $5)`, id, queue, payload, message, failedAt.UTC())
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func newUUID(t *testing.T, ctx context.Context) string {
	t.Helper()

	var id string
	if err := db.From(ctx).QueryRowContext(ctx, "select gen_random_uuid()::text").Scan(&id); err != nil {
		t.Fatal(err)
	}

	return id
}

func TestTheOverviewAndJobsPanelDoNotExistForReaders(t *testing.T) {
	client := tests.New(t)
	reader := client.Create(factories.User)
	id := insertFailedJob(t, client.Context(), "default", "items.enrich", "boom", time.Now())
	as := client.ActingAs(&reader)

	as.Get("/admin").AssertNotFound()
	as.Get("/admin/jobs").AssertNotFound()
	as.Post("/admin/jobs/failed/"+id+"/retries", nil).AssertNotFound()
	as.Delete("/admin/jobs/failed/" + id).AssertNotFound()
	as.Post("/admin/jobs/queues/default/retries", nil).AssertNotFound()
	client.AssertDatabaseCount("failed_jobs", 1)
	client.AssertDatabaseCount("jobs", 0)

	guest := tests.New(t)
	guest.Get("/admin").AssertRedirect("/login")
	guest.Get("/admin/jobs").AssertRedirect("/login")
}

func TestTheJobsPanelCountsEachQueue(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	now := time.Now()
	// enrich: two due, one whose worker lost its lease (waiting again), one
	// running for 4 minutes of its 5, one due in an hour.
	insertJob(t, ctx, job{queue: "enrich", name: "items.enrich", available: now.Add(-10 * time.Minute)})
	insertJob(t, ctx, job{queue: "enrich", name: "items.enrich", available: now.Add(-time.Minute)})
	insertJob(t, ctx, job{queue: "enrich", name: "items.enrich", attempts: 1, available: now.Add(-20 * time.Minute), reserved: now.Add(-2 * time.Minute)})
	insertJob(t, ctx, job{queue: "enrich", name: "items.enrich", attempts: 2, available: now.Add(-5 * time.Minute),
		reserved: now.Add(-10 * time.Second), started: now.Add(-4 * time.Minute)})
	insertJob(t, ctx, job{queue: "enrich", name: "items.enrich", available: now.Add(time.Hour)})
	insertFailedJob(t, ctx, "enrich", "items.enrich", "boom", now.Add(-time.Hour))
	insertFailedJob(t, ctx, "enrich", "items.enrich", "boom", now.Add(-48*time.Hour))
	insertFailedJob(t, ctx, "odd", "something.else", "boom", now)

	// The worker's queues in its order, then the others.
	asAdmin(client).Get("/admin/jobs").AssertOK().AssertInertia("Admin/Jobs/Index").
		AssertProp("queues.0.queue", "mail").
		AssertProp("queues.0.waiting", 0.0).
		AssertProp("queues.14.queue", "odd").
		AssertProp("queues.14.failed", 1.0).
		AssertProp("queues.10.queue", "enrich").
		AssertProp("queues.10.waiting", 3.0).
		AssertProp("queues.10.running", 1.0).
		AssertProp("queues.10.delayed", 1.0).
		AssertProp("queues.10.failed", 2.0).
		AssertProp("queues.10.failed24h", 1.0).
		AssertProp("running.0.name", "items.enrich").
		AssertProp("running.0.queue", "enrich").
		AssertProp("running.0.attempt", 2.0).
		AssertProp("running.0.timeoutSeconds", 300.0).
		AssertProp("failed.jobs.0.queue", "odd")
}

// A worker writes reserved_at when it takes a job and every 15 seconds
// after. In a B-tree index (as a column, an included column or in a
// predicate) it would make each of those writes a non-HOT update, which
// cost the worker about a seventh of its throughput; a BRIN index doesn't.
func TestNoBTreeIndexOnJobsHoldsReservedAt(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	rows, err := db.From(ctx).QueryContext(ctx, `
		select c.relname from pg_index i
			join pg_class c on c.oid = i.indexrelid
			join pg_am a on a.oid = c.relam
		where i.indrelid = 'jobs'::regclass and a.amname <> 'brin'
			and pg_get_indexdef(i.indexrelid) ~ 'reserved_at'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		t.Errorf("index %s holds jobs.reserved_at: a worker's renewals are no longer HOT updates", name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestTheOldestWaitingJobIsMeasuredFromWhenItBecameDue(t *testing.T) {
	client := tests.New(t)
	now := time.Now()
	insertJob(t, client.Context(), job{queue: "mail", name: "laravel.mail.deliver", available: now.Add(-10 * time.Minute)})

	page := asAdmin(client).Get("/admin/jobs").AssertProp("queues.0.queue", "mail").AssertProp("queues.0.late", true)
	if wait := page.Prop[float64]("queues.0.oldestWaitSeconds"); wait < 599 || wait > 700 {
		t.Fatalf("oldest wait = %v s, want about 600", wait)
	}
	page.AssertProp("queues.0.maxWaitSeconds", 120.0)
}

func TestTheAdminNeverShowsAPayload(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	now := time.Now()
	insertJob(t, ctx, job{queue: "mail", name: "laravel.mail.deliver", available: now})
	insertJob(t, ctx, job{queue: "mail", name: "laravel.mail.deliver", attempts: 1, available: now, reserved: now})
	insertFailedJob(t, ctx, "mail", "laravel.mail.deliver",
		"mail: the server refused jane.doe@example.com for good\n"+payloadMarker+" on the second line", now)
	admin := asAdmin(client)

	for _, path := range []string{"/admin", "/admin/jobs", "/admin/jobs?queue=mail"} {
		admin.Get(path).AssertOK().AssertDontSee(payloadMarker).AssertDontSee("jane.doe@example.com")
	}
	page := admin.Get("/admin/jobs").
		AssertProp("failed.jobs.0.error", "mail: the server refused [address] for good").
		AssertProp("failed.jobs.0.name", "laravel.mail.deliver").
		AssertPropMissing("failed.jobs.0.payload").
		AssertPropMissing("running.0.payload")

	// The partial reload the page makes every 5 seconds.
	admin.WithHeader("X-Inertia-Version", assetVersion(t, page.Body)).WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Partial-Component", "Admin/Jobs/Index").
		WithHeader("X-Inertia-Partial-Data", "now,queues,running,failed,schedule").
		Get("/admin/jobs").
		AssertOK().AssertDontSee(payloadMarker).AssertDontSee("jane.doe@example.com").
		AssertProp("failed.jobs.0.error", "mail: the server refused [address] for good")
}

// assetVersion is the Inertia asset version in a page's HTML, which an
// Inertia request must send.
func assetVersion(t *testing.T, html string) string {
	t.Helper()

	// The page object ends with its version; props (the terms banner) may
	// carry a "version" of their own before it.
	versions := regexp.MustCompile(`"version":"([^"]*)"`).FindAllStringSubmatch(html, -1)
	if versions == nil {
		t.Fatal("the page has no asset version")
	}

	return versions[len(versions)-1][1]
}

// pingFailed dispatches a real job onto the database queue and moves it
// to failed_jobs, as a worker does when it gives up; it returns its ID.
func pingFailed(t *testing.T, client *laraveltest.Client) string {
	t.Helper()

	client.Command("queue:ping").AssertSuccessful()
	var id string
	err := db.From(client.Context()).QueryRowContext(client.Context(), `
		with moved as (delete from jobs returning queue, payload)
		insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
		select (payload::jsonb->>'id')::uuid, 'database', queue, payload, 'queue: it failed', now() from moved
		returning job_id::text`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func TestAnAdminRetriesAFailedJob(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	id := pingFailed(t, client)
	admin := asAdmin(client).From("/admin/jobs")

	admin.Get("/admin/jobs").AssertProp("failed.jobs.0.jobId", id).AssertProp("queues.7.failed", 1.0)
	admin.Post("/admin/jobs/failed/"+id+"/retries", nil).
		AssertRedirect("/admin/jobs").AssertFlash("toast", "Retried: the job is back on the default queue.")
	client.AssertDatabaseCount("failed_jobs", 0)
	client.AssertDatabaseCount("jobs", 1)
	admin.Get("/admin/jobs").AssertProp("queues.7.queue", "default").AssertProp("queues.7.waiting", 1.0).
		AssertProp("queues.7.failed", 0.0).AssertProp("failed.jobs", []any{})

	// A second press finds it gone and pushes nothing.
	admin.Post("/admin/jobs/failed/"+id+"/retries", nil).AssertFlash("toast", "That job isn’t in the failed jobs anymore.")
	client.AssertDatabaseCount("jobs", 1)

	// The retried job runs.
	client.Command("queue:work --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("jobs", 0)
	client.AssertDatabaseCount("failed_jobs", 0)
}

func TestAnAdminForgetsAFailedJob(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	id := pingFailed(t, client)
	admin := asAdmin(client).From("/admin/jobs")

	admin.Delete("/admin/jobs/failed/"+id).AssertRedirect("/admin/jobs").AssertFlash("toast", "Forgotten: the job won’t run again.")
	client.AssertDatabaseCount("failed_jobs", 0)
	client.AssertDatabaseCount("jobs", 0)
	admin.Delete("/admin/jobs/failed/"+id).AssertFlash("toast", "That job isn’t in the failed jobs anymore.")
	admin.Delete("/admin/jobs/failed/not-a-uuid").AssertNotFound()
	admin.Post("/admin/jobs/failed/not-a-uuid/retries", nil).AssertNotFound()
}

func TestAnAdminRetriesEveryFailedJobOfAQueue(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	for range 3 {
		pingFailed(t, client)
	}
	other := insertFailedJob(t, client.Context(), "enrich", "items.enrich", "boom", time.Now())
	admin := asAdmin(client).From("/admin/jobs")

	admin.Post("/admin/jobs/queues/default/retries", nil).AssertFlash("toast", "Retried 3 failed jobs of the default queue.")
	client.AssertDatabaseCount("jobs", 3)
	client.AssertDatabaseHas("failed_jobs", db.Values{"job_id": other})
	client.AssertDatabaseCount("failed_jobs", 1)
	admin.Post("/admin/jobs/queues/default/retries", nil).AssertFlash("toast", "The default queue has no failed jobs.")
	admin.Post("/admin/jobs/queues/"+url.PathEscape("no queue")+"/retries", nil).AssertNotFound()
}

// A retried job leaves the failed jobs; when it fails again it comes back
// under a new, higher id, on the first page: the next page still starts
// where the first ended, and no job shows twice.
func TestFailedJobsPageByIDAcrossARetry(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	start := time.Now().Add(-time.Hour)
	ids := make([]string, 60)
	for i := range ids {
		ids[i] = insertFailedJob(t, ctx, "default", "jobs.Ping", "boom", start.Add(time.Duration(i)*time.Second))
	}
	admin := asAdmin(client).From("/admin/jobs")
	first := admin.Get("/admin/jobs")
	first.AssertProp("failed.jobs.0.jobId", ids[59]).AssertProp("failed.jobs.49.jobId", ids[10])
	next := first.Prop[float64]("failed.next")

	// The oldest, on the second page, is retried and fails again.
	admin.Post("/admin/jobs/failed/"+ids[0]+"/retries", nil).AssertFlash("toast", "Retried: the job is back on the default queue.")
	_, err := db.Exec(ctx, `with moved as (delete from jobs returning queue, payload)
		insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
		select (payload::jsonb->>'id')::uuid, 'database', queue, payload, 'boom again', now() from moved`)
	if err != nil {
		t.Fatal(err)
	}

	admin.Get("/admin/jobs").AssertProp("failed.jobs.0.jobId", ids[0]).AssertProp("failed.jobs.1.jobId", ids[59])
	second := admin.Get(fmt.Sprintf("/admin/jobs?before=%d", int64(next)))
	second.AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("failed.jobs", 9).Equals("failed.jobs.0.jobId", ids[9]).Equals("failed.jobs.8.jobId", ids[1]).Equals("failed.next", 0.0).Etc()
	})
}

func TestTheSchedulerRecordsEachTasksLastRun(t *testing.T) {
	client := tests.New(t)
	// At 10:01 only the every-minute task is due.
	client.TravelTo(time.Date(2026, 12, 11, 10, 1, 0, 0, time.UTC))

	client.Command("schedule:run").AssertSuccessful()
	client.AssertDatabaseHas("schedule_runs", db.Values{"task": "digest:queue-due", "expression": "* * * * *", "succeeded": true})
	client.AssertDatabaseCount("schedule_runs", 1)

	// A failure keeps its first line, without addresses, and its time
	// stays after the next success.
	ctx := client.Context()
	failed := schedule.Result{Task: schedule.TaskInfo{Name: "inspire", Expression: "0 * * * *"}, Duration: 1500 * time.Millisecond,
		Err: errors.New("mail to jane.doe@example.com failed\nsecond line")}
	if err := event.Dispatch(ctx, schedule.TaskFinished{Result: failed}); err != nil {
		t.Fatal(err)
	}
	admin := asAdmin(client)
	admin.Get("/admin/jobs").
		AssertProp("schedule.0.name", "inspire").
		AssertProp("schedule.0.expression", "0 * * * *").
		AssertProp("schedule.0.lastRun.succeeded", false).
		AssertProp("schedule.0.lastRun.durationMs", 1500.0).
		AssertProp("schedule.0.lastRun.error", "mail to [address] failed").
		AssertProp("schedule.11.name", "digest:queue-due").
		AssertProp("schedule.11.lastRun.succeeded", true).
		AssertPropMissing("schedule.1.lastRun.task")

	client.Travel(time.Hour)
	succeeded := schedule.Result{Task: failed.Task, Duration: time.Second}
	if err := event.Dispatch(ctx, schedule.TaskFinished{Result: succeeded}); err != nil {
		t.Fatal(err)
	}
	admin.Get("/admin/jobs").
		AssertProp("schedule.0.lastRun.succeeded", true).
		AssertProp("schedule.0.lastRun.error", "").
		AssertProp("schedule.0.lastRun.lastFailedAt", "2026-12-11T10:01:00Z")
}

func TestOverviewWarningsComeAndGoWithTheirCondition(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	admin := asAdmin(client)
	noWarnings := func() {
		t.Helper()
		admin.Get("/admin").AssertOK().AssertInertia("Admin/Overview").AssertProp("warnings", []any{})
	}
	warns := func(key, text string) {
		t.Helper()
		admin.Get("/admin").AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("warnings", 1).Equals("warnings.0.key", key).Equals("warnings.0.text", text).Etc()
		})
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	noWarnings()

	// A queue whose oldest job waits too long.
	insertJob(t, ctx, job{queue: "mail", name: "laravel.mail.deliver", available: now.Add(-5 * time.Minute)})
	warns("queue-mail", "The mail queue’s oldest job has waited 5 min (more than 2 min).")
	exec("delete from jobs")
	noWarnings()

	// Failed jobs in the last day; an older one doesn't count.
	insertFailedJob(t, ctx, "default", "items.enrich", "boom", now.Add(-25*time.Hour))
	noWarnings()
	insertFailedJob(t, ctx, "default", "items.enrich", "boom", now.Add(-time.Hour))
	warns("failed-jobs", "1 job failed in the last 24 hours.")
	admin.Get("/admin").AssertProp("warnings.0.href", "/admin/jobs").AssertProp("warnings.0.label", "Open the jobs")
	exec("delete from failed_jobs")
	noWarnings()

	// A failing source.
	source := addSource(t, client, "https://news.example/feed.xml")
	exec("update sources set health = 'failing' where id = $1", source)
	warns("sources", "1 source is failing.")
	exec("update sources set health = 'ok' where id = $1", source)
	noWarnings()

	// An open report.
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	befriend(t, client, mara, jonas)
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: readableStory(t, client, mara, "Reported"), Note: "Spam"})
	client.ActingAs(&jonas).PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "spam"}).AssertNoContent()
	warns("reports", "1 report is open.")
	exec("update reports set status = 'dismissed'")
	noWarnings()

	// A refund Mollie refused, then a duplicate subscription.
	exec(`insert into billing_duplicates (user_id, provider, provider_customer_id, kind, provider_object_id, kept_object_id,
		refund_error, created_at, updated_at) values ($1, 'mollie', 'cst_1', 'payment', 'tr_1', 'tr_0', 'refused', $2, $2)`,
		mara.ID, now.Add(-30*24*time.Hour).UTC())
	warns("refunds", "1 refund of a duplicate payment failed at Mollie; the hourly check tries again.")
	exec("update billing_duplicates set refund_error = null")
	noWarnings()
	exec(`insert into billing_duplicates (user_id, provider, provider_customer_id, kind, provider_object_id, kept_object_id,
		created_at, updated_at) values ($1, 'mollie', 'cst_1', 'subscription', 'sub_2', 'sub_1', $2, $2)`, mara.ID, now.UTC())
	warns("duplicates", "1 duplicate subscription flagged in the last 7 days.")
	exec("update billing_duplicates set created_at = $1", now.Add(-8*24*time.Hour).UTC())
	noWarnings()

	// A digest that failed in the last 24 hours; one before doesn't count.
	exec(`insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		values ($1, $2::date, $2, 'failed', $2, $2)`, mara.ID, now.Add(-25*time.Hour).UTC())
	noWarnings()
	exec("update digest_sends set updated_at = $1", now.Add(-23*time.Hour).UTC())
	warns("digests", "1 digest failed to send in the last 24 hours. The reasons are in digest_sends.error and the logs.")
	exec("update digest_sends set status = 'sent'")
	noWarnings()
}

// The cost tile sums 30 days of model calls; the sum is kept a minute.
func TestTheCostTileIsAMinuteLateAtMost(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC))
	call := func(at time.Time, cost float64) {
		t.Helper()
		_, err := db.Exec(client.Context(), `insert into ai_calls (task, model, provider, input_tokens, output_tokens, cost, latency_ms, at)
			values ('score', 'm', 'anthropic', 1, 1, $1, 1, $2)`, cost, at.UTC())
		if err != nil {
			t.Fatal(err)
		}
	}
	call(time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), 1.5)
	call(time.Date(2026, 11, 11, 23, 59, 0, 0, time.UTC), 100) // before the window
	admin := asAdmin(client)
	admin.Get("/admin").AssertProp("counts.cost", 1.5)

	call(time.Date(2026, 12, 11, 9, 59, 0, 0, time.UTC), 0.25)
	admin.Get("/admin").AssertProp("counts.cost", 1.5)
	client.TravelTo(time.Date(2026, 12, 11, 10, 1, 1, 0, time.UTC))
	admin.Get("/admin").AssertProp("counts.cost", 1.75)
}

func TestTheOverviewHasATilePerAdminPage(t *testing.T) {
	client := tests.New(t)
	addSource(t, client, "https://news.example/feed.xml")

	asAdmin(client).Get("/admin").AssertOK().AssertInertia("Admin/Overview").
		AssertProp("counts.sources", 1.0).
		AssertProp("counts.people", 1.0).
		AssertProp("jobs.failed24h", 0.0)
}
