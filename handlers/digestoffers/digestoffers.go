// Package digestoffers answers the stream's one-time card "Get your top
// stories every morning?": Turn on starts the digest at 07:00 in the
// browser's timezone (UTC when it sent none we know) and says which, with
// a link to Settings; No thanks records the answer, and the card is gone
// for good either way.
package digestoffers

import (
	"context"
	"fmt"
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
	on := form.TurnOn && user.Entitlements(r).MorningDigest
	answered, err := digest.Answer(r, user.ID, on, form.Timezone)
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
	at := fmt.Sprintf("%02d:%02d", core.DefaultMinute/60, core.DefaultMinute%60)
	if a.Guessed {
		return legal.Pick(ctx, "The morning digest is on, at "+at+" UTC: your browser didn't tell us your timezone.",
			"Der Morgen-Digest ist an, um "+at+" Uhr UTC: Dein Browser hat uns deine Zeitzone nicht verraten.")
	}
	zone := strings.ReplaceAll(a.Timezone, "_", " ")

	return legal.Pick(ctx, "The morning digest is on, at "+at+" "+zone+" time.",
		"Der Morgen-Digest ist an, um "+at+" Uhr ("+zone+").")
}
