// Package devmail previews the morning digest email in the browser, for the
// signed-in person with their real stories (local environment only). It
// records nothing: no digest row, no impressions.
//
//	/dev/mail/digest                 the HTML part
//	/dev/mail/digest?format=text     the text part
//	/dev/mail/digest?language=de     in another summary language
package devmail

import (
	"go.laravel.com/date"
	"go.laravel.com/mail"
	"go.laravel.com/web"

	"app/digest"
	"app/models"
)

func Digest(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	email, ok, err := digest.Preview(r, user, r.URL.Query().Get("language"), date.Now(r))
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Text("Nothing new since your last digest: no email would go out now.")
	}
	rendered, err := mail.Render(r, email)
	if err != nil {
		return web.Fail(err)
	}
	if r.URL.Query().Get("format") == "text" {
		return web.Text("Subject: " + rendered.Subject + "\n\n" + rendered.Text)
	}

	return web.HTML(rendered.HTML)
}
