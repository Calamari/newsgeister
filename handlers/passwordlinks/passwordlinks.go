// Package passwordlinks sends password reset links.
package passwordlinks

import (
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/legal"
)

type ForgotPassword struct {
	Email string `json:"email" transform:"lowercase"`
}

func (f *ForgotPassword) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Email, rule.Required, rule.Email))
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("Auth/ForgotPassword")
}

// Store answers the same whether or not the email has an account.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[ForgotPassword]()
	if err != nil {
		return web.Fail(err)
	}

	if err := accounts.SendResetLink(r, form.Email); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", legal.Pick(r, "If that email has an account, we've sent it a link to reset the password.", "Wenn zu dieser E-Mail-Adresse ein Konto gehört, haben wir ihr einen Link zum Zurücksetzen des Passworts geschickt."))

	return web.Back()
}
