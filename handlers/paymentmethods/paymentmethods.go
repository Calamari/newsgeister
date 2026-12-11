// Package paymentmethods sends the person to Mollie's checkout to give a
// new payment method ("Change payment method" in Settings). While a payment
// is owed, that checkout takes it; otherwise it takes 0.01 EUR, refunded
// at once. The subscription charges the new method from then on.
package paymentmethods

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
	url, err := billing.ChangePaymentMethod(r, user)
	switch {
	case err == nil:
		return inertia.Location(url)
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", "There is no subscription to change the payment method of.")
	case errors.Is(err, billing.ErrPaymentPending):
		inertia.Flash(r, "toast", "A payment is being processed. Try again once it has gone through.")
	default:
		slog.ErrorContext(r, "Starting a payment method change at Mollie failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", "Mollie didn't answer. Nothing was charged. Try again in a minute.")
	}

	return web.RedirectRoute("settings.show")
}
