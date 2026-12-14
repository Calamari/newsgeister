// Package checkouts starts the upgrade to the paid plan: the signed-in
// person picks monthly or yearly and is sent to Mollie's hosted checkout
// for the first payment. The plan changes only when Mollie reports the
// payment paid.
package checkouts

import (
	"errors"
	"log/slog"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/billing"
	"app/legal"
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
	url, err := billing.StartUpgrade(r, user, form.Interval)
	switch {
	case err == nil:
		return inertia.Location(url)
	case errors.Is(err, billing.ErrOff):
		inertia.Flash(r, "toast", legal.Pick(r, "Paying for the plan isn't possible yet.", "Den Tarif zu bezahlen, geht noch nicht."))
	case errors.Is(err, billing.ErrSubscribed):
		inertia.Flash(r, "toast", legal.Pick(r, "You already have a subscription; see it here in Settings.", "Du hast schon ein Abo; du siehst es hier in den Einstellungen."))
	case errors.Is(err, billing.ErrPaymentPending):
		inertia.Flash(r, "toast", legal.Pick(r, "Your payment is being processed. The paid plan starts as soon as it goes through.", "Deine Zahlung wird verarbeitet. Der bezahlte Tarif beginnt, sobald sie durch ist."))
	case errors.Is(err, billing.ErrPaid):
		inertia.Flash(r, "toast", legal.Pick(r, "You are on the paid plan already.", "Du hast den bezahlten Tarif schon."))
	default:
		slog.ErrorContext(r, "Starting the upgrade at Mollie failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", legal.Pick(r, "Mollie didn't answer, so the upgrade couldn't start. Nothing was charged. Try again in a moment.", "Mollie hat nicht geantwortet, darum konnte das Upgrade nicht starten. Es wurde nichts abgebucht. Versuch es gleich noch einmal."))
	}

	return web.RedirectRoute("settings.show")
}
