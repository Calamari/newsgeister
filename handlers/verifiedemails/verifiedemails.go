// Package verifiedemails handles the link in the verification email. Opened
// signed out in the browser that signed up, it verifies the email and the
// sign-in page says so; in any other browser it asks to sign in first
// (accounts.VerifyEmailSignedOut).
package verifiedemails

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/accounts"
	"app/models"
	"app/social"
)

func Show(r *web.Request) *web.Response {
	signedIn := models.CurrentUser(r) != nil

	var user *models.User
	var err error
	if signedIn {
		user, err = auth.VerifyEmail[models.User](r)
	} else {
		user, err = accounts.VerifyEmailSignedOut(r)
	}
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		inertia.Flash(r, "toast", "Sign in to confirm your email.")

		return web.Fail(err)
	case errors.Is(err, urls.ErrExpired), errors.Is(err, urls.ErrInvalidSignature),
		errors.Is(err, auth.ErrInvalidVerificationLink):
		inertia.Flash(r, "toast", "That link has expired or is not valid. Ask for a new one below.")

		return web.RedirectRoute("verification.notice")
	case err != nil:
		return web.Fail(err)
	}

	// Invites sent to the address become friend requests and
	// recommendations in the inbox.
	if err := social.ClaimInvites(r, user); err != nil {
		return web.Fail(err)
	}

	if !signedIn {
		inertia.Flash(r, "toast", "Your email is confirmed. You can now sign in with it.")

		return web.RedirectRoute("login")
	}
	inertia.Flash(r, "toast", "Your email is verified. Add a few sources to start your stream.")

	return auth.RedirectIntendedRoute("sources.index")
}
