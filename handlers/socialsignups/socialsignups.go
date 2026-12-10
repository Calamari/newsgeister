// Package socialsignups lets someone who came from a social login choose a
// handle before their account is created.
package socialsignups

import (
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/handlers/sociallogin"
	"app/internal/domain"
	"app/services"
)

type ChooseHandle struct {
	Handle string `json:"handle" transform:"lowercase"`
}

func (f *ChooseHandle) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Handle, rule.Required, accounts.HandleRule(0)))
}

func Create(r *web.Request) *web.Response {
	pending, ok := r.Session().Value[sociallogin.Pending](sociallogin.PendingKey)
	if !ok {
		return web.RedirectRoute("register")
	}

	suggestion := domain.NormalizeHandle(pending.Nickname)
	if domain.CheckHandle(suggestion) != nil {
		suggestion = ""
	}

	return inertia.Render("Auth/ChooseHandle", inertia.Props{
		"provider":   providerName(pending),
		"suggestion": suggestion,
	})
}

func Store(r *web.Request) *web.Response {
	pending, ok := r.Session().Value[sociallogin.Pending](sociallogin.PendingKey)
	if !ok {
		return web.RedirectRoute("register")
	}

	if !services.From(r).Accounts.RegistrationOpen {
		r.Session().Forget(sociallogin.PendingKey)
		inertia.Flash(r, "toast", "Sign-ups are closed right now.")

		return web.RedirectRoute("login")
	}

	form, err := r.Validate[ChooseHandle]()
	if err != nil {
		return web.Fail(err)
	}

	now := date.Now(r)
	user, err := accounts.Create(r, accounts.NewAccount{
		Handle:     form.Handle,
		Email:      pending.Email,
		VerifiedAt: &now,
		Provider:   &pending.Provider,
		ProviderID: &pending.ID,
	})
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Forget(sociallogin.PendingKey)
	if err := auth.Login(r, user, true); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Welcome, @"+user.Handle+". Add a few sources to start your stream.")

	return web.RedirectRoute("sources.index")
}

func providerName(p sociallogin.Pending) string {
	switch p.Provider {
	case "github":
		return "GitHub"
	case "microsoft":
		return "Microsoft"
	}

	return "Google"
}
