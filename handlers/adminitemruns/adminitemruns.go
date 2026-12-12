// Package adminitemruns lets an admin run one failed item again from the
// step it failed at: its enrichment, or its fetch and extraction. It uses
// the same function as `scoring:backfill --item`.
package adminitemruns

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/internal/store"
	"app/jobs"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("item")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	item, err := jobs.RunFailedItemAgain(r, id)
	switch {
	case errors.Is(err, ingest.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, store.ErrItemNotFailed):
		inertia.Flash(r, "toast", fmt.Sprintf("Item #%d isn’t failed anymore: nothing to run again.", id))
		return web.Back()
	case errors.Is(err, store.ErrFailedElsewhere):
		inertia.Flash(r, "toast", fmt.Sprintf("Item #%d failed at %s, which can’t be run again here.", id, item.FailedStep))
		return web.Back()
	case err != nil:
		return web.Fail(err)
	}

	slog.InfoContext(r, "An admin ran a failed item again.",
		"admin", models.CurrentUser(r).Handle, "item", id, "step", item.Step, "error", item.Error)
	if item.Step == store.StepEnrichment {
		inertia.Flash(r, "toast", fmt.Sprintf("Queued: item #%d runs its enrichment again.", id))
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Queued: item #%d is fetched and extracted again.", id))
	}

	return web.Back()
}
