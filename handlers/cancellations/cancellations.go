// Package cancellations is cancelling the subscription on our own site, as
// German law asks for an easy way to cancel: Settings links to a page with
// one button, which cancels every live subscription of the person at
// Mollie (nothing more is charged). The person keeps the paid plan until
// the end of the period they paid for and can take the cancellation back
// until then ("Keep my subscription"), which starts a new subscription on
// the same payment method when that period ends.
package cancellations

import (
	"errors"
	"log/slog"

	"go.laravel.com/date"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/billing"
	"app/models"
)

func Create(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	current, err := billing.CurrentView(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if current == nil || !current.Live || !billing.Enabled(r) {
		return web.RedirectRoute("settings.show")
	}

	return inertia.Render("Billing/Cancel", inertia.Props{"subscription": current})
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	err := billing.Cancel(r, user)
	switch {
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", "There is no subscription to cancel.")
		return web.RedirectRoute("settings.show")
	case err != nil:
		slog.ErrorContext(r, "Cancelling the subscription at Mollie failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", "Mollie didn't answer, so the cancellation may not have gone through. Try again in a moment.")
		return web.RedirectRoute("billing.cancellation.create")
	}
	// The paid plan's end only when it is still ahead: while a payment is
	// owed, the period paid for has ended already.
	sub, err := billing.CurrentView(r, user.ID)
	if err == nil && sub != nil && sub.PaidUntil != nil && sub.PaidUntil.After(date.Now(r)) {
		inertia.Flash(r, "toast", "Your subscription is cancelled. Nothing more is charged; you keep the paid plan until "+billing.Date(*sub.PaidUntil)+".")
	} else {
		inertia.Flash(r, "toast", "Your subscription is cancelled. Nothing more is charged.")
	}

	return web.RedirectRoute("settings.show")
}

func Destroy(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	err := billing.Keep(r, user)
	switch {
	case err == nil:
		inertia.Flash(r, "toast", "Your subscription goes on. Nothing is charged before your paid period ends.")
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", "There is no subscription to keep.")
	case errors.Is(err, billing.ErrNotPaidThrough):
		inertia.Flash(r, "toast", "Your paid period has ended; upgrade again to go on.")
	case errors.Is(err, billing.ErrPaymentPending):
		inertia.Flash(r, "toast", "A payment is being processed. Try again once it has gone through.")
	case errors.Is(err, billing.ErrNoMandate):
		inertia.Flash(r, "toast", "Your payment method can't be charged any more; upgrade again when your paid period ends.")
	case errors.Is(err, billing.ErrCancelled):
		inertia.Flash(r, "toast", "You cancelled at the same moment, so your subscription stays cancelled. Keep it again if you want it to go on.")
	default:
		slog.ErrorContext(r, "Keeping the subscription at Mollie failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", "Mollie didn't answer, so your subscription may not go on. Try again in a moment.")
	}

	return web.RedirectRoute("settings.show")
}
