// Package emailverifications asks a new person to verify their email and
// sends the link again. Right after sign-up nobody is signed in yet: the page
// then shows the address from the session, the same whether or not that
// address already had an account.
package emailverifications

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	"app/legal"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	if user := models.CurrentUser(r); user != nil {
		if user.HasVerifiedEmail() {
			return auth.RedirectIntendedRoute("home")
		}

		return inertia.Render("Auth/VerifyEmail", inertia.Props{"email": user.Email})
	}

	signUp, ok := r.Session().Value[accounts.SignUp](accounts.SignUpKey)
	if !ok {
		return web.RedirectRoute("login")
	}

	return inertia.Render("Auth/VerifyEmail", inertia.Props{"email": signUp.Email})
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		signUp, ok := r.Session().Value[accounts.SignUp](accounts.SignUpKey)
		if !ok {
			return web.RedirectRoute("login")
		}
		if signUp.UserID != 0 {
			found, err := model.Find[models.User](r, signUp.UserID)
			if err != nil {
				return web.Fail(err)
			}
			user = &found
		}
	}

	if user != nil && !user.HasVerifiedEmail() {
		if err := accounts.SendVerificationLink(r, user); err != nil {
			return web.Fail(err)
		}
	}
	inertia.Flash(r, "toast", legal.Pick(r, "We've sent you a new link.", "Wir haben dir einen neuen Link geschickt."))

	return web.Back()
}
