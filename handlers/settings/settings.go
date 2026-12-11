// Package settings shows and saves a person's profile and stream settings.
package settings

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/billing"
	"app/internal/domain"
	"app/internal/store"
	"app/models"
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
		"agentCaps":    map[string]int{"free": caps.Free, "paid": caps.Paid},
		"presentation": entitled.Presentation(s.Presentation),
		"billing": func(ctx context.Context) (billing.View, error) {
			return billing.ViewFor(ctx, user)
		},
		"blocked": func(ctx context.Context) ([]store.Person, error) {
			return services.From(ctx).Store.Blocked(ctx, user.ID)
		},
	})
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Form]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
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

		return model.Update(ctx, user, db.Values{"settings": db.JSON[domain.Settings]{V: settings}})
	})
	if err == nil {
		err = stream.Forget(r, user.ID)
	}
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Your settings are saved.")

	return web.RedirectRoute("settings.show")
}
