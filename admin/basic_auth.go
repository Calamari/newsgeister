// Package admin protects the admin pages until phase 3 brings admin users.
package admin

import (
	"crypto/subtle"
	"net/http"

	"go.laravel.com/web"

	"app/services"
)

// BasicAuth admits requests with the ADMIN_USER / ADMIN_PASSWORD credentials.
// Without both settings the admin area doesn't exist: every request gets a
// 404. Our own code because the framework has no Basic auth middleware.
type BasicAuth struct{}

func (BasicAuth) Handle(r *web.Request, next web.Next) *web.Response {
	creds := services.From(r).Admin
	if creds.User == "" || creds.Password == "" {
		return web.Abort(http.StatusNotFound)
	}

	user, password, ok := r.BasicAuth()
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(creds.User)) == 1
	passwordOK := subtle.ConstantTimeCompare([]byte(password), []byte(creds.Password)) == 1
	if !ok || !userOK || !passwordOK {
		return web.Text("Authentication required.").
			WithStatus(http.StatusUnauthorized).
			WithHeader("WWW-Authenticate", `Basic realm="NewsGeister admin", charset="UTF-8"`)
	}

	return next(r)
}
