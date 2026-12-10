// Package registrations signs new people up with a handle, an email and a
// password.
package registrations

import (
	"errors"

	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/models"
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

// Store answers the same whether or not the email already has an account,
// so sign-up can't tell anyone which addresses do: the owner of a taken
// address gets a note instead of a link, and nobody is signed in until they
// open the link and sign in.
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

	signUp := accounts.SignUp{Email: form.Email}
	taken, err := accounts.EmailInUse(r, form.Email)
	if err == nil && !taken {
		var user *models.User
		user, err = accounts.Create(r, accounts.NewAccount{Handle: form.Handle, Email: form.Email, Password: &hashed})
		if err == nil {
			signUp.UserID = user.ID
			err = accounts.SendVerificationLink(r, user)
		}
		taken = errors.Is(err, accounts.ErrEmailTaken)
	}
	if taken {
		err = accounts.NotifyAddressInUse(r, form.Email, "create an account")
	}
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Regenerate()
	r.Session().Put(accounts.SignUpKey, signUp)

	return web.RedirectRoute("verification.notice")
}
