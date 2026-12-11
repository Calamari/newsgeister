// Package adminjobretries lets an admin retry one failed job: it goes back
// onto its queue as it was dispatched, with a fresh dispatch time.
package adminjobretries

import (
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/admin"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	id, ok := admin.JobID(r, "job")
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	job, retried, err := admin.RetryFailedJob(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if !retried {
		inertia.Flash(r, "toast", "That job isn’t in the failed jobs anymore.")
		return web.Back()
	}
	slog.InfoContext(r, "An admin retried a failed job.",
		"admin", models.CurrentUser(r).Handle, "job_id", string(job.ID), "job", job.Name(), "queue", job.Queue)
	inertia.Flash(r, "toast", "Retried: the job is back on the "+job.Queue+" queue.")

	return web.Back()
}
