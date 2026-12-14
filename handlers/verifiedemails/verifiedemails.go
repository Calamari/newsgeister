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
	"app/legal"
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
		inertia.Flash(r, "toast", legal.Pick(r, "Sign in to confirm your email.", "Melde dich an, um deine E-Mail-Adresse zu bestätigen."))

		return web.Fail(err)
	case errors.Is(err, urls.ErrExpired), errors.Is(err, urls.ErrInvalidSignature),
		errors.Is(err, auth.ErrInvalidVerificationLink):
		inertia.Flash(r, "toast", legal.Pick(r, "That link has expired or is not valid. Ask for a new one below.", "Dieser Link ist abgelaufen oder ungültig. Fordere unten einen neuen an."))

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
		inertia.Flash(r, "toast", legal.Pick(r, "Your email is confirmed. You can now sign in with it.",
			"Deine E-Mail-Adresse ist bestätigt. Du kannst dich jetzt damit anmelden."))

		return web.RedirectRoute("login")
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Your email is verified. Add a few sources to start your stream.", "Deine E-Mail-Adresse ist bestätigt. Füg ein paar Quellen hinzu, damit dein Stream startet."))

	return auth.RedirectIntendedRoute("sources.index")
}
