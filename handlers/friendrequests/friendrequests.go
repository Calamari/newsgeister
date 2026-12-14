// Package friendrequests sends, answers and takes back friend requests.
// Declining is silent: the sender only ever sees "requested".
package friendrequests

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/social"
)

type Send struct {
	Handle string `json:"handle"`
}

func (f *Send) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Handle, rule.Required, rule.Max(40)))
}

// Store sends a request by handle. Sending one to someone who asked you
// first makes you friends.
func Store(r *web.Request) *web.Response {
	form, err := social.Input[Send](r)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	rel, ok, err := social.Target(r, user.ID, form.Handle)
	if err != nil {
		return web.Fail(err)
	}
	if !social.Allow(r, ok && !rel.Self()) {
		return web.Invalid("handle", social.ErrNoSuchHandle.Error())
	}
	result, err := social.RequestFriend(r, user.ID, rel.Owner)
	switch {
	case errors.Is(err, social.ErrUnblockFirst), errors.Is(err, social.ErrNoSuchHandle):
		return web.Invalid("handle", err.Error())
	case err != nil:
		return web.Fail(err)
	}
	switch result {
	case store.RequestFriends:
		inertia.Flash(r, "toast", legal.Pick(r, "You are friends now.", "Ihr seid jetzt Freunde."))
	case store.RequestNothing:
		if rel.Friends {
			inertia.Flash(r, "toast", legal.Pick(r, "You are friends already.", "Ihr seid schon Freunde."))
		} else {
			inertia.Flash(r, "toast", legal.Pick(r, "Request sent.", "Anfrage gesendet."))
		}
	default:
		inertia.Flash(r, "toast", legal.Pick(r, "Request sent.", "Anfrage gesendet."))
	}

	return web.Back()
}

type Answer struct {
	Accept bool `json:"accept"`
}

// Update answers a request to me: accept makes us friends, decline leaves
// the sender seeing "requested".
func Update(r *web.Request) *web.Response {
	form, err := social.Input[Answer](r)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	rel, ok, err := social.Target(r, user.ID, r.PathValue("handle"))
	if err != nil {
		return web.Fail(err)
	}
	if !social.Allow(r, ok && policy.SeeRequest(rel)) {
		return web.Abort(http.StatusNotFound)
	}
	var done bool
	err = social.Locked(r, user.ID, rel.Owner, func(ctx context.Context, st *store.Store) error {
		var err error
		if form.Accept {
			done, err = st.AcceptRequest(ctx, user.ID, rel.Owner)
		} else {
			done, err = st.DeclineRequest(ctx, user.ID, rel.Owner)
		}
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	if !done {
		return web.Abort(http.StatusNotFound)
	}
	if form.Accept {
		inertia.Flash(r, "toast", legal.Pick(r, "You and @"+domainHandle(r)+" are friends now.", "Du und @"+domainHandle(r)+" seid jetzt Freunde."))
	} else {
		inertia.Flash(r, "toast", legal.Pick(r, "Request declined. @"+domainHandle(r)+" isn't told.", "Anfrage abgelehnt. @"+domainHandle(r)+" erfährt davon nichts."))
	}

	return web.Back()
}

// Destroy takes back my request to another person.
func Destroy(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	rel, ok, err := social.Target(r, user.ID, r.PathValue("handle"))
	if err != nil {
		return web.Fail(err)
	}
	if !social.Allow(r, ok && !rel.Self() && !rel.Blocking) {
		return web.Abort(http.StatusNotFound)
	}
	err = social.Locked(r, user.ID, rel.Owner, func(ctx context.Context, st *store.Store) error {
		_, err := st.CancelRequest(ctx, user.ID, rel.Owner)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Request taken back.", "Anfrage zurückgenommen."))

	return web.Back()
}

func domainHandle(r *web.Request) string {
	return domain.NormalizeHandle(r.PathValue("handle"))
}
