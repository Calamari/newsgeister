// Package emailchanges moves an account to a new email address: the person
// proves it is them, a link goes to the new address, and opening it makes
// the change. The current address stays in use until then.
package emailchanges

import (
	"errors"
	"net/http"

	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/legal"
	"app/models"
	"app/social"
)

type Change struct {
	Email           string `json:"email" transform:"lowercase"`
	CurrentPassword string `json:"current_password"`
}

func (f *Change) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)))
}

// Store asks for the change: it needs the current password, or a fresh
// sign-in with the provider for an account without one.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Change]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)

	check := accounts.EmailCheckFor(r, user)
	switch {
	case check.Password:
		if !hash.Check(form.CurrentPassword, user.AuthPassword()) {
			return web.Invalid("current_password", "That isn't your current password.")
		}
	case !check.Confirmed:
		return web.Invalid("email", "Sign in with your provider again first.")
	}

	if err := accounts.RequestEmailChange(r, user, form.Email); err != nil {
		return web.Fail(err)
	}
	if user.PendingEmail != nil {
		inertia.Flash(r, "toast", legal.Pick(r, "We've sent a link to "+*user.PendingEmail+". Your current address stays until you open it.", "Wir haben einen Link an "+*user.PendingEmail+" geschickt. Deine bisherige Adresse bleibt, bis du ihn öffnest."))
	}

	return web.RedirectRoute("settings.show")
}

// Show opens the signed link from the email: the pending address becomes
// the account's email.
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	user, err := model.Find[models.User](r, id)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	changed, err := accounts.ConfirmEmailChange(r, &user, r.PathValue("hash"))
	switch {
	case errors.Is(err, accounts.ErrEmailTaken):
		inertia.Flash(r, "toast", legal.Translate(r, err.Error()))
	case err != nil:
		return web.Fail(err)
	case changed:
		if err := social.ClaimInvites(r, &user); err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "toast", legal.Pick(r, "Your email is now "+user.Email+".", "Deine E-Mail-Adresse ist jetzt "+user.Email+"."))
	default:
		inertia.Flash(r, "toast", legal.Pick(r, "This link is no longer valid. Ask for a new one in Settings.", "Dieser Link gilt nicht mehr. Fordere in den Einstellungen einen neuen an."))
	}

	if models.CurrentUser(r) == nil {
		return web.RedirectRoute("login")
	}

	return web.RedirectRoute("settings.show")
}
