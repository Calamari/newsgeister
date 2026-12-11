// Package billingintervals switches the subscription between monthly and
// yearly: the subscription is changed in place at Mollie, to the other
// interval at its price, from when the paid period ends, on the same
// payment method. Nothing is charged now.
package billingintervals

import (
	"errors"
	"log/slog"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/billing"
	"app/models"
)

type Form struct {
	Interval string `json:"interval"`
}

func (f *Form) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Interval, rule.Required, rule.In(billing.Monthly, billing.Yearly)))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Form]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	err = billing.SwitchInterval(r, user, form.Interval)
	switch {
	case err == nil:
		sub, verr := billing.CurrentView(r, user.ID)
		if verr == nil && sub != nil && sub.PaidUntil != nil {
			inertia.Flash(r, "toast", "Switched to "+form.Interval+" from "+billing.Date(*sub.PaidUntil)+". Nothing is charged before then.")
		} else {
			inertia.Flash(r, "toast", "Switched to "+form.Interval+". Nothing is charged before your paid period ends.")
		}
	case errors.Is(err, billing.ErrSameInterval):
		inertia.Flash(r, "toast", "Your subscription is "+form.Interval+" already.")
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", "There is no subscription to change.")
	case errors.Is(err, billing.ErrCancelled):
		inertia.Flash(r, "toast", "You cancelled at the same moment, so your subscription stays cancelled and nothing more is charged.")
	case errors.Is(err, billing.ErrNotPaidThrough):
		inertia.Flash(r, "toast", "A payment is open. Pay it with Update payment method first, then switch.")
	case errors.Is(err, billing.ErrPaymentPending):
		inertia.Flash(r, "toast", "A payment is being processed. Try again once it has gone through.")
	case errors.Is(err, billing.ErrNoMandate):
		inertia.Flash(r, "toast", "Your payment method can't be charged any more. Update it first.")
	default:
		slog.ErrorContext(r, "Switching the interval at Mollie failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", "Mollie didn't answer, so the switch may not have gone through. Check Settings and try again in a moment.")
	}

	return web.RedirectRoute("settings.show")
}
