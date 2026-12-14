// Package exports takes "Download my data" from Settings and serves the
// ZIP from the link in the email: signed, valid for domain.RetainExports,
// and only for the person it belongs to, signed in.
package exports

import (
	"errors"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/legal"
	"app/models"
	"app/privacy"
	"app/services"
)

// Store queues an export, at most one in domain.ExportEvery.
func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	next, err := privacy.RequestExport(r, user, legal.Lang(r))
	if errors.Is(err, privacy.ErrTooSoon) {
		return web.Invalid("export", "You can ask for your data once a day. Try again after "+
			next.UTC().Format("2006-01-02 15:04")+" UTC.")
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "We're putting your data together. You'll get an email with the link in a few minutes.", "Wir stellen deine Daten zusammen. In ein paar Minuten bekommst du eine E-Mail mit dem Link."))

	return web.RedirectRoute("settings.show")
}

// Show downloads an export: the link's signature is checked by the route,
// the person and the expiry here. Anything else is a 404, whoever asks.
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("export")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	svc := services.From(r)
	export, ok, err := svc.Store.Export(r, id)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	if !ok || export.UserID != user.ID || export.Path == "" || export.ExpiresAt == nil ||
		!date.Now(r).Before(*export.ExpiresAt) {
		return web.Abort(http.StatusNotFound)
	}

	return web.DiskDownload(storage.From(r).Disk(svc.Exports.Disk), export.Path,
		"newsgeister-data-"+export.CreatedAt.Format("2006-01-02")+".zip")
}
