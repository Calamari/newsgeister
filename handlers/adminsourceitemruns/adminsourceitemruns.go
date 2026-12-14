// Package adminsourceitemruns lets an admin run the failed items of the
// sources ticked in the list again, each from the step it failed at, as
// adminitemruns does for one item. A request runs items for at most
// budget; what is left then is run by pressing again (the toast says so).
package adminsourceitemruns

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/adminsources"
	"app/internal/ingest"
	"app/internal/store"
	"app/jobs"
	"app/legal"
	"app/models"
	"app/services"
)

const (
	// budget is how long one request runs items again; each is a short
	// transaction, so this is some hundreds of items.
	budget = 8 * time.Second
	limit  = 1000
)

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[adminsources.Selection]()
	if err != nil {
		return web.Fail(err)
	}
	ids, err := services.From(r).Store.FailedItemIDs(r, form.Sources, limit+1)
	if err != nil {
		return web.Fail(err)
	}
	left := len(ids) > limit
	ids = ids[:min(len(ids), limit)]

	start := time.Now()
	queued := 0
	for _, id := range ids {
		if r.Err() != nil || time.Since(start) >= budget {
			left = true
			break
		}
		_, err := jobs.RunFailedItemAgain(r, id)
		// Another admin (or the backfill) ran it again, or it was deleted,
		// in the meantime.
		if errors.Is(err, store.ErrItemNotFailed) || errors.Is(err, store.ErrFailedElsewhere) ||
			errors.Is(err, ingest.ErrNotFound) {
			continue
		}
		if err != nil {
			return web.Fail(err)
		}
		queued++
	}

	slog.InfoContext(r, "An admin ran the failed items of sources again.",
		"admin", models.CurrentUser(r).Handle, "sources", form.Sources, "items", queued)
	switch {
	case queued == 0 && !left:
		inertia.Flash(r, "toast", legal.Pick(r, "No failed items to run again in these sources.", "In diesen Quellen gibt es keine fehlgeschlagenen Einträge zum erneuten Ausführen."))
	case left:
		inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Queued %d failed items to run again. More are left: press Retry again.", queued), fmt.Sprintf("%d fehlgeschlagene Einträge laufen erneut. Es sind noch mehr übrig: Drück noch einmal auf Wiederholen.", queued)))
	case queued == 1:
		inertia.Flash(r, "toast", legal.Pick(r, "Queued 1 failed item to run again.", "1 fehlgeschlagener Eintrag läuft erneut."))
	default:
		inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Queued %d failed items to run again.", queued), fmt.Sprintf("%d fehlgeschlagene Einträge laufen erneut.", queued)))
	}

	return web.Back()
}
