// Package settings shows and saves a person's profile and stream settings.
package settings

import (
	"context"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/billing"
	"app/bounces"
	"app/digest"
	core "app/internal/digest"
	"app/internal/domain"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/privacy"
	"app/services"
	"app/stream"
)

type Form struct {
	Handle            string `json:"handle" transform:"lowercase"`
	FactsMin          int    `json:"factsMin"`
	HypeMax           int    `json:"hypeMax"`
	AIMax             int    `json:"aiMax"`
	ShowWhyEverywhere bool   `json:"showWhyEverywhere"`
	SummaryLanguage   string `json:"summaryLanguage"`
	SummaryLength     string `json:"summaryLength"`
	// RecommendPublic is the recommend dialog's default on the paid plan;
	// left out, it stays as it was.
	RecommendPublic *bool `json:"recommendPublic"`
	// Presentation is the stream style; left out, it stays as it was.
	Presentation string `json:"presentation"`
	// Digest is the morning digest section; left out, it stays as it was.
	Digest *DigestForm `json:"digest"`
}

// DigestForm is the "Morning digest" section of Settings.
type DigestForm struct {
	Enabled      bool   `json:"enabled"`
	Time         string `json:"time"`
	WeekdaysOnly bool   `json:"weekdaysOnly"`
	Stories      int    `json:"stories"`
	Timezone     string `json:"timezone"`
}

// DigestView is the section as Settings shows it.
type DigestView struct {
	DigestForm
	// Asked is false until the person answered the stream's offer or saved
	// the section; Timezone is empty then, and the browser fills in its own.
	Asked bool `json:"asked"`
	// Next is when the next digest comes ("tomorrow at 07:00"), empty
	// while it is off.
	Next string `json:"next"`
	// Suppressed is why the app turned it off (a bounce, a complaint).
	Suppressed string `json:"suppressed"`
	Entitled   bool   `json:"entitled"`
}

func digestView(ctx context.Context, user *models.User) (DigestView, error) {
	s, asked, err := digest.Current(ctx, user.ID)
	if err != nil {
		return DigestView{}, err
	}
	if !asked {
		c := digest.DefaultChoice("")
		s = store.DigestSettings{Minute: c.Minute, Stories: c.Stories}
	}

	return DigestView{
		DigestForm: DigestForm{
			Enabled: s.Enabled, Time: core.ClockOf(s.Minute), WeekdaysOnly: s.WeekdaysOnly, Stories: s.Stories, Timezone: s.Timezone,
		},
		Asked: asked, Next: digest.Next(ctx, s), Suppressed: s.SuppressedReason,
		Entitled: user.Entitlements(ctx).MorningDigest,
	}, nil
}

// digestChoice checks the section; field is the input an error belongs to.
func (f DigestForm) choice() (c digest.Choice, field, message string) {
	minute, ok := core.ParseClock(f.Time)
	if !ok || !core.ValidMinute(minute) {
		return c, "digest.time", "Pick a time between 05:00 and 11:00."
	}
	c = digest.Choice{Enabled: f.Enabled, Minute: minute, WeekdaysOnly: f.WeekdaysOnly, Stories: f.Stories, Timezone: f.Timezone}
	if !slices.Contains(core.StoryCounts, f.Stories) {
		return c, "digest.stories", "Pick 5, 7 or 10 stories."
	}
	if _, err := core.LoadTimezone(f.Timezone); err != nil {
		if f.Enabled {
			return c, "digest.timezone", "Pick a timezone from the list."
		}
		c.Timezone = "UTC"
	}

	return c, "", ""
}

func (f *Form) Rules() validation.Rules {
	languages := make([]string, 0, len(domain.SummaryLanguages))
	for _, l := range domain.SummaryLanguages {
		languages = append(languages, l.Code)
	}

	return validation.For(f,
		rule.Field(&f.Handle, rule.Required),
		rule.Field(&f.FactsMin, rule.Required, rule.Between(1, 100)),
		rule.Field(&f.HypeMax, rule.Required, rule.Between(1, 100)),
		rule.Field(&f.AIMax, rule.Required, rule.Between(1, 100)),
		rule.Field(&f.SummaryLanguage, rule.Required, rule.In(languages...)),
		rule.Field(&f.SummaryLength, rule.Required, rule.In(domain.SummaryWhatOnly)),
		rule.Field(&f.Presentation, rule.In(presentations()...)),
	)
}

func presentations() []string {
	names := make([]string, len(domain.Presentations))
	for i, p := range domain.Presentations {
		names[i] = string(p)
	}

	return names
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	s := user.StreamSettings()
	entitled := user.Entitlements(r)
	caps := services.From(r).Agent.Caps
	if r.URL.Query().Get("payment") == "return" {
		// Back from Mollie's checkout (paid or not; the redirect doesn't
		// say): the Upgrade buttons wait a moment and the payment is
		// fetched.
		if err := billing.CheckoutReturned(r, user); err != nil {
			return web.Fail(err)
		}
	}

	return inertia.Render("Settings/Show", inertia.Props{
		"email":        user.Email,
		"pendingEmail": user.PendingEmail,
		"emailCheck":   accounts.EmailCheckFor(r, user),
		"settings": Form{
			Handle:            user.Handle,
			FactsMin:          s.FactsMin,
			HypeMax:           s.HypeMax,
			AIMax:             s.AIMax,
			ShowWhyEverywhere: !s.HideWhyOnSmallTiles,
			SummaryLanguage:   s.SummaryLanguage,
			SummaryLength:     s.SummaryLength,
			RecommendPublic:   new(!s.RecommendPrivate),
			Presentation:      string(s.Presentation),
		},
		"languages": domain.SummaryLanguages,
		"plan":      user.CurrentPlan(r),
		// What each plan includes, for the plan box and the locked options.
		"entitlements": map[string]any{
			"recipientsOnly": entitled.RecipientsOnly,
			"friendsFeed":    entitled.FriendsFeed,
			"presentations":  entitled.Presentations,
			"agentMessages":  entitled.AgentMessagesPerDay,
		},
		"agentCaps": map[string]int{"free": caps.Free, "paid": caps.Paid},
		"digest": func(ctx context.Context) (DigestView, error) {
			return digestView(ctx, user)
		},
		"digestTimes":  digestTimes(),
		"presentation": entitled.Presentation(s.Presentation),
		"billing": func(ctx context.Context) (billing.View, error) {
			return billing.ViewFor(ctx, user)
		},
		"blocked": func(ctx context.Context) ([]store.Person, error) {
			return services.From(ctx).Store.Blocked(ctx, user.ID)
		},
		"dataExport": func(ctx context.Context) (ExportView, error) {
			return exportView(ctx, user)
		},
		"hasPassword": user.Password != nil,
		// The provider reported the address as a hard bounce: nothing
		// is sent to it until it changes or the person says it works.
		"emailBounces": func(ctx context.Context) (bool, error) {
			return bounces.Bounces(ctx, user.Email)
		},
	})
}

// ExportView is the "Download my data" section: the last export, if one
// is waiting or ready, and when the next may be asked for.
type ExportView struct {
	Status    string     `json:"status"`
	CreatedAt *time.Time `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt"`
	// URL is the signed download link, while the file is there.
	URL    string     `json:"url"`
	NextAt *time.Time `json:"nextAt"`
}

func exportView(ctx context.Context, user *models.User) (ExportView, error) {
	last, ok, err := services.From(ctx).Store.LatestExport(ctx, user.ID)
	if err != nil || !ok {
		return ExportView{}, err
	}
	v := ExportView{Status: last.Status, CreatedAt: &last.CreatedAt, ExpiresAt: last.ExpiresAt}
	if next := privacy.NextExport(ctx, last, ok); !next.IsZero() {
		v.NextAt = &next
	}
	if last.Status == store.ExportReady && last.ExpiresAt != nil && date.Now(ctx).Before(*last.ExpiresAt) {
		v.URL, err = urls.TemporarySignedRouteUntil(ctx, "exports.show", *last.ExpiresAt, "export", last.ID)
	} else if last.Status == store.ExportReady {
		v.Status = "expired"
	}

	return v, err
}

func digestTimes() []string {
	var times []string
	for _, m := range core.Minutes() {
		times = append(times, core.ClockOf(m))
	}

	return times
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Form]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	var choice *digest.Choice
	if form.Digest != nil {
		c, field, message := form.Digest.choice()
		if field != "" {
			return web.Invalid(field, message)
		}
		if c.Enabled && !user.Entitlements(r).MorningDigest {
			return web.Invalid("digest.enabled", "The morning digest isn't in your plan.")
		}
		// Left off before anyone asked, the section isn't an answer: the
		// stream's offer still shows.
		_, asked, err := digest.Current(r, user.ID)
		if err != nil {
			return web.Fail(err)
		}
		if asked || c.Enabled {
			choice = &c
		}
	}
	current := user.StreamSettings()
	// Kept as stored (empty until someone picks one) when the form leaves it out.
	presentation := user.Settings.V.Presentation
	if form.Presentation != "" {
		chosen, _ := domain.ParsePresentation(form.Presentation)
		// A style the plan doesn't include is refused, unless it is the
		// choice kept from an earlier paid plan, sent back unchanged.
		if chosen != current.Presentation && !user.Entitlements(r).AllowsPresentation(chosen) {
			return web.Invalid("presentation", "This presentation style comes with the paid plan.")
		}
		presentation = chosen
	}
	// "Only these people" by default comes with the paid plan; a default
	// kept from an earlier paid plan may be sent back unchanged.
	if form.RecommendPublic != nil && !*form.RecommendPublic && !current.RecommendPrivate && !user.Entitlements(r).RecipientsOnly {
		return web.Invalid("recommendPublic", "Recommending to only some people by default comes with the paid plan.")
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		if err := accounts.Rename(ctx, user, form.Handle); err != nil {
			return err
		}

		settings := domain.Settings{
			FactsMin:            form.FactsMin,
			HypeMax:             form.HypeMax,
			AIMax:               form.AIMax,
			HideWhyOnSmallTiles: !form.ShowWhyEverywhere,
			SummaryLanguage:     form.SummaryLanguage,
			SummaryLength:       form.SummaryLength,
			RecommendPrivate:    current.RecommendPrivate,
			Presentation:        presentation,
		}
		if form.RecommendPublic != nil {
			settings.RecommendPrivate = !*form.RecommendPublic
		}
		if choice != nil {
			if err := digest.Save(ctx, user.ID, *choice); err != nil {
				return err
			}
		}

		return model.Update(ctx, user, db.Values{"settings": db.JSON[domain.Settings]{V: settings}})
	})
	if err == nil {
		err = stream.Forget(r, user.ID)
	}
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", legal.Pick(r, "Your settings are saved.", "Deine Einstellungen sind gespeichert."))

	return web.RedirectRoute("settings.show")
}
