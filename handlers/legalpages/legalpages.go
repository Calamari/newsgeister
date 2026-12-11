// Package legalpages shows the Impressum, the privacy policy and the terms,
// to everyone, in the guest pages' language.
package legalpages

import (
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/legal"
	applegal "app/legal"
)

func Show(r *web.Request) *web.Response {
	name := strings.TrimPrefix(r.URL.Path, "/")
	lang := applegal.Lang(r)
	html, err := applegal.Render(r, lang, name)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Legal/Show", inertia.Props{
		"page":    name,
		"title":   applegal.Title(lang, name),
		"html":    html,
		"version": legal.CurrentTerms.Version,
	})
}
