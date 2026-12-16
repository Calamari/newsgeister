// Package registrations signs new people up with a handle, an email and a
// password.
package registrations

import (
	"context"
	"errors"

	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/legal"
	"app/models"
	"app/social"
)

type SignUp struct {
	Handle   string `json:"handle" transform:"lowercase"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Terms    bool   `json:"terms"`
}

func (f *SignUp) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Handle, rule.Required, accounts.HandleRule(0)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, accounts.PasswordRule),
		rule.Field(&f.Terms, rule.Accepted.Message(accounts.TermsMessage)),
	)
}

func Create(r *web.Request) *web.Response {
	open, err := social.MayRegister(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Auth/Register", inertia.Props{
		"open":            open,
		"socialProviders": accounts.SocialProviders(r),
	})
}

// Store answers the same whether or not the email already has an account,
// so sign-up can't tell anyone which addresses do: the owner of a taken
// address gets a note instead of a link, and nobody is signed in until they
// open the link and sign in.
func Store(r *web.Request) *web.Response {
	// Closed sign-up stays open to people with an invite
	// (INVITES_OPEN_REGISTRATION).
	if open, err := social.MayRegister(r); err != nil {
		return web.Fail(err)
	} else if !open {
		// An invite link that let them in before was used meanwhile.
		if social.HoldsInvite(r) {
			r.Session().Forget(social.InviteKey)
			inertia.Flash(r, "toast", legal.Translate(r, social.ErrInviteUsed.Error()))
		}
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
		// Signing up through an invite link makes the two friends at
		// once; while sign-up is closed, the link must still be unused
		// when the account is made.
		var user *models.User
		user, err = social.SignUp(r, func(ctx context.Context) (*models.User, error) {
			return accounts.Create(ctx, accounts.NewAccount{Handle: form.Handle, Email: form.Email, Password: &hashed, TermsAccepted: true})
		})
		if errors.Is(err, social.ErrInviteUsed) {
			inertia.Flash(r, "toast", legal.Translate(r, err.Error()))
			return web.Redirect("/register")
		}
		if err == nil {
			signUp.UserID = user.ID
			err = accounts.SendVerificationLink(r, user)
		}
		taken = errors.Is(err, accounts.ErrEmailTaken)
	}
	if taken {
		err = accounts.NotifyAddressInUse(r, form.Email, accounts.AttemptSignUp)
	}
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Regenerate()
	r.Session().Put(accounts.SignUpKey, signUp)

	return web.RedirectRoute("verification.notice")
}
