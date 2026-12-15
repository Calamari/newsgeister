// Package adminexpanderruns runs an expander again on the digest pages
// that failed within the raw HTML's retention: after a script was fixed,
// they are expanded from their stored page (fetched again if it was pruned).
package adminexpanderruns

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/expanders"
	"app/internal/ingest"
	"app/internal/store"
	"app/jobs"
	"app/legal"
	"app/models"
	"app/services"
)

// maxRuns is how many failed pages one click runs again.
const maxRuns = 500

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	expander, err := services.From(r).Store.ExpanderSummary(r, id)
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	if expander.ActiveVersionID == nil {
		return web.Invalid("version", "Switch a version on first.")
	}
	pages, err := expanders.Pages(r, expander, true, maxRuns)
	if err != nil {
		return web.Fail(err)
	}
	queued := 0
	for _, page := range pages {
		_, err := jobs.RunFailedItemAgain(r, page.ItemID)
		if errors.Is(err, store.ErrItemNotFailed) || errors.Is(err, store.ErrFailedElsewhere) || errors.Is(err, ingest.ErrNotFound) {
			continue
		}
		if err != nil {
			return web.Fail(err)
		}
		queued++
	}
	slog.InfoContext(r, "An admin ran an expander's failed pages again.", "admin", models.CurrentUser(r).Handle, "expander", id, "pages", queued)
	inertia.Flash(r, "toast", legal.Pick(r,
		pluralPages(queued, "Queued 1 failed page to be expanded again.", "Queued %d failed pages to be expanded again."),
		pluralPages(queued, "1 fehlgeschlagene Seite wird erneut aufgeteilt.", "%d fehlgeschlagene Seiten werden erneut aufgeteilt.")))

	return web.Back()
}

func pluralPages(n int, one, many string) string {
	if n == 1 {
		return one
	}

	return fmt.Sprintf(many, n)
}
