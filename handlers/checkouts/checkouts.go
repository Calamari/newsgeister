// Package checkouts starts Stripe Checkout for the paid plan: the signed-in
// person picks monthly or yearly, and is sent to Stripe's page. The plan
// changes only when Stripe's webhook says the subscription is paid.
package checkouts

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

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Form]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	url, err := billing.StartCheckout(r, user, form.Interval)
	switch {
	case err == nil:
		return inertia.Location(url)
	case errors.Is(err, billing.ErrOff):
		inertia.Flash(r, "toast", "Paying for the plan isn't possible yet.")
	case errors.Is(err, billing.ErrSubscribed):
		inertia.Flash(r, "toast", "You already have a subscription; see it here in Settings. Change it under Manage billing.")
	case errors.Is(err, billing.ErrPaid):
		inertia.Flash(r, "toast", "You are on the paid plan already.")
	case errors.Is(err, billing.ErrNoPrice):
		inertia.Flash(r, "toast", "The price can't be read from Stripe right now, so the upgrade couldn't start. Nothing was charged. Try again in a minute.")
	default:
		slog.ErrorContext(r, "Starting Stripe Checkout failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", "Stripe didn't answer, so the upgrade couldn't start. Nothing was charged. Try again in a minute.")
	}

	return web.RedirectRoute("settings.show")
}
