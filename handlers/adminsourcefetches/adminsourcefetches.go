// Package adminsourcefetches lets an admin ask for a source to be fetched now.
package adminsourcefetches

import (
	"errors"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/services"
)

// Store makes the source due now; the next fetcher round picks it up.
func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("source")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	err = services.From(r).Store.ScheduleNow(r, id, date.Now(r))
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Queued: the fetcher picks this source up in its next round.")

	return web.RedirectRoute("admin.sources.show", "source", id)
}
