// Package socialsignups lets someone who came from a social login choose a
// handle before their account is created.
package socialsignups

import (
	"context"
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/handlers/sociallogin"
	"app/internal/domain"
	"app/legal"
	"app/models"
	"app/social"
)

type ChooseHandle struct {
	Handle string `json:"handle" transform:"lowercase"`
	Terms  bool   `json:"terms"`
}

func (f *ChooseHandle) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Handle, rule.Required, accounts.HandleRule(0)),
		rule.Field(&f.Terms, rule.Accepted.Message(accounts.TermsMessage)),
	)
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

	if open, err := social.MayRegister(r); err != nil {
		return web.Fail(err)
	} else if !open {
		r.Session().Forget(sociallogin.PendingKey)
		message := legal.Pick(r, "Sign-ups are closed right now.", "Registrierungen sind gerade geschlossen.")
		if social.HoldsInvite(r) {
			// The invite that let them in was used meanwhile.
			r.Session().Forget(social.InviteKey)
			message = legal.Translate(r, social.ErrInviteUsed.Error())
		}
		inertia.Flash(r, "toast", message)

		return web.RedirectRoute("login")
	}

	form, err := r.Validate[ChooseHandle]()
	if err != nil {
		return web.Fail(err)
	}

	// The invite link used makes the two friends (and, while sign-up is
	// closed, must still be unused when the account is made); invites sent
	// to the now verified address are delivered as to an account.
	now := date.Now(r)
	user, err := social.SignUp(r, func(ctx context.Context) (*models.User, error) {
		return accounts.Create(ctx, accounts.NewAccount{
			Handle:        form.Handle,
			Email:         pending.Email,
			VerifiedAt:    &now,
			Provider:      &pending.Provider,
			ProviderID:    &pending.ID,
			TermsAccepted: true,
		})
	})
	if errors.Is(err, social.ErrInviteUsed) {
		r.Session().Forget(sociallogin.PendingKey)
		inertia.Flash(r, "toast", legal.Translate(r, err.Error()))
		return web.RedirectRoute("login")
	}
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Forget(sociallogin.PendingKey)
	if err := social.ClaimInvites(r, user); err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, user, true); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", legal.Pick(r, "Welcome, @"+user.Handle+". Add a few sources to start your stream.", "Willkommen, @"+user.Handle+". Füg ein paar Quellen hinzu, damit dein Stream startet."))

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
