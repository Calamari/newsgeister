// Package emailverifications asks a new person to verify their email and
// sends the link again.
package emailverifications

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/accounts"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if user.HasVerifiedEmail() {
		return auth.RedirectIntendedRoute("home")
	}

	return inertia.Render("Auth/VerifyEmail", inertia.Props{"email": user.Email})
}

func Store(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if user.HasVerifiedEmail() {
		return auth.RedirectIntendedRoute("home")
	}

	if err := accounts.SendVerificationLink(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "We've sent you a new link.")

	return web.Back()
}
