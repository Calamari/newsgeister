// Package adminexpanderactivations switches an expander's version on. A
// version must have run in a dry run first, so that no script reaches the
// pipeline without an admin having seen what it does.
package adminexpanderactivations

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
)

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	version, err := r.PathInt("version")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	err = services.From(r).Store.ActivateExpanderVersion(r, id, version)
	switch {
	case errors.Is(err, ingest.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, store.ErrVersionNotTried):
		return web.Invalid("version", "Try this version on a page first.")
	case err != nil:
		return web.Fail(err)
	}
	slog.InfoContext(r, "An admin switched an expander version on.", "admin", models.CurrentUser(r).Handle, "expander", id, "version", version)
	inertia.Flash(r, "toast", legal.Pick(r, "Switched on: new digest pages are expanded with this version.", "Eingeschaltet: Neue Digest-Seiten werden mit dieser Version aufgeteilt."))

	return web.Back()
}
