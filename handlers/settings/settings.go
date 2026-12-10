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
	"app/models"
	"app/stream"
)

type Form struct {
	Handle            string `json:"handle" transform:"lowercase"`
	Email             string `json:"email" transform:"lowercase"`
	FactsMin          int    `json:"factsMin"`
	HypeMax           int    `json:"hypeMax"`
	AIMax             int    `json:"aiMax"`
	ShowWhyEverywhere bool   `json:"showWhyEverywhere"`
	SummaryLanguage   string `json:"summaryLanguage"`
	SummaryLength     string `json:"summaryLength"`
}

func (f *Form) Rules() validation.Rules {
	languages := make([]string, 0, len(domain.SummaryLanguages))
	for _, l := range domain.SummaryLanguages {
		languages = append(languages, l.Code)
	}

	return validation.For(f,
		rule.Field(&f.Handle, rule.Required),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.FactsMin, rule.Required, rule.Between(1, 100)),
		rule.Field(&f.HypeMax, rule.Required, rule.Between(1, 100)),
		rule.Field(&f.AIMax, rule.Required, rule.Between(1, 100)),
		rule.Field(&f.SummaryLanguage, rule.Required, rule.In(languages...)),
		rule.Field(&f.SummaryLength, rule.Required, rule.In(domain.SummaryWhatOnly, domain.SummaryWhatAndWhy)),
	)
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	s := user.StreamSettings()

	return inertia.Render("Settings/Show", inertia.Props{
		"settings": Form{
			Handle:            user.Handle,
			Email:             user.Email,
			FactsMin:          s.FactsMin,
			HypeMax:           s.HypeMax,
			AIMax:             s.AIMax,
			ShowWhyEverywhere: !s.HideWhyOnSmallTiles,
			SummaryLanguage:   s.SummaryLanguage,
			SummaryLength:     s.SummaryLength,
		},
		"languages": domain.SummaryLanguages,
		"plan":      user.Plan,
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
		if err := accounts.ChangeEmail(ctx, user, form.Email); err != nil {
			return err
		}

		settings := domain.Settings{
			FactsMin:            form.FactsMin,
			HypeMax:             form.HypeMax,
			AIMax:               form.AIMax,
			HideWhyOnSmallTiles: !form.ShowWhyEverywhere,
			SummaryLanguage:     form.SummaryLanguage,
			SummaryLength:       form.SummaryLength,
		}

		return model.Update(ctx, user, db.Values{"settings": db.JSON[domain.Settings]{V: settings}})
	})
	if err == nil {
		err = stream.Forget(r, user.ID)
	}
	if err != nil {
		return web.Fail(err)
	}

	if !user.HasVerifiedEmail() {
		if err := accounts.SendVerificationLink(r, user); err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "toast", "Saved. We've sent a link to your new email; open it to keep reading.")

		return web.RedirectRoute("verification.notice")
	}

	inertia.Flash(r, "toast", "Your settings are saved.")

	return web.RedirectRoute("settings.show")
}
