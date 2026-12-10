// Package admin protects the admin pages until phase 3 brings admin users.
package admin

import (
	"crypto/subtle"
	"net/http"

	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/services"
)

// failedLogins is how many wrong credentials one address may send before it
// has to wait.
var failedLogins = rate.PerMinute(5)

// BasicAuth admits requests with the ADMIN_USER / ADMIN_PASSWORD credentials.
// Without both settings the admin area doesn't exist: every request gets a
// 404. Wrong credentials count against the client's address, and after five
// in a minute it gets a 429. Our own code because the framework has no Basic
// auth middleware.
type BasicAuth struct{}

func (BasicAuth) Handle(r *web.Request, next web.Next) *web.Response {
	creds := services.From(r).Admin
	if creds.User == "" || creds.Password == "" {
		return web.Abort(http.StatusNotFound)
	}

	key := "admin-basic-auth:" + r.IP()
	if _, err := rate.Check(r, key, failedLogins); err != nil {
		return web.Fail(err)
	}

	user, password, ok := r.BasicAuth()
	if !ok {
		return askForCredentials()
	}
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(creds.User)) == 1
	passwordOK := subtle.ConstantTimeCompare([]byte(password), []byte(creds.Password)) == 1
	if !userOK || !passwordOK {
		if err := rate.Hit(r, key, failedLogins); err != nil {
			return web.Fail(err)
		}
		return askForCredentials()
	}

	return next(r)
}

func askForCredentials() *web.Response {
	return web.Text("Authentication required.").
		WithStatus(http.StatusUnauthorized).
		WithHeader("WWW-Authenticate", `Basic realm="NewsGeister admin", charset="UTF-8"`)
}
