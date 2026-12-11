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
	)
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	s := user.StreamSettings()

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
		},
		"languages": domain.SummaryLanguages,
		"plan":      user.CurrentPlan(),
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
			RecommendPrivate:    user.StreamSettings().RecommendPrivate,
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
