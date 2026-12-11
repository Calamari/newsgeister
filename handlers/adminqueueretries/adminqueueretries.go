// Package adminqueueretries lets an admin retry every failed job of one
// queue, oldest first. A request retries for at most budget; what is left
// then is retried by pressing again (the page says how many remain).
package adminqueueretries

import (
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/admin"
	"app/models"
	"app/services"
)

const (
	// budget is how long one request retries; each retry is a few
	// queries, so this is some thousands of jobs.
	budget = 8 * time.Second
	batch  = 200
)

var queueName = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,100}$`)

func Store(r *web.Request) *web.Response {
	name := r.PathValue("queue")
	if !queueName.MatchString(name) {
		return web.Abort(http.StatusNotFound)
	}
	st := services.From(r).Store
	start := time.Now()
	retried := 0
	var failure error
	more := true
	for more && time.Since(start) < budget {
		ids, err := st.FailedJobIDs(r, name, batch)
		if err != nil {
			return web.Fail(err)
		}
		more = len(ids) == batch
		for _, id := range ids {
			if time.Since(start) >= budget {
				more = true
				break
			}
			_, ok, err := admin.RetryFailedJob(r, queue.JobID(id))
			if err != nil {
				failure = err
				more = false
				break
			}
			if ok {
				retried++
			}
		}
	}
	slog.InfoContext(r, "An admin retried the failed jobs of a queue.",
		"admin", models.CurrentUser(r).Handle, "queue", name, "retried", retried, "error", failure)
	if failure != nil {
		inertia.Flash(r, "toast", fmt.Sprintf("Retried %d of the %s queue’s failed jobs, then one couldn’t be retried: %s",
			retried, name, admin.ErrorLine(failure.Error())))
		return web.Back()
	}

	left, err := st.FailedJobIDs(r, name, 1)
	if err != nil {
		return web.Fail(err)
	}
	switch {
	case retried == 0 && len(left) == 0:
		inertia.Flash(r, "toast", "The "+name+" queue has no failed jobs.")
	case len(left) > 0 && more:
		inertia.Flash(r, "toast", fmt.Sprintf("Retried %d of the %s queue’s failed jobs; some are left. Press “Retry all” again for the rest.", retried, name))
	default:
		inertia.Flash(r, "toast", fmt.Sprintf("Retried %d failed jobs of the %s queue.", retried, name))
	}

	return web.Back()
}
