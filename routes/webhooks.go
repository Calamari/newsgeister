package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/stripewebhooks"
)

// Webhooks are the bare routes that other services call: no session, no
// CSRF token, no prefix. Each checks its own signature.
func Webhooks(route *routing.Router, cfg *config.Config) {
	route.Post("/stripe/webhook", stripewebhooks.Store).Name("stripe.webhook")
}
