// Package socialconfirmations has a person without a password sign in with
// their provider again, which changing their email needs.
package socialconfirmations

import (
	"net/http"

	"go.laravel.com/auth/social"
	"go.laravel.com/web"

	"app/accounts"
	"app/models"
)

// Create sends the person to their provider; sociallogin.Callback records
// the confirmation when the same profile comes back.
func Create(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user.Provider == nil {
		return web.Abort(http.StatusNotFound)
	}
	r.Session().Put(accounts.SocialConfirmingKey, true)

	return social.Redirect(r, *user.Provider)
}
