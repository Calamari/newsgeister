package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/billingwebhooks"
	"app/handlers/images"
	"app/handlers/mailwebhooks"
	"app/handlers/readiness"
)

// Webhooks are the bare routes that other services call: no session, no
// CSRF token, no prefix. Each trusts nothing but what it can check itself.
func Webhooks(route *routing.Router, cfg *config.Config) {
	// Mollie posts only an id, which the app looks up at Mollie (ADR 0008).
	// Per IP, generous: Mollie calls in bursts, but not 10 a second from
	// one address for a minute; a flood of made-up ids is cut off here.
	route.Post("/billing/webhook", billingwebhooks.Store).
		Middleware(middleware.ThrottlePerMinute(600).WithBucket("billing-webhook")).Name("billing.webhook")

	// The mail providers' bounce and complaint webhooks, signed
	// (docs/how-to/mail.md). Per IP: a provider sends bursts after a big
	// morning, far below this.
	route.Post("/webhooks/mail/{provider}", mailwebhooks.Store).
		Middleware(middleware.ThrottlePerMinute(1200).WithBucket("mail-webhook")).Name("mail.webhook")

	// Liveness and readiness for the load balancer, the deploy and the
	// uptime check: /up the process answers ("OK"), /ready the database
	// answers and every migration ran. Never throttled; the body says
	// nothing about why.
	route.Get("/up", readiness.Up).Name("up")
	route.Get("/ready", readiness.Show).Name("ready")

	// Articles' pictures, stored by us (docs/how-to/ingest.md, Pictures):
	// no session, cached by the browser for a year. Per address and in
	// memory (no cache write per picture): 50 a second, bursts of 500, far
	// above a page's worth; a name that isn't one of ours never reaches
	// the disk.
	route.Get("/img/{name}", images.Show).
		Middleware(images.NewLimiter(50, 500)).Name("images.show")
}
