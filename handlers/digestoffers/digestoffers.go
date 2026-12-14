// Package digestoffers answers the stream's one-time card that offers The
// Digest: Turn on starts it at the time picked on the card (07:00 unless
// the person picks another) in the browser's timezone (UTC when it sent
// none we know) and says which, with a link to Settings; No thanks records
// the answer, and the card is gone for good either way.
package digestoffers

import (
	"context"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/digest"
	core "app/internal/digest"
	"app/legal"
	"app/models"
)

type Form struct {
	TurnOn bool `json:"turnOn"`
	// Time is the picked time, such as 18:30; left out, it is 07:00.
	Time     string `json:"time"`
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
	minute := core.DefaultMinute
	if form.Time != "" {
		var ok bool
		if minute, ok = core.ParseClock(form.Time); !ok || !core.ValidMinute(minute) {
			return web.Invalid("time", "Pick a time from the list.")
		}
	}
	user := models.CurrentUser(r)
	on := form.TurnOn && user.Entitlements(r).MorningDigest
	answered, err := digest.Answer(r, user.ID, on, minute, form.Timezone)
	if err != nil {
		return web.Fail(err)
	}
	if on && answered.Saved {
		inertia.Flash(r, "toast", turnedOn(r, answered))
		inertia.Flash(r, "toastLink", map[string]string{"href": "/settings#digest", "label": legal.Pick(r, "Change it in Settings", "In den Einstellungen ändern")})
	}

	return web.RedirectRoute("home")
}

// turnedOn is the toast after Turn on: the time and the timezone, and that
// it is UTC because the browser didn't say.
func turnedOn(ctx context.Context, a digest.Answered) string {
	at := core.ClockOf(a.Minute)
	if a.Guessed {
		return legal.Pick(ctx, "The Digest is on, at "+at+" UTC: your browser didn't tell us your timezone.",
			"Der Digest ist an, um "+at+" Uhr UTC: Dein Browser hat uns deine Zeitzone nicht verraten.")
	}
	zone := strings.ReplaceAll(a.Timezone, "_", " ")

	return legal.Pick(ctx, "The Digest is on, at "+at+" "+zone+" time.",
		"Der Digest ist an, um "+at+" Uhr ("+zone+").")
}
