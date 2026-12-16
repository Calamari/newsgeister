// Package passwordresets sets a new password from a reset link.
package passwordresets

import (
	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/legal"
	"app/models"
)

type NewPassword struct {
	Token    string `json:"token"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *NewPassword) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Token, rule.Required),
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password),
	)
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("Auth/ResetPassword", inertia.Props{
		"token": r.PathValue("token"),
		"email": r.URL.Query().Get("email"),
	}).
		// The URL carries the reset token and the address: not for search engines.
		WithHeader("X-Robots-Tag", "noindex")
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[NewPassword]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := auth.ResetPassword[models.User](r, form.Email, form.Token, form.Password); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", legal.Pick(r, "Your password has been reset. Sign in with the new one.", "Dein Passwort ist zurückgesetzt. Melde dich mit dem neuen an."))

	return web.RedirectRoute("login")
}
