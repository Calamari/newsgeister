// Package adminjobretries lets an admin retry one failed job: it goes back
// onto its queue as it was dispatched, with a fresh dispatch time.
package adminjobretries

import (
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/admin"
	"app/legal"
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
		inertia.Flash(r, "toast", legal.Pick(r, "That job isn’t in the failed jobs anymore.", "Dieser Job ist nicht mehr unter den fehlgeschlagenen Jobs."))
		return web.Back()
	}
	slog.InfoContext(r, "An admin retried a failed job.",
		"admin", models.CurrentUser(r).Handle, "job_id", job.JobID, "job", job.Name, "queue", job.Queue)
	inertia.Flash(r, "toast", legal.Pick(r, "Retried: the job is back on the "+job.Queue+" queue.", "Wiederholt: Der Job ist zurück in der Warteschlange "+job.Queue+"."))

	return web.Back()
}
