// Package notices shows the notice form (Art. 16 DSA), /reports/new, for
// any page on NewsGeister, signed in or out. It reads nobody's data: the
// form posts to package reports, which asks the social policy.
package notices

import (
	"fmt"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/reports"
	"app/models"
)

// Create shows the notice form; the location comes from the link that
// opened it (the footer passes the page the person was on).
func Create(r *web.Request) *web.Response {
	q := r.URL.Query()
	location := q.Get("location")
	if !reports.OnSite(r, location) {
		location = ""
	}
	var recommendation, comment int64
	_, _ = fmt.Sscan(q.Get("recommendation"), &recommendation)
	_, _ = fmt.Sscan(q.Get("comment"), &comment)

	return inertia.Render("Reports/New", inertia.Props{
		"location":         location,
		"recommendationId": recommendation,
		"commentId":        comment,
		"signedIn":         models.CurrentUser(r) != nil,
	})
}
