// Package locales switches the language of the guest pages: it sets the
// locale cookie and goes back.
package locales

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/legal"
	applegal "app/legal"
)

type Choice struct {
	Locale string `json:"locale"`
}

func (f *Choice) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Locale, rule.Required, rule.In(legal.Languages...)))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Choice]()
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().WithCookie(applegal.LocaleCookie(form.Locale))
}
