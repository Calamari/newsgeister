// Package emailbounces lets a person whose address hard-bounced say it
// works again (Settings, "Your email bounces"). The app then sends to it
// again; if it bounces again, the provider reports it and the notice
// comes back.
package emailbounces

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/bounces"
	"app/models"
)

func Destroy(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if _, err := bounces.Forget(r, user.Email); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "We'll send email to "+user.Email+" again. If it bounces again, this notice comes back.")

	return web.RedirectRoute("settings.show")
}
