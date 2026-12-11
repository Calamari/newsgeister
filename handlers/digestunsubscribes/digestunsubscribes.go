// Package digestunsubscribes turns the morning digest off from the email.
// The link opens a page with a button (GET changes nothing, so link
// scanners can't unsubscribe anyone); the button, and a mail client's
// RFC 8058 one-click request, POST. The code is signed per person with the
// digest's own key, so the POST needs no CSRF token and works signed out.
// The page speaks the person's summary language (English or German).
//
// Each code may be used 10 times a minute: one-click POSTs come from a
// mail provider's shared servers, so a limit per client address would
// refuse people who share one; the route's limit per address (600 a
// minute) is only against floods.
package digestunsubscribes

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/digest"
	"app/models"
)

var perCode = rate.PerMinute(10)

func Show(r *web.Request) *web.Response {
	code := r.PathValue("code")
	userID, ok := digest.Keys(r).ParseUnsubscribeCode(code)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	if _, err := rate.Attempt(r, "digest-unsubscribe|code:"+code, perCode); err != nil {
		return web.Fail(err)
	}
	language, err := languageOf(r, userID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("DigestUnsubscribes/Show", inertia.Props{"code": code, "done": false, "language": language}).
		WithHeader("X-Robots-Tag", "noindex")
}

func Store(r *web.Request) *web.Response {
	code := r.PathValue("code")
	userID, ok := digest.Keys(r).ParseUnsubscribeCode(code)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	if _, err := rate.Attempt(r, "digest-unsubscribe|code:"+code, perCode); err != nil {
		return web.Fail(err)
	}
	if err := digest.Unsubscribe(r, userID); err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("X-Inertia") == "" {
		// A mail client's one-click request: it only reads the status.
		return web.Text("The morning digest is off.")
	}
	language, err := languageOf(r, userID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("DigestUnsubscribes/Show", inertia.Props{"code": code, "done": true, "language": language}).
		WithHeader("X-Robots-Tag", "noindex")
}

// languageOf is the person's summary language, the digest's; English for
// a person who is gone.
func languageOf(ctx context.Context, userID int64) (string, error) {
	user, err := model.Find[models.User](ctx, userID)
	if db.IsNotFound(err) {
		return "en", nil
	}
	if err != nil {
		return "", err
	}
	if language := user.StreamSettings().SummaryLanguage; language == "de" {
		return language, nil
	}

	return "en", nil
}
