package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/billingwebhooks"
)

// Webhooks are the bare routes that other services call: no session, no
// CSRF token, no prefix. Each trusts nothing but what it can check itself.
func Webhooks(route *routing.Router, cfg *config.Config) {
	// Mollie posts only an id, which the app looks up at Mollie (ADR 0008).
	// Per IP, generous: Mollie calls in bursts, but not 10 a second from
	// one address for a minute; a flood of made-up ids is cut off here.
	route.Post("/billing/webhook", billingwebhooks.Store).
		Middleware(middleware.ThrottlePerMinute(600).WithBucket("billing-webhook")).Name("billing.webhook")
}
