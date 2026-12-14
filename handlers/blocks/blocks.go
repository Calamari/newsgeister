// Package blocks blocks and unblocks people. A block ends the friendship and
// any request, and hides the two from each other; the blocked person is not
// told.
package blocks

import (
	"context"
	"net/http"
	"net/url"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/social"
)

type Block struct {
	Handle string `json:"handle"`
}

func (f *Block) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Handle, rule.Required, rule.Max(40)))
}

func Store(r *web.Request) *web.Response {
	form, err := social.Input[Block](r)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	rel, ok, err := social.Target(r, user.ID, form.Handle)
	if err != nil {
		return web.Fail(err)
	}
	// Anyone may block anyone but themselves; a person who blocked you can
	// be blocked back, without learning they did.
	if !social.Allow(r, ok && !rel.Self()) {
		return web.Invalid("handle", social.ErrNoSuchHandle.Error())
	}
	err = social.Locked(r, user.ID, rel.Owner, func(ctx context.Context, st *store.Store) error {
		return st.Block(ctx, user.ID, rel.Owner)
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Blocked. You won't see each other on NewsGeister; unblock in Settings.", "Blockiert. Ihr seht euch auf NewsGeister nicht mehr; aufheben kannst du das in den Einstellungen."))
	// Their page is gone for you now: blocking from it lands on Friends.
	if referer, err := url.Parse(r.Referer()); err == nil && referer.Path == "/@"+domain.NormalizeHandle(form.Handle)+"/recommends" {
		return web.RedirectRoute("friends")
	}

	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	rel, ok, err := social.Target(r, user.ID, r.PathValue("handle"))
	if err != nil {
		return web.Fail(err)
	}
	if !social.Allow(r, ok && rel.Blocking) {
		return web.Abort(http.StatusNotFound)
	}
	err = social.Locked(r, user.ID, rel.Owner, func(ctx context.Context, st *store.Store) error {
		_, err := st.Unblock(ctx, user.ID, rel.Owner)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Unblocked.", "Blockierung aufgehoben."))

	return web.Back()
}
