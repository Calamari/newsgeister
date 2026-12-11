// Package digestunsubscribes turns the morning digest off from the email.
// The link opens a page with a button (GET changes nothing, so link
// scanners can't unsubscribe anyone); the button, and a mail client's
// RFC 8058 one-click request, POST. The code is signed per person with the
// digest's own key, so the POST needs no CSRF token and works signed out.
package digestunsubscribes

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/digest"
)

func Show(r *web.Request) *web.Response {
	code := r.PathValue("code")
	if _, ok := digest.Keys(r).ParseUnsubscribeCode(code); !ok {
		return web.Abort(http.StatusNotFound)
	}

	return inertia.Render("DigestUnsubscribes/Show", inertia.Props{"code": code, "done": false}).
		WithHeader("X-Robots-Tag", "noindex")
}

func Store(r *web.Request) *web.Response {
	code := r.PathValue("code")
	userID, ok := digest.Keys(r).ParseUnsubscribeCode(code)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	if err := digest.Unsubscribe(r, userID); err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("X-Inertia") == "" {
		// A mail client's one-click request: it only reads the status.
		return web.Text("The morning digest is off.")
	}

	return inertia.Render("DigestUnsubscribes/Show", inertia.Props{"code": code, "done": true}).
		WithHeader("X-Robots-Tag", "noindex")
}
