// Package saves keeps stories for later: the Saved view lists them.
package saves

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
)

func Update(r *web.Request) *web.Response {
	return save(r, true)
}

func Destroy(r *web.Request) *web.Response {
	return save(r, false)
}

func save(r *web.Request, saved bool) *web.Response {
	id, err := r.PathInt("item")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	st, user := services.From(r).Store, models.CurrentUser(r)
	if ok, err := st.ItemVisible(r, user.ID, id); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(http.StatusNotFound)
	}

	changed, err := st.SetSaved(r, user.ID, id, saved)
	if err != nil {
		return web.Fail(err)
	}
	if changed {
		kind := store.EventUnsave
		if saved {
			kind = store.EventSave
		}
		err := st.RecordEvents(r, []store.Event{{UserID: user.ID, ItemID: id, Kind: kind, At: date.Now(r)}})
		if err != nil {
			return web.Fail(err)
		}
	}

	return web.NoContent()
}
