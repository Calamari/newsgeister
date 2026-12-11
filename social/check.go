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
	refused atomic.Bool
}

// Checked guards the social routes: a request that answers successfully
// without having asked the policy (Allow) fails closed with a 500 and an
// error in the log, so a new route can't forget the check. A request whose
// input was refused before anything was read (Input) passes.
type Checked struct{}

func (Checked) Handle(r *web.Request, next web.Next) *web.Response {
	c := &checks{}
	res := next(r.WithContext(context.WithValue(r.Context(), checksKey{}, c)))
	if res.Status >= http.StatusBadRequest || c.asked.Load() > 0 || c.refused.Load() {
		return res
	}
	slog.ErrorContext(r, "A social route answered without asking the policy; refused.", "route", r.Route().Name)

	return web.Abort(http.StatusInternalServerError)
}

// Allow records that the policy was asked and passes its answer on:
// handlers write social.Allow(r, policy.SeeRecommendation(...)).
func Allow(ctx context.Context, allowed bool) bool {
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
