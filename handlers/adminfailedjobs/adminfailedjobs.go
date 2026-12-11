// Package adminfailedjobs lets an admin forget a failed job: its row in
// failed_jobs is deleted and the job doesn't run again.
package adminfailedjobs

import (
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/admin"
	"app/models"
)

func Destroy(r *web.Request) *web.Response {
	id, ok := admin.JobID(r, "job")
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	job, found, err := admin.ForgetFailedJob(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		inertia.Flash(r, "toast", "That job isn’t in the failed jobs anymore.")
		return web.Back()
	}
	slog.InfoContext(r, "An admin forgot a failed job.",
		"admin", models.CurrentUser(r).Handle, "job_id", string(job.ID), "job", job.Name(), "queue", job.Queue)
	inertia.Flash(r, "toast", "Forgotten: the job won’t run again.")

	return web.Back()
}
