// Package sources lists a person's sources.
package sources

import (
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

type Filter struct {
	// Tab is the catalogue's old address (?tab=catalogue), now a page of
	// its own.
	Tab string `json:"tab"`
	Q   string `json:"q"`
}

func (f *Filter) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Q, rule.Max(200)))
}

func Index(r *web.Request) *web.Response {
	filter, err := r.Query[Filter]()
	if err != nil {
		return web.Fail(err)
	}
	if filter.Tab == "catalogue" {
		return web.RedirectRoute("sources.catalogue")
	}

	st := services.From(r).Store
	user := models.CurrentUser(r)
	now := date.Now(r)

	count, stories, err := st.SubscriptionCounts(r, user.ID, now)
	if err != nil {
		return web.Fail(err)
	}
	sources, err := st.MySources(r, user.ID, filter.Q, now)
	if err != nil {
		return web.Fail(err)
	}
	popular, err := st.SuggestedSources(r, user.ID, now, 2)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Sources/Index", inertia.Props{
		"q": filter.Q, "count": count, "storiesThisWeek": stories, "sources": sources, "popular": popular,
	})
}
