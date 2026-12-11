// Package digestoffers answers the stream's one-time card "Get your top
// stories every morning?": Turn on starts the digest at 07:00 in the
// browser's timezone, No thanks records the answer, and the card is gone
// for good either way.
package digestoffers

import (
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/digest"
	"app/models"
)

type Form struct {
	TurnOn   bool   `json:"turnOn"`
	Timezone string `json:"timezone"`
}

func (f *Form) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Timezone, rule.Max(64)))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Form]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	if err := digest.Answer(r, user.ID, form.TurnOn && user.Entitlements(r).MorningDigest, form.Timezone); err != nil {
		return web.Fail(err)
	}
	if form.TurnOn {
		inertia.Flash(r, "toast", "The morning digest is on. Change the time in Settings.")
	}

	return web.RedirectRoute("home")
}
