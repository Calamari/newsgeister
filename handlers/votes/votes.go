// Package votes takes a person's like or dislike of a story, which updates
// their taste.
package votes

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/store"
	"app/jobs"
	"app/models"
	"app/services"
)

type Vote struct {
	// Value is 1 for a like, -1 for a dislike and 0 to take the vote back.
	Value int `json:"value"`
}

func (f *Vote) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Value, rule.In(-1, 0, 1)))
}

func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("item")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Vote]()
	if err != nil {
		return web.Fail(err)
	}
	st, user := services.From(r).Store, models.CurrentUser(r)
	if ok, err := st.ItemVisible(r, user.ID, id); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(http.StatusNotFound)
	}

	if err := st.SetVote(r, user.ID, id, form.Value); err != nil {
		return web.Fail(err)
	}
	err = st.RecordEvents(r, []store.Event{{
		UserID: user.ID, ItemID: id, Kind: store.EventVote, At: date.Now(r), Meta: map[string]any{"value": form.Value},
	}})
	if err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, jobs.UpdateTaste{UserID: user.ID}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
