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
	"app/legal"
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
			inertia.Flash(r, "toast", legal.Pick(r, "Switched to "+form.Interval+" from "+billing.Date(*sub.PaidUntil)+". Nothing is charged before then.", "Ab dem "+billing.DateDE(*sub.PaidUntil)+" auf "+intervalDE(form.Interval)+" umgestellt. Bis dahin wird nichts abgebucht."))
		} else {
			inertia.Flash(r, "toast", legal.Pick(r, "Switched to "+form.Interval+". Nothing is charged before your paid period ends.", "Auf "+intervalDE(form.Interval)+" umgestellt. Bis dein bezahlter Zeitraum endet, wird nichts abgebucht."))
		}
	case errors.Is(err, billing.ErrSameInterval):
		inertia.Flash(r, "toast", legal.Pick(r, "Your subscription is "+form.Interval+" already.", "Dein Abo hat schon "+intervalDE(form.Interval)+"."))
	case errors.Is(err, billing.ErrOff), errors.Is(err, billing.ErrNoSubscription):
		inertia.Flash(r, "toast", legal.Pick(r, "There is no subscription to change.", "Es gibt kein Abo zum Ändern."))
	case errors.Is(err, billing.ErrCancelled):
		inertia.Flash(r, "toast", legal.Pick(r, "You cancelled at the same moment, so your subscription stays cancelled and nothing more is charged.", "Du hast im selben Moment gekündigt, darum bleibt dein Abo gekündigt und es wird nichts mehr abgebucht."))
	case errors.Is(err, billing.ErrNotPaidThrough):
		inertia.Flash(r, "toast", legal.Pick(r, "A payment is open. Pay it with Update payment method first, then switch.", "Eine Zahlung ist offen. Bezahl sie zuerst über „Zahlungsmethode ändern“ und stell dann um."))
	case errors.Is(err, billing.ErrPaymentPending):
		inertia.Flash(r, "toast", legal.Pick(r, "A payment is being processed. Try again once it has gone through.", "Eine Zahlung wird gerade verarbeitet. Versuch es noch einmal, wenn sie durch ist."))
	case errors.Is(err, billing.ErrNoMandate):
		inertia.Flash(r, "toast", legal.Pick(r, "Your payment method can't be charged any more. Update it first.", "Deine Zahlungsmethode lässt sich nicht mehr belasten. Aktualisier sie zuerst."))
	default:
		slog.ErrorContext(r, "Switching the interval at Mollie failed.", "user", user.ID, "error", err)
		inertia.Flash(r, "toast", legal.Pick(r, "Mollie didn't answer, so the switch may not have gone through. Check Settings and try again in a moment.", "Mollie hat nicht geantwortet, darum ist die Umstellung vielleicht nicht durchgegangen. Sieh in den Einstellungen nach und versuch es gleich noch einmal."))
	}

	return web.RedirectRoute("settings.show")
}

// intervalDE is a billing interval as a German sentence names it.
func intervalDE(interval string) string {
	if interval == billing.Yearly {
		return "jährliche Abrechnung"
	}

	return "monatliche Abrechnung"
}
