// Package termsacceptances records that the signed-in person accepts the
// current terms (the banner after a new version).
package termsacceptances

import (
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/legal"
	applegal "app/legal"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if _, err := db.Exec(r, `update users set terms_version = $2, terms_accepted_at = $3 where id = $1`,
		user.ID, legal.CurrentTerms.Version, date.Now(r)); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", applegal.Pick(r, "Thanks. You accepted the new terms.", "Danke. Du hast die neuen Nutzungsbedingungen akzeptiert."))

	return web.Back()
}
