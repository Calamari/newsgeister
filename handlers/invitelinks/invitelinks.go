// Package invitelinks makes and takes back the links a person copies to
// invite someone: single-use, for 30 days, at most 20 open at a time. The
// link is shown once; only its hash is stored.
package invitelinks

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
	"app/social"
)

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	svc := services.From(r)
	if !social.AllowOwn(r, policy.OwnSocial(policy.Relation{Viewer: user.ID, Owner: user.ID})) {
		return web.Abort(http.StatusNotFound)
	}
	var url string
	err := social.Locked(r, user.ID, user.ID, func(ctx context.Context, st *store.Store) error {
		open, err := st.OpenInviteLinks(ctx, user.ID)
		if err != nil {
			return err
		}
		if len(open) >= domain.MaxOpenInviteLinks {
			return errTooMany
		}
		token, hash := social.NewToken()
		if _, err := st.CreateInvite(ctx, hash, user.ID, nil, nil, date.Now(ctx).Add(svc.Social.InviteLifetime)); err != nil {
			return err
		}
		url, err = urls.Route(ctx, "invites.show", "token", token)

		return err
	})
	if errors.Is(err, errTooMany) {
		return web.Invalid("invite", fmt.Sprintf("You have %d open links. Take one back first.", domain.MaxOpenInviteLinks))
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "inviteLink", url)

	return web.Back()
}

var errTooMany = errors.New("too many open invite links")

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("invite")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	user := models.CurrentUser(r)
	if !social.AllowOwn(r, policy.OwnSocial(policy.Relation{Viewer: user.ID, Owner: user.ID})) {
		return web.Abort(http.StatusNotFound)
	}
	revoked, err := services.From(r).Store.RevokeInviteLink(r, user.ID, id)
	if err != nil {
		return web.Fail(err)
	}
	if !revoked {
		return web.Abort(http.StatusNotFound)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Link taken back. It no longer works.", "Link zurückgenommen. Er funktioniert nicht mehr."))

	return web.Back()
}
