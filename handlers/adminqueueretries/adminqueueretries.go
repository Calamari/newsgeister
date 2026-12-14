// Package adminqueueretries lets an admin retry every failed job of one
// queue, oldest first: those that were failed when the admin pressed, each
// once. A request retries for at most budget; what is left then is
// retried by pressing again (the page says so).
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
	"app/legal"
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
	// Only the failed jobs there are now: a retried job that fails again
	// while this runs comes back under a higher id, for the next press.
	upTo, err := st.LastFailedJob(r, name)
	if err != nil {
		return web.Fail(err)
	}
	start := time.Now()
	retried := 0
	var failure error
	var after int64
	more := upTo > 0
	for more && failure == nil {
		refs, err := st.FailedJobsBetween(r, name, after, upTo, batch)
		if err != nil {
			failure = err
			break
		}
		more = len(refs) == batch
		for _, ref := range refs {
			// The admin left (or the budget ran out): stop before the
			// next retry; each retry is whole or not done at all.
			if r.Err() != nil || time.Since(start) >= budget {
				more, failure = true, r.Err()
				break
			}
			_, ok, err := admin.RetryFailedJob(r, queue.JobID(ref.JobID))
			if err != nil {
				failure = err
				break
			}
			after = ref.ID
			if ok {
				retried++
			}
		}
		if failure != nil || (more && time.Since(start) >= budget) {
			break
		}
	}
	slog.InfoContext(r, "An admin retried the failed jobs of a queue.",
		"admin", models.CurrentUser(r).Handle, "queue", name, "retried", retried, "error", failure)
	if failure != nil {
		if r.Err() != nil {
			return web.Fail(failure)
		}
		line := admin.ErrorLine(failure.Error())
		inertia.Flash(r, "toast", legal.Pick(r,
			fmt.Sprintf("Retried %d of the %s queue’s failed jobs, then one couldn’t be retried: %s", retried, name, line),
			fmt.Sprintf("%d fehlgeschlagene Jobs der Warteschlange %s wiederholt, dann ließ sich einer nicht wiederholen: %s", retried, name, line)))
		return web.Back()
	}

	left, err := st.FailedJobsBetween(r, name, after, upTo, 1)
	if err != nil {
		return web.Fail(err)
	}
	switch {
	case retried == 0 && len(left) == 0:
		inertia.Flash(r, "toast", legal.Pick(r, "The "+name+" queue has no failed jobs.", "Die Warteschlange "+name+" hat keine fehlgeschlagenen Jobs."))
	case len(left) > 0:
		inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Retried %d of the %s queue’s failed jobs; some are left. Press “Retry all” again for the rest.", retried, name), fmt.Sprintf("%d fehlgeschlagene Jobs der Warteschlange %s wiederholt; es sind noch welche übrig. Drück für den Rest noch einmal „Alle wiederholen“.", retried, name)))
	default:
		inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Retried %d failed jobs of the %s queue.", retried, name), fmt.Sprintf("%d fehlgeschlagene Jobs der Warteschlange %s wiederholt.", retried, name)))
	}

	return web.Back()
}
