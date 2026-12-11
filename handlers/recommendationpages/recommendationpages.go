// Package recommendationpages shows a person's page of recommendations,
// /@handle/recommends. It works signed out and shows public
// recommendations only (title, source, date, link, note, signals); friends
// and recipients signed in see the full tile and the comments. It is never
// indexed.
package recommendationpages

import (
	"net/http"
	"regexp"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/models"
	"app/services"
	"app/social"
)

var path = regexp.MustCompile(`^/@([A-Za-z0-9_]{1,40})/recommends$`)

// Handle returns the handle in a page's path, /@handle/recommends.
func Handle(urlPath string) (string, bool) {
	m := path.FindStringSubmatch(urlPath)
	if m == nil {
		return "", false
	}

	return domain.NormalizeHandle(m[1]), true
}

// URL is the path of the person's page.
func URL(handle string) string {
	return "/@" + handle + "/recommends"
}

// PerPage is how many recommendations a page shows, and LastPage the
// page numbers are clamped to.
const (
	PerPage  = 20
	LastPage = 1000
)

func Show(r *web.Request) *web.Response {
	handle, ok := Handle(r.URL.Path)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	page := domain.PageNumber(r.URL.Query().Get("page"), LastPage)
	st := services.From(r).Store
	user := models.CurrentUser(r)
	var viewer int64
	if user != nil {
		viewer = user.ID
	}

	owner, found, err := st.UserIDByHandle(r, handle)
	if err != nil {
		return web.Fail(err)
	}
	var rel policy.Relation
	if found {
		if rel, err = st.Relation(r, viewer, owner); err != nil {
			return web.Fail(err)
		}
	}
	if !social.Allow(r, found && policy.SeePublicPage(rel)) {
		return web.Abort(http.StatusNotFound)
	}
	// Across a block, the page as someone signed out sees it.
	view := policy.PublicView(rel)
	cardsFor := user
	if view.Anonymous() {
		cardsFor = nil
	}

	rows, err := st.PersonsRecommendations(r, view.Viewer, owner, PerPage+1, (page-1)*PerPage)
	if err != nil {
		return web.Fail(err)
	}
	more := len(rows) > PerPage && page < LastPage
	rows = rows[:min(len(rows), PerPage)]
	cards, err := social.Cards(r, cardsFor, rows, social.ListPage)
	if err != nil {
		return web.Fail(err)
	}
	publicCount, err := st.CountPublicRecommendations(r, owner)
	if err != nil {
		return web.Fail(err)
	}

	props := inertia.Props{
		"handle":      handle,
		"cards":       cards,
		"page":        page,
		"more":        more,
		"publicCount": publicCount,
		"self":        rel.Self(),
		"friends":     view.Friends,
		"signedIn":    user != nil,
		// The viewer's own side of a block: they may undo theirs. Being
		// blocked shows nothing; the page looks as it does to a stranger.
		"blocking": rel.Blocking && !rel.Self(),
		"hidden":   rel.Hidden(),
	}

	return inertia.Render("Recommendations/Show", props).WithHeader("X-Robots-Tag", "noindex, nofollow")
}
