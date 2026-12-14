// Package sources lists a person's sources and the catalogue.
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

// catalogueSize caps the catalogue tab; search narrows it.
const catalogueSize = 100

type Filter struct {
	Tab string `json:"tab"`
	Q   string `json:"q"`
}

func (f *Filter) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Tab, rule.In("", "mine", "catalogue")),
		rule.Field(&f.Q, rule.Max(200)),
	)
}

func Index(r *web.Request) *web.Response {
	filter, err := r.Query[Filter]()
	if err != nil {
		return web.Fail(err)
	}
	if filter.Tab == "" {
		filter.Tab = "mine"
	}

	st := services.From(r).Store
	user := models.CurrentUser(r)
	now := date.Now(r)

	count, stories, err := st.SubscriptionCounts(r, user.ID, now)
	if err != nil {
		return web.Fail(err)
	}

	props := inertia.Props{"tab": filter.Tab, "q": filter.Q, "count": count, "storiesThisWeek": stories}
	if filter.Tab == "catalogue" {
		props["sources"], err = st.Catalogue(r, user.ID, filter.Q, now, catalogueSize)
	} else {
		props["sources"], err = st.MySources(r, user.ID, filter.Q, now)
	}
	if err != nil {
		return web.Fail(err)
	}
	if props["popular"], err = st.SuggestedSources(r, user.ID, now, 2); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Sources/Index", props)
}
