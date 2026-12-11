package admin

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/internal/store"
	"app/queues"
	"app/services"
)

// Queue is one queue's row on the jobs panel and the overview.
type Queue struct {
	store.QueueCounts
	// OldestWaitSeconds is how long the oldest waiting job has been due;
	// 0 when nothing waits.
	OldestWaitSeconds int64 `json:"oldestWaitSeconds"`
	// MaxWaitSeconds is how long it may wait before the overview warns
	// (queues.MaxWait), and Late is whether it did.
	MaxWaitSeconds int64 `json:"maxWaitSeconds"`
	Late           bool  `json:"late"`
}

// Queues counts the jobs of every queue: the worker's queues in its
// order, also when empty, then any other queue that has jobs or failed
// jobs.
func Queues(ctx context.Context, now time.Time) ([]Queue, error) {
	counts, err := services.From(ctx).Store.QueueCounts(ctx, now, queue.Lease)
	if err != nil {
		return nil, err
	}
	for _, name := range queues.Order {
		if !slices.ContainsFunc(counts, func(c store.QueueCounts) bool { return c.Queue == name }) {
			counts = append(counts, store.QueueCounts{Queue: name})
		}
	}
	slices.SortFunc(counts, func(a, b store.QueueCounts) int { return queues.Rank(a.Queue, b.Queue) })

	list := make([]Queue, len(counts))
	for i, c := range counts {
		q := Queue{QueueCounts: c, MaxWaitSeconds: int64(queues.MaxWait(c.Queue).Seconds())}
		if c.OldestWaiting != nil {
			q.OldestWaitSeconds = max(int64(now.Sub(*c.OldestWaiting).Seconds()), 0)
			q.Late = q.OldestWaitSeconds > q.MaxWaitSeconds
		}
		list[i] = q
	}

	return list, nil
}

// ErrNoFailedJobs is returned when the app keeps no failed jobs.
var ErrNoFailedJobs = errors.New("admin: the queue keeps no failed jobs (QUEUE_FAILED_DRIVER)")

// jobsConnection is the queue connection that keeps its jobs in the jobs
// table (QUEUE_CONNECTION=database); failed jobs of other connections
// can't be retried from the admin.
const jobsConnection = "database"

// retryTimeout bounds one retry, which no longer follows the request.
const retryTimeout = 5 * time.Second

// RetryFailedJob puts the failed job back onto its queue with a fresh
// dispatch time and removes it from failed_jobs. retried is false, with
// no error, when there is no such failed job (anymore): another admin
// retried or forgot it first.
//
// It doesn't use the queue's own Retry, which pushes the job and then
// forgets the failed job by its job ID in a second step: a request that
// ends between the two leaves the job in both places, and if a worker ran
// the pushed job and it failed again meanwhile, the forget deletes that
// new failure instead. Here the delete and the insert are one statement
// (store.RetryFailedJob), on a context that the end of the request
// doesn't cancel, so a closed tab can't stop a retry halfway.
func RetryFailedJob(ctx context.Context, id queue.JobID) (job store.RetriedJob, retried bool, err error) {
	if queue.From(ctx).Failed() == nil {
		return job, false, ErrNoFailedJobs
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), retryTimeout)
	defer cancel()

	return services.From(ctx).Store.RetryFailedJob(ctx, string(id), jobsConnection, date.Now(ctx))
}

// ForgetFailedJob deletes the failed job; found is false when it is gone
// already.
func ForgetFailedJob(ctx context.Context, id queue.JobID) (job queue.FailedJob, found bool, err error) {
	failed := queue.From(ctx).Failed()
	if failed == nil {
		return job, false, ErrNoFailedJobs
	}
	job, found, err = failed.Find(ctx, id)
	if err != nil || !found {
		return job, false, err
	}
	found, err = failed.Forget(ctx, id)

	return job, found, err
}

var jobID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// JobID is the failed job's ID in the path parameter name, and false when
// it isn't one (failed_jobs.job_id is a UUID).
func JobID(r *web.Request, name string) (queue.JobID, bool) {
	id := r.PathValue(name)

	return queue.JobID(strings.ToLower(id)), jobID.MatchString(id)
}

// Duration says a number of seconds the short way: 45 s, 12 min, 3 h 5 min,
// 2 d 4 h.
func Duration(seconds int64) string {
	d := time.Duration(seconds) * time.Second
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", seconds)
	case d < time.Hour:
		return fmt.Sprintf("%d min", seconds/60)
	case d < 24*time.Hour:
		if m := seconds / 60 % 60; m > 0 {
			return fmt.Sprintf("%d h %d min", seconds/3600, m)
		}
		return fmt.Sprintf("%d h", seconds/3600)
	default:
		if h := seconds / 3600 % 24; h > 0 {
			return fmt.Sprintf("%d d %d h", seconds/86400, h)
		}
		return fmt.Sprintf("%d d", seconds/86400)
	}
}
