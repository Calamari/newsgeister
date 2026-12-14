// Package sociallogin signs people in with Google, GitHub or Microsoft.
// A returning person is found by provider and ID, an existing account is
// linked by a verified email, and a new person picks a handle first.
package sociallogin

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	"app/legal"
	"app/models"
	appsocial "app/social"
)

// PendingKey is the session key that holds a provider profile while its
// owner chooses a handle.
const PendingKey = "social_signup"

// Pending is what a new person brought from the provider.
type Pending struct {
	Provider social.Provider `json:"provider"`
	ID       string          `json:"id"`
	Email    string          `json:"email"`
	Nickname string          `json:"nickname"`
}

func Redirect(r *web.Request) *web.Response {
	return social.Redirect(r, social.Provider(r.PathValue("provider")))
}

func Callback(r *web.Request) *web.Response {
	profile, err := social.User(r, social.Provider(r.PathValue("provider")))
	if errors.Is(err, social.ErrDenied) {
		return web.RedirectRoute("login")
	}
	if err != nil {
		return web.Fail(err)
	}
	if current := models.CurrentUser(r); current != nil {
		return confirm(r, current, profile)
	}

	user, err := findUser(r, profile)
	if err != nil {
		return web.Fail(err)
	}
	if user != nil {
		if err := auth.Login(r, user, true); err != nil {
			return web.Fail(err)
		}
		if res := appsocial.AfterSignIn(r); res != nil {
			return res
		}

		return auth.RedirectIntendedRoute("home")
	}

	email := profile.VerifiedEmail()
	if email == "" {
		inertia.Flash(r, "toast", legal.Pick(r, "We couldn't confirm your email address with that provider. Sign up with an email instead.", "Wir konnten deine E-Mail-Adresse bei diesem Anbieter nicht bestätigen. Registrier dich stattdessen mit einer E-Mail-Adresse."))

		return web.RedirectRoute("login")
	}
	if open, err := appsocial.MayRegister(r); err != nil {
		return web.Fail(err)
	} else if !open {
		inertia.Flash(r, "toast", legal.Pick(r, "Sign-ups are closed right now.", "Registrierungen sind gerade geschlossen."))

		return web.RedirectRoute("login")
	}

	r.Session().Put(PendingKey, Pending{Provider: profile.Provider, ID: profile.ID, Email: strings.ToLower(email), Nickname: profile.Nickname})

	return web.RedirectRoute("social-signup.create")
}

// confirm records that a signed-in person without a password signed in with
// their provider again (socialconfirmations.Create), when the profile is the
// one their account is linked to.
func confirm(r *web.Request, user *models.User, profile *social.Profile) *web.Response {
	_, confirming := r.Session().Pull[bool](accounts.SocialConfirmingKey)
	if confirming && user.Provider != nil && *user.Provider == profile.Provider &&
		user.ProviderID != nil && *user.ProviderID == profile.ID {
		r.Session().Put(accounts.SocialConfirmedKey, date.Now(r))
		inertia.Flash(r, "toast", legal.Pick(r, "Confirmed. You can change your email now.", "Bestätigt. Du kannst deine E-Mail-Adresse jetzt ändern."))
	} else if confirming {
		inertia.Flash(r, "toast", legal.Pick(r, "That wasn't the account you signed up with.", "Das war nicht das Konto, mit dem du dich registriert hast."))
	}

	return web.RedirectRoute("settings.show")
}

// findUser returns the account linked to the profile, or the account with the
// profile's verified email, linked from now on. It returns nil for a new
// person.
func findUser(ctx context.Context, profile *social.Profile) (*models.User, error) {
	linked, err := model.Query[models.User]().
		Where("provider", "=", profile.Provider).
		Where("provider_id", "=", profile.ID).
		First(ctx)
	if err == nil {
		return &linked, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	// Our emails are stored in lowercase; providers keep the case people typed.
	email := strings.ToLower(profile.VerifiedEmail())
	if email == "" {
		return nil, nil
	}

	user, err := model.Query[models.User]().Where("email", "=", email).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	// An unverified account may have been opened by someone else with this
	// address, so its password must not survive the link.
	if user.EmailVerifiedAt == nil {
		if err := model.Update(ctx, &user, db.Values{"password": nil, "email_verified_at": date.Now(ctx)}); err != nil {
			return nil, err
		}
	}
	if user.Provider == nil {
		if err := model.Update(ctx, &user, db.Values{"provider": profile.Provider, "provider_id": profile.ID}); err != nil {
			return nil, err
		}
	}

	return &user, nil
}
