// Package mailwebhooks takes the mail providers' bounce and complaint
// webhooks at /webhooks/mail/{provider}, a bare route: no session, no
// CSRF token. A call counts only with a valid signature from within the
// last five minutes (internal/mailhooks); one already taken (a retry, a
// replay) is answered 200 and does nothing. The work is queued on the mail
// queue, so the answer is quick.
package mailwebhooks

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/bounces"
	"app/internal/mailhooks"
	"app/services"
)

// maxBody bounds the read: an event is a few kilobytes.
const maxBody = 256 << 10

func Store(r *web.Request) *web.Response {
	provider := r.PathValue("provider")
	verifier, ok := services.From(r).MailHooks[provider]
	if !ok {
		return web.Text("Not found.").WithStatus(http.StatusNotFound)
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxBody))
	if err != nil {
		return web.Text("Bad request.").WithStatus(http.StatusBadRequest)
	}
	delivery, err := verifier.Verify(r.Header, body)
	if errors.Is(err, mailhooks.ErrSignature) {
		slog.WarnContext(r, "A mail webhook call was refused.", "provider", provider, "error", err)
		return web.Text("Invalid signature.").WithStatus(http.StatusUnauthorized)
	}
	if err != nil {
		slog.WarnContext(r, "A mail webhook call could not be read.", "provider", provider, "error", err)
		return web.Text("Bad request.").WithStatus(http.StatusBadRequest)
	}
	if _, err := bounces.Receive(r, provider, delivery); err != nil {
		// The provider calls again.
		slog.ErrorContext(r, "Taking a mail webhook call failed.", "provider", provider, "error", err)
		return web.Text("Try again later.").WithStatus(http.StatusInternalServerError)
	}

	return web.Text("OK")
}
