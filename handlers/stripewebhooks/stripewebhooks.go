// Package stripewebhooks takes Stripe's webhook events at /stripe/webhook,
// a bare route: no session, no CSRF token, only Stripe's signature. The
// answer is quick; the work is queued (billing.Receive).
package stripewebhooks

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/billing"
)

// maxPayload bounds the body read; Stripe's events are far smaller.
const maxPayload = 1 << 20

func Store(r *web.Request) *web.Response {
	payload, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxPayload))
	if err != nil {
		return web.JSON(map[string]string{"error": "The body is too large or unreadable."}).WithStatus(http.StatusBadRequest)
	}
	err = billing.Receive(r, payload, r.Header.Get("Stripe-Signature"))
	switch {
	case err == nil:
		return web.JSON(map[string]bool{"received": true})
	case errors.Is(err, billing.ErrOff):
		return web.JSON(map[string]string{"error": "Billing is off."}).WithStatus(http.StatusNotFound)
	case errors.Is(err, billing.ErrSignature):
		slog.WarnContext(r, "A webhook request with a bad Stripe signature was refused.", "error", err)
		return web.JSON(map[string]string{"error": "Invalid signature."}).WithStatus(http.StatusBadRequest)
	default:
		// Stripe retries a failed delivery, and the event is queued again.
		slog.ErrorContext(r, "Taking a Stripe event failed.", "error", err)
		return web.JSON(map[string]string{"error": "Try again later."}).WithStatus(http.StatusInternalServerError)
	}
}
