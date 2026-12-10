// Package registrations signs new people up with a handle, an email and a
// password.
package registrations

import (
	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/services"
)

type SignUp struct {
	Handle   string `json:"handle" transform:"lowercase"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *SignUp) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Handle, rule.Required, accounts.HandleRule(0)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password),
	)
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("Auth/Register", inertia.Props{
		"open":            services.From(r).Accounts.RegistrationOpen,
		"socialProviders": accounts.SocialProviders(r),
	})
}

func Store(r *web.Request) *web.Response {
	if !services.From(r).Accounts.RegistrationOpen {
		return web.Redirect("/register")
	}

	form, err := r.Validate[SignUp]()
	if err != nil {
		return web.Fail(err)
	}

	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	user, err := accounts.Create(r, accounts.NewAccount{Handle: form.Handle, Email: form.Email, Password: &hashed})
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}

	if err := accounts.SendVerificationLink(r, user); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("verification.notice")
}
