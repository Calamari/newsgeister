// Package adminbounces lets an admin clear the hard bounce of a person's
// address (/admin/people, "Clear bounce"): the person said it works again,
// by some other way. Mail goes to it again, a digest the bounce turned off
// comes back on, and the admin's handle is logged.
package adminbounces

import (
	"log/slog"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/bounces"
	"app/legal"
	"app/models"
)

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	user, err := model.Find[models.User](r, id)
	if db.IsNotFound(err) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	forgot, err := bounces.Forget(r, user.Email)
	if err != nil {
		return web.Fail(err)
	}
	if !forgot {
		inertia.Flash(r, "toast", legal.Pick(r, "@"+user.Handle+"’s address has no hard bounce.", "Die Adresse von @"+user.Handle+" hat keinen Hard Bounce."))
		return web.Back()
	}
	slog.InfoContext(r, "An admin cleared an address's hard bounce.",
		"admin", models.CurrentUser(r).Handle, "handle", user.Handle)
	inertia.Flash(r, "toast", legal.Pick(r, "Email goes to @"+user.Handle+"’s address again.", "E-Mails gehen wieder an die Adresse von @"+user.Handle+"."))

	return web.Back()
}
