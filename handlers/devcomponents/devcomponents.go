// Package devcomponents shows the component library while developing. The
// route exists only with APP_ENV=local (see routes.Web).
package devcomponents

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Index(r *web.Request) *web.Response {
	return inertia.Render("Dev/Components")
}
