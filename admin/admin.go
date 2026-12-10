// Package admin keeps /admin to signed-in admins (users.is_admin).
package admin

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/models"
)

// Admins lets signed-in admins through. Everyone else gets a 404, so the
// admin area doesn't show that it exists; a guest is sent to the login page
// by auth.Authenticate before this runs.
type Admins struct{}

func (Admins) Handle(r *web.Request, next web.Next) *web.Response {
	if err := auth.Authorize(r, models.AccessAdmin()); err != nil {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}
