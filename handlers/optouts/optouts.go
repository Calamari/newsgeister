// Package optouts stops invite emails to an address for good. The link in
// every invite email opens a page with a button (GET changes nothing, so
// link scanners can't opt anyone out); the button, and a mail client's
// RFC 8058 one-click request, POST. The code in the link is signed, so the
// POST needs no CSRF token and works from the mail client.
package optouts

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/services"
	"app/social"
)

func Show(r *web.Request) *web.Response {
	code := r.PathValue("code")
	if _, ok := social.ParseOptOutCode(r, code); !ok {
		return web.Abort(http.StatusNotFound)
	}

	return inertia.Render("OptOuts/Show", inertia.Props{"code": code, "done": false}).
		WithHeader("X-Robots-Tag", "noindex")
}

func Store(r *web.Request) *web.Response {
	emailHMAC, ok := social.ParseOptOutCode(r, r.PathValue("code"))
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	if err := services.From(r).Store.Suppress(r, emailHMAC); err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("X-Inertia") == "" {
		// A mail client's one-click request: it only reads the status.
		return web.Text("You won't get invites from NewsGeister again.")
	}

	return inertia.Render("OptOuts/Show", inertia.Props{"code": r.PathValue("code"), "done": true}).
		WithHeader("X-Robots-Tag", "noindex")
}
