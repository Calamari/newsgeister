// Package welcome shows the landing page to people who are not signed in.
package welcome

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	if models.CurrentUser(r) != nil {
		return web.RedirectRoute("home")
	}

	return inertia.Render("Welcome")
}
