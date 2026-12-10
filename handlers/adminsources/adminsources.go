// Package adminsources shows the sources and their fetch health to admins.
package adminsources

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/services"
)

const latestItems = 100

func Index(r *web.Request) *web.Response {
	sources, err := services.From(r).Store.SourceSummaries(r, dayAgo(r))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Sources/Index", inertia.Props{
		"sources": sources,
		"now":     date.Now(r),
	})
}

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("source")
	if err != nil {
		return web.Fail(err)
	}

	st := services.From(r).Store
	source, err := st.SourceSummary(r, id, dayAgo(r))
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	items, err := st.LatestItems(r, id, latestItems)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Sources/Show", inertia.Props{
		"source": source,
		"items":  items,
		"now":    date.Now(r),
	})
}

func dayAgo(r *web.Request) time.Time {
	return date.Now(r).Add(-24 * time.Hour)
}
