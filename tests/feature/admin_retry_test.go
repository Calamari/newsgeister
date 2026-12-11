package feature_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queue"

	"app/admin"
	"app/models"
	"app/tests"
)

// These tests need jobs and failed_jobs that other connections see (a
// worker, a slow insert), so they run without the test transaction, on
// the committing database.

func retryClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := tests.NewCommitting(t, laraveltest.Env(map[string]string{"QUEUE_CONNECTION": "database"}))
	exec(t, client.Context(), `truncate jobs, failed_jobs`)

	return client
}

// seedFailedJobs adds n failed jobs of the queue, with payloads shaped as
// the queue writes them.
func seedFailedJobs(t *testing.T, ctx context.Context, queueName string, n int) {
	t.Helper()
	exec(t, ctx, `insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
		select u, 'database', $1, '{"version":1,"id":"' || u || '","job":"jobs.Ping","data":{},"dispatched_at":0}', 'boom', now()
		from (select gen_random_uuid()::text u from generate_series(1, $2)) s`, queueName, n)
}

func countRows(t *testing.T, ctx context.Context, query string) int {
	t.Helper()
	var n int
	if err := db.From(ctx).QueryRowContext(ctx, query).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

// A worker fails every retried job at once, so the jobs come back to
// failed_jobs while "Retry all" runs: each is still retried once per
// press, not again and again until the time budget runs out.
func TestRetryAllRetriesEachFailedJobOnce(t *testing.T) {
	client := retryClient(t)
	ctx := client.Context()
	exec(t, ctx, `create table if not exists test_pushes (n bigint)`)
	exec(t, ctx, `truncate test_pushes`)
	exec(t, ctx, `create or replace function test_count_push() returns trigger language plpgsql as $$
		begin insert into test_pushes values (1); return new; end $$`)
	exec(t, ctx, `drop trigger if exists test_count_push on jobs`)
	exec(t, ctx, `create trigger test_count_push after insert on jobs for each row execute function test_count_push()`)
	t.Cleanup(func() {
		_, _ = db.Exec(context.WithoutCancel(ctx), `drop trigger if exists test_count_push on jobs; drop table if exists test_pushes`)
	})
	seedFailedJobs(t, ctx, "default", 300)

	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			_, _ = db.Exec(ctx, `with moved as (delete from jobs where queue = 'default' returning queue, payload)
				insert into failed_jobs (job_id, connection, queue, payload, error, failed_at)
				select payload::jsonb->>'id', 'database', queue, payload, 'boom again', now() from moved
				on conflict (job_id) do nothing`)
			time.Sleep(2 * time.Millisecond)
		}
	}()
	admin := person(t, client, fmt.Sprintf("retrier_%d", stamp()), func(u *models.User) { u.IsAdmin = true })
	client.ActingAs(&admin).From("/admin/jobs").Post("/admin/jobs/queues/default/retries", nil).
		AssertFlash("toast", "Retried 300 failed jobs of the default queue.")
	close(stop)
	<-done

	if pushes := countRows(t, ctx, `select count(*) from test_pushes`); pushes != 300 {
		t.Errorf("one Retry all pushed %d jobs for 300 failed ones, want each once", pushes)
	}
}

// A request that ends while the retry writes (the admin closes the tab
// during a long Retry all) loses no job: the retry finishes, or doesn't
// start.
func TestARetryLosesNoJobWhenTheRequestEnds(t *testing.T) {
	client := retryClient(t)
	ctx := client.Context()
	jobs := `select (select count(*) from jobs) + (select count(*) from failed_jobs)`

	// The insert is slow (a lock wait, say) and the request ends meanwhile.
	seedFailedJobs(t, ctx, "default", 1)
	var id string
	if err := db.From(ctx).QueryRowContext(ctx, `select job_id from failed_jobs`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	exec(t, ctx, `create or replace function test_slow_insert() returns trigger language plpgsql as $$
		begin perform pg_sleep(0.5); return new; end $$`)
	exec(t, ctx, `create trigger test_slow_insert before insert on jobs for each row execute function test_slow_insert()`)
	t.Cleanup(func() { _, _ = db.Exec(context.WithoutCancel(ctx), `drop trigger if exists test_slow_insert on jobs`) })
	request, cancel := context.WithCancel(ctx)
	time.AfterFunc(200*time.Millisecond, cancel)
	_, retried, err := admin.RetryFailedJob(request, queue.JobID(id))
	exec(t, ctx, `drop trigger test_slow_insert on jobs`)
	if err != nil || !retried {
		t.Errorf("RetryFailedJob = %v, %v; want the retry to finish", retried, err)
	}
	if n := countRows(t, ctx, `select count(*) from jobs`); n != 1 {
		t.Errorf("%d jobs after the retry, want 1", n)
	}
	if n := countRows(t, ctx, jobs); n != 1 {
		t.Errorf("%d rows in jobs and failed_jobs, want 1", n)
	}

	// Retry all of 2,000 jobs, ended at a random moment, ten times.
	for round := range 10 {
		exec(t, ctx, `truncate jobs, failed_jobs`)
		seedFailedJobs(t, ctx, "default", 2000)
		rows, err := db.From(ctx).QueryContext(ctx, `select job_id from failed_jobs order by id`)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, s)
		}
		rows.Close()
		request, cancel := context.WithCancel(ctx)
		time.AfterFunc(time.Duration(50+rand.IntN(300))*time.Millisecond, cancel)
		for _, id := range ids {
			if request.Err() != nil {
				break // as the handler does
			}
			if _, _, err := admin.RetryFailedJob(request, queue.JobID(id)); err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		cancel()
		if n := countRows(t, ctx, jobs); n != 2000 {
			t.Errorf("round %d: %d of 2,000 jobs left in jobs and failed_jobs", round, n)
		}
	}
}
