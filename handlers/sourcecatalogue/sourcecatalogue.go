// Package sourcecatalogue lists the catalogue: the sources others read
// here, to add to one's own.
package sourcecatalogue

import (
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

// size caps the list; search narrows it.
const size = 100

type Filter struct {
	Q string `json:"q"`
}

func (f *Filter) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Q, rule.Max(200)))
}

func Index(r *web.Request) *web.Response {
	filter, err := r.Query[Filter]()
	if err != nil {
		return web.Fail(err)
	}

	sources, err := services.From(r).Store.Catalogue(r, models.CurrentUser(r).ID, filter.Q, date.Now(r), size)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Sources/Catalogue", inertia.Props{"q": filter.Q, "sources": sources})
}
