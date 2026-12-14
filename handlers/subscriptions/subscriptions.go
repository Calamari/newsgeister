// Package subscriptions adds sources to a person's sources, pauses them and
// removes them.
package subscriptions

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
	"app/stream"
)

const maxTopics = 10

type NewSubscription struct {
	SourceID int64  `json:"sourceId"`
	Mode     string `json:"mode"`
	// Topics is a comma-separated list, as typed.
	Topics string `json:"topics"`
}

func (f *NewSubscription) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.SourceID, rule.Required),
		rule.Field(&f.Mode, rule.In("", store.ModeFilter, store.ModeStrongOnly)),
		rule.Field(&f.Topics, rule.Max(300)),
	)
}

// Topics splits a typed list of topics, lowercased and without repeats.
func Topics(typed string) []string {
	topics := []string{}
	for _, t := range strings.Split(typed, ",") {
		t = strings.ToLower(strings.Join(strings.Fields(t), " "))
		if t == "" || len(t) > 40 || slices.Contains(topics, t) {
			continue
		}
		topics = append(topics, t)
		if len(topics) == maxTopics {
			break
		}
	}

	return topics
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[NewSubscription]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Mode == "" {
		form.Mode = store.ModeFilter
	}
	user := models.CurrentUser(r)
	st := services.From(r).Store

	err = st.Subscribe(r, user.ID, form.SourceID, form.Mode, Topics(form.Topics))
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	if err := stream.Forget(r, user.ID); err != nil {
		return web.Fail(err)
	}

	source, err := st.SourceRowFor(r, user.ID, form.SourceID, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, source.Title+" is in your sources. Its stories appear in your stream as they arrive.", source.Title+" ist jetzt in deinen Quellen. Ihre Artikel erscheinen in deinem Stream, sobald sie eintreffen."))

	return web.RedirectRoute("sources.index")
}

type Change struct {
	Paused bool `json:"paused"`
}

func (f *Change) Rules() validation.Rules {
	return validation.For(f)
}

func Update(r *web.Request) *web.Response {
	sourceID, err := r.PathInt("source")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Change]()
	if err != nil {
		return web.Fail(err)
	}

	userID := models.CurrentUser(r).ID
	err = services.From(r).Store.PauseSubscription(r, userID, sourceID, form.Paused)
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err == nil {
		err = stream.Forget(r, userID)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	sourceID, err := r.PathInt("source")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	userID := models.CurrentUser(r).ID
	err = services.From(r).Store.Unsubscribe(r, userID, sourceID)
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err == nil {
		err = stream.Forget(r, userID)
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Removed from your sources.", "Aus deinen Quellen entfernt."))

	return web.Back()
}
