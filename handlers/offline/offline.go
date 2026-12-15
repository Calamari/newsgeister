// Package offline renders the Offline page, which the service worker keeps
// and shows when a page can't be loaded. The worker asks for it without
// cookies, once per language, so the page it keeps holds no one's data.
package offline

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	return inertia.Render("Offline")
}
