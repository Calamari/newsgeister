// Package itemopens records that a person opened a story, then sends them
// to the article.
package itemopens

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("item")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	st := services.From(r).Store
	url, ok, err := st.ItemURL(r, models.CurrentUser(r).ID, id)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	err = st.RecordEvents(r, []store.Event{{
		UserID: models.CurrentUser(r).ID, ItemID: id, Kind: store.EventOpen, At: date.Now(r),
	}})
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(url)
}
