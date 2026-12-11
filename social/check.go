// Package social adapts friends, recommendations, comments and invites to the
// web app: it loads the facts internal/policy decides on, sends invites and
// claims them at sign-up. Every cross-user read asks internal/policy, and the
// Checked middleware makes sure the social routes do.
package social

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"

	"go.laravel.com/web"
)

type checksKey struct{}

type checks struct {
	asked   atomic.Int32
	others  atomic.Int32
	refused atomic.Bool
}

// Checks is what one request behind Checked asked the policy: how often,
// and how often about someone else's things (Allow, not AllowOwn).
type Checks struct {
	Asked       int
	AboutOthers int
}

var observer atomic.Pointer[func(route string, c Checks)]

// ObserveChecks calls fn with what each request behind Checked asked, until
// stop is called. The route coverage test uses it to tell a route that
// renders other people's things but asked only about the viewer's own.
func ObserveChecks(fn func(route string, c Checks)) (stop func()) {
	observer.Store(&fn)

	return func() { observer.Store(nil) }
}

// Checked guards the social routes: a request that answers successfully
// without having asked the policy (Allow) fails closed with a 500 and an
// error in the log, so a new route can't forget the check. A request whose
// input was refused before anything was read (Input) passes.
type Checked struct{}

func (Checked) Handle(r *web.Request, next web.Next) *web.Response {
	c := &checks{}
	res := next(r.WithContext(context.WithValue(r.Context(), checksKey{}, c)))
	if fn := observer.Load(); fn != nil {
		(*fn)(r.Route().Name, Checks{Asked: int(c.asked.Load()), AboutOthers: int(c.others.Load())})
	}
	if res.Status >= http.StatusBadRequest || c.asked.Load() > 0 || c.refused.Load() {
		return res
	}
	slog.ErrorContext(r, "A social route answered without asking the policy; refused.", "route", r.Route().Name)

	return web.Abort(http.StatusInternalServerError)
}

// Allow records that the policy was asked about something of someone
// else's and passes its answer on: handlers write
// social.Allow(r, policy.SeeRecommendation(...)).
func Allow(ctx context.Context, allowed bool) bool {
	if c, ok := ctx.Value(checksKey{}).(*checks); ok {
		c.asked.Add(1)
		c.others.Add(1)
	}

	return allowed
}

// AllowOwn records that the policy was asked about the viewer's own things
// only (policy.OwnSocial, policy.Search) and passes its answer on. A route
// that shows other people's things must also ask about each of them with
// Allow.
func AllowOwn(ctx context.Context, allowed bool) bool {
	if c, ok := ctx.Value(checksKey{}).(*checks); ok {
		c.asked.Add(1)
	}

	return allowed
}

// Input validates the request's input; on an error nothing was read yet, so
// the request may answer without a policy check.
func Input[T any](r *web.Request) (T, error) {
	form, err := r.Validate[T]()
	if err != nil {
		if c, ok := r.Context().Value(checksKey{}).(*checks); ok {
			c.refused.Store(true)
		}
	}

	return form, err
}
