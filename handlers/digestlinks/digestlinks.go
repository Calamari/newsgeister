// Package digestlinks serves the story links of the morning digest email.
// A link is signed for one person and story and works for 14 days, signed
// in or out: it records an open for that person (meta.from = digest) and
// sends them to the article. A forged link finds nothing; an expired one,
// or one opened while someone else is signed in, still leads to the
// article but records nothing.
package digestlinks

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/digest"
	"app/internal/store"
	"app/models"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	link, ok := digest.Keys(r).ParseToken(r.PathValue("token"))
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	st := services.From(r).Store
	url, ok, err := st.ArticleURL(r, link.ItemID)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	now := date.Now(r)
	someoneElse := false
	if user := models.CurrentUser(r); user != nil && user.ID != link.UserID {
		someoneElse = true
	}
	if now.Before(link.Expires) && !someoneElse {
		err := st.RecordEvents(r, []store.Event{{
			UserID: link.UserID, ItemID: link.ItemID, Kind: store.EventOpen, At: now, Meta: map[string]any{"from": "digest"},
		}})
		if err != nil {
			return web.Fail(err)
		}
	}

	return web.Redirect(url).WithHeader("Referrer-Policy", "no-referrer").WithHeader("X-Robots-Tag", "noindex")
}
