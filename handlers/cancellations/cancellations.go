// Package cancellations is cancelling the subscription on our own site, as
// German law asks for an easy way to cancel: Settings links to a page with
// one button, which ends the subscription at the end of the period paid
// for (every live subscription of the person, should there be two). Until
// then the person keeps the paid plan; they can take the cancellation back.
package cancellations

import (
	"errors"
	"log/slog"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/billing"
	"app/internal/domain"
	"app/models"
)

func Create(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	current, err := billing.Current(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if current == nil || current.Status.Plan() != domain.PlanPaid || !billing.Enabled(r) {
		return web.RedirectRoute("settings.show")
	}

	return inertia.Render("Billing/Cancel", inertia.Props{
		"subscription": billing.ViewOf(current),
	})
}

func Store(r *web.Request) *web.Response {
	return change(r, true)
}

func Destroy(r *web.Request) *web.Response {
	return change(r, false)
}

func change(r *web.Request, cancel bool) *web.Response {
	user := models.CurrentUser(r)
	act := billing.Keep
	if cancel {
		act = billing.Cancel
	}
	sub, err := act(r, user)
	switch {
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", "There is no subscription to change.")
		return web.RedirectRoute("settings.show")
	case err != nil:
		slog.ErrorContext(r, "Changing the subscription at Stripe failed.", "user", user.ID, "cancel", cancel, "error", err)
		inertia.Flash(r, "toast", "Stripe didn't answer, so the change may not have gone through. Try again in a minute.")
		if cancel {
			return web.RedirectRoute("billing.cancellation.create")
		}
		return web.RedirectRoute("settings.show")
	}
	view := billing.ViewOf(sub)
	switch {
	case cancel && view != nil && view.EndsAt != nil:
		inertia.Flash(r, "toast", "Your subscription is cancelled. You keep the paid plan until "+billing.Date(*view.EndsAt)+".")
	case cancel:
		inertia.Flash(r, "toast", "Your subscription is cancelled. You keep the paid plan until the end of the period.")
	default:
		inertia.Flash(r, "toast", "Your subscription goes on.")
	}

	return web.RedirectRoute("settings.show")
}
