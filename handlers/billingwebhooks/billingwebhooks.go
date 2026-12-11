// Package billingwebhooks takes Mollie's webhook calls at /billing/webhook,
// a bare route: no session, no CSRF token. Mollie signs nothing and posts
// only an object's id (form field id); the app trusts nothing but that id
// and fetches the payment from Mollie with its own key (billing.Receive,
// ADR 0008). The answer is quick and 200 for any id, known or not, so
// probing learns nothing; the work is queued.
package billingwebhooks

import (
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/billing"
)

// maxBody bounds the form read; Mollie's is a few bytes.
const maxBody = 4 << 10

func Store(r *web.Request) *web.Response {
	r.Body = http.MaxBytesReader(nil, r.Body, maxBody)
	if err := r.ParseForm(); err != nil {
		return web.Text("Bad request.").WithStatus(http.StatusBadRequest)
	}
	if err := billing.Receive(r, r.PostForm.Get("id")); err != nil {
		// Mollie calls again (up to ten times over a day) and the job is
		// queued again.
		slog.ErrorContext(r, "Taking a Mollie webhook call failed.", "error", err)
		return web.Text("Try again later.").WithStatus(http.StatusInternalServerError)
	}

	return web.Text("OK")
}
