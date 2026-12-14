// Package inviteacceptances accepts an invite as the signed-in person: they
// and the inviter become friends, and the recommendation it came with moves
// to their inbox.
package inviteacceptances

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/legal"
	"app/models"
	"app/services"
	"app/social"
)

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	invite, ok, err := services.From(r).Store.OpenInvite(r, social.TokenHash(r.PathValue("token")))
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		social.Allow(r, false)
		inertia.Flash(r, "toast", legal.Translate(r, social.ErrInviteUsed.Error()))

		return web.RedirectRoute("friends")
	}
	r.Session().Forget(social.InviteKey)
	_, err = social.AcceptInvite(r, invite, user.ID)
	switch {
	case errors.Is(err, social.ErrInviteUsed):
		inertia.Flash(r, "toast", legal.Translate(r, err.Error()))
	case err != nil:
		return web.Fail(err)
	default:
		inertia.Flash(r, "toast", legal.Pick(r, "You are friends now.", "Ihr seid jetzt Freunde."))
	}

	return web.RedirectRoute("friends")
}
