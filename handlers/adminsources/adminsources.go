// Package adminsources shows the sources and their fetch health to admins.
package adminsources

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/services"
)

const latestItems = 100

// failedPerPage is the length of a page of the source's failed items.
const failedPerPage = 20

// window is how far back the item counts reach.
const window = 7 * 24 * time.Hour

func Index(r *web.Request) *web.Response {
	now := date.Now(r)
	sources, err := services.From(r).Store.SourceSummaries(r, now.Add(-window), now.Add(-24*time.Hour))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Sources/Index", inertia.Props{
		"sources":    sources,
		"windowDays": int(window.Hours() / 24),
		"now":        now,
	})
}

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("source")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	now := date.Now(r)
	st := services.From(r).Store
	source, err := st.SourceSummary(r, id, now.Add(-window), now.Add(-24*time.Hour))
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
	page := r.PageNamed("failed", failedPerPage)
	failed, total, err := st.FailedItems(r, id, page.Size, page.Offset())
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Sources/Show", inertia.Props{
		"source":     source,
		"items":      items,
		"failed":     pagination.New(failed, total, page).WithQueryString(),
		"windowDays": int(window.Hours() / 24),
		"now":        now,
	})
}
