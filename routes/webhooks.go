package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/stripewebhooks"
)

// Webhooks are the bare routes that other services call: no session, no
// CSRF token, no prefix. Each checks its own signature.
func Webhooks(route *routing.Router, cfg *config.Config) {
	// Per IP, generous: Stripe sends bursts, but not 10 a second from one
	// address for a minute.
	route.Post("/stripe/webhook", stripewebhooks.Store).
		Middleware(middleware.ThrottlePerMinute(600).WithBucket("stripe-webhook")).Name("stripe.webhook")
}
