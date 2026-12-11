// Package verifiedemails handles the link in the verification email.
package verifiedemails

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
	"app/social"
)

func Show(r *web.Request) *web.Response {
	user, err := auth.VerifyEmail[models.User](r)
	switch {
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

	inertia.Flash(r, "toast", "Your email is verified. Add a few sources to start your stream.")

	return auth.RedirectIntendedRoute("sources.index")
}
