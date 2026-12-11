package security

import (
	"errors"
	"net/http"

	"go.laravel.com/middleware"
	"go.laravel.com/web"
)

// StatusPageExpired is the status of a form sent with a CSRF token that
// doesn't match the session's (Laravel's 419): mostly a page left open
// across a sign-out or a session's end.
const StatusPageExpired = 419

// ExpiredPage turns the framework's CSRF failure into a 419, which the
// Error page explains as an expired page in the page's language. It runs
// inside the Inertia middleware and before ValidateCSRFToken, which the
// web stack runs after the Inertia middleware for that reason
// (bootstrap.Options): a failure there would otherwise render the
// framework's plain English error page.
type ExpiredPage struct{}

func (ExpiredPage) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	if errors.Is(res.Cause(), middleware.ErrCSRFTokenMismatch) {
		return web.Fail(&web.Error{Status: StatusPageExpired, Message: "Page expired.", Err: res.Cause(),
			Header: http.Header{"X-Csrf-Error": {"token-mismatch"}}})
	}

	return res
}
