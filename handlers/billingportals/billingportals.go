// Package billingportals opens Stripe's customer portal ("Manage billing"):
// payment method, invoices, monthly or yearly, cancelling.
package billingportals

import (
	"errors"
	"log/slog"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/billing"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	url, err := billing.PortalURL(r, user)
	switch {
	case err == nil:
		return inertia.Location(url)
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", "There is no billing to manage yet.")
	default:
		slog.ErrorContext(r, "Opening the Stripe customer portal failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", "Stripe didn't answer. Try again in a minute.")
	}

	return web.RedirectRoute("settings.show")
}
