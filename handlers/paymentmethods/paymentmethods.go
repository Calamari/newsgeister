// Package paymentmethods sends the person to Mollie's checkout to give a
// new payment method ("Change payment method" in Settings). While a payment
// is owed, that checkout takes it, with any method; otherwise it is a zero
// payment by card or PayPal (the methods Mollie takes a zero amount with),
// which charges nothing. The subscription charges the new method from then
// on.
package paymentmethods

import (
	"errors"
	"log/slog"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/billing"
	"app/legal"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	url, err := billing.ChangePaymentMethod(r, user)
	switch {
	case err == nil:
		return inertia.Location(url)
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", legal.Pick(r, "There is no subscription to change the payment method of.", "Es gibt kein Abo, dessen Zahlungsmethode sich ändern ließe."))
	case errors.Is(err, billing.ErrPaymentPending):
		inertia.Flash(r, "toast", legal.Pick(r, "A payment is being processed. Try again once it has gone through.", "Eine Zahlung wird gerade verarbeitet. Versuch es noch einmal, wenn sie durch ist."))
	default:
		slog.ErrorContext(r, "Starting a payment method change at Mollie failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", legal.Pick(r, "Mollie didn't answer, so the payment method couldn't be changed. Nothing was charged. Try again in a moment.", "Mollie hat nicht geantwortet, darum ließ sich die Zahlungsmethode nicht ändern. Es wurde nichts abgebucht. Versuch es gleich noch einmal."))
	}

	return web.RedirectRoute("settings.show")
}
