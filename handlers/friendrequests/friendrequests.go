// Package friendrequests sends, answers and takes back friend requests.
// Declining is silent: the sender only ever sees "requested".
package friendrequests

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/models"
	"app/services"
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
	limit := rate.PerDay(services.From(r).Social.RequestsPerDay)
	if _, err := rate.Attempt(r, fmt.Sprintf("friend-requests:%d", user.ID), limit); err != nil {
		var tooMany *rate.TooManyAttemptsError
		if errors.As(err, &tooMany) {
			return web.Fail(tooMany.On("handle", "You sent a lot of friend requests today. Try again in :seconds seconds."))
		}
		return web.Fail(err)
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
		inertia.Flash(r, "toast", "You are friends now.")
	case store.RequestNothing:
		if rel.Friends {
			inertia.Flash(r, "toast", "You are friends already.")
		} else {
			inertia.Flash(r, "toast", "Request sent.")
		}
	default:
		inertia.Flash(r, "toast", "Request sent.")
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
		inertia.Flash(r, "toast", "You and @"+domainHandle(r)+" are friends now.")
	} else {
		inertia.Flash(r, "toast", "Request declined. @"+domainHandle(r)+" isn't told.")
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
	inertia.Flash(r, "toast", "Request taken back.")

	return web.Back()
}

func domainHandle(r *web.Request) string {
	return domain.NormalizeHandle(r.PathValue("handle"))
}
