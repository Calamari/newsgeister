// Package events takes the impressions the stream batches up: the stories a
// person had on screen for at least a second.
package events

import (
	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
	"app/stream"
)

// MaxBatch is the most impressions one request may carry.
const MaxBatch = 100

type Batch struct {
	Impressions []int64 `json:"impressions"`
}

func (f *Batch) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Impressions, rule.Required, rule.Max(MaxBatch)))
}

func Store(r *web.Request) *web.Response {
	batch, err := r.Validate[Batch]()
	if err != nil {
		return web.Fail(err)
	}
	st, user, now := services.From(r).Store, models.CurrentUser(r), date.Now(r)
	ids, err := st.VisibleItems(r, user.ID, batch.Impressions)
	if err != nil {
		return web.Fail(err)
	}

	events := make([]store.Event, len(ids))
	for i, id := range ids {
		events[i] = store.Event{UserID: user.ID, ItemID: id, Kind: store.EventImpression, At: now}
	}
	if err := st.RecordEvents(r, events); err != nil {
		return web.Fail(err)
	}
	stream.Touch(r)

	return web.NoContent()
}
