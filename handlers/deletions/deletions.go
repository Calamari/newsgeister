// Package deletions deletes a person's account from Settings: they type
// their handle and enter their password, or, without a password (signed
// up with a provider), confirm with a link sent to their address. Then
// privacy.RequestDeletion signs them out everywhere and deletes the
// account right away.
package deletions

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/mail"
	"go.laravel.com/rate"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/legal"
	"app/models"
	"app/notices"
	"app/privacy"
)

// LinkLifetime is how long the confirmation link for an account without
// a password works.
const LinkLifetime = time.Hour

type Deletion struct {
	Handle   string `json:"handle"`
	Password string `json:"password"`
}

func (f *Deletion) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Handle, rule.Required, rule.Max(64)))
}

// Store checks the handle and the password and deletes the account, or,
// without a password, emails the confirmation link.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Deletion]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	if !strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(form.Handle), "@"), user.Handle) {
		return web.Invalid("handle", "Type your handle, "+user.Handle+", to confirm.")
	}
	if user.Password != nil {
		if !hash.Check(form.Password, user.AuthPassword()) {
			return web.Invalid("password", "That isn't your password.")
		}
		return deleteNow(r, user)
	}

	// Three links a day: the link goes to the person's own address only.
	_, err = rate.Attempt(r, fmt.Sprintf("deletion-links:%d", user.ID), rate.PerDay(3))
	if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		return web.Fail(tooMany.On("handle", "We sent you a few links already. Try again in :seconds seconds."))
	} else if err != nil {
		return web.Fail(err)
	}
	link, err := urls.TemporarySignedRoute(r, "deletions.confirmation", LinkLifetime, "user", user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if err := mail.To(user).OnQueue("mail").Queue(r, confirmEmail(legal.Lang(r), link)); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "We've sent a link to your email address. Open it within an hour to delete your account.", "Wir haben einen Link an deine E-Mail-Adresse geschickt. Öffne ihn innerhalb einer Stunde, um dein Konto zu löschen."))

	return web.RedirectRoute("settings.show")
}

// Confirm shows the page the emailed link opens: one button that deletes.
func Confirm(r *web.Request) *web.Response {
	if !own(r) {
		return web.Abort(http.StatusNotFound)
	}

	return inertia.Render("Settings/ConfirmDeletion", inertia.Props{"action": r.URL.RequestURI()})
}

// Destroy deletes the account from the confirmation page (signed too).
func Destroy(r *web.Request) *web.Response {
	if !own(r) {
		return web.Abort(http.StatusNotFound)
	}

	return deleteNow(r, models.CurrentUser(r))
}

func own(r *web.Request) bool {
	id, err := r.PathInt("user")
	user := models.CurrentUser(r)

	return err == nil && user != nil && user.ID == id
}

func deleteNow(r *web.Request, user *models.User) *web.Response {
	if err := privacy.RequestDeletion(r, user, legal.Lang(r)); err != nil {
		return web.Fail(err)
	}
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Your account is deleted. We sent a confirmation to your email address.",
		"Dein Konto ist gelöscht. Wir haben dir eine Bestätigung per E-Mail geschickt."))

	return web.RedirectRoute("welcome")
}

func confirmEmail(lang, link string) notices.Email {
	p := func(en, de string) string { return notices.Pick(lang, en, de) }

	return notices.Email{
		Language: lang,
		Subject:  p("Confirm deleting your NewsGeister account", "Bestätige das Löschen deines NewsGeister-Kontos"),
		Heading:  p("Delete your account?", "Dein Konto löschen?"),
		Lines: []string{p(
			"You asked to delete your NewsGeister account. Open the link within an hour, signed in, and confirm. "+
				"Everything in your account is deleted then, and that can't be undone.",
			"Du möchtest dein NewsGeister-Konto löschen. Öffne den Link innerhalb einer Stunde, angemeldet, und bestätige. "+
				"Dann wird alles in deinem Konto gelöscht, und das lässt sich nicht rückgängig machen.")},
		Button: p("Confirm deletion", "Löschen bestätigen"),
		URL:    link,
		After:  []string{p("Didn't ask for this? Ignore this email; nothing happens.", "Du hast das nicht angefordert? Ignoriere diese E-Mail; es passiert nichts.")},
	}
}
