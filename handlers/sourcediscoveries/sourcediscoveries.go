// Package sourcediscoveries is "Add a source": a person pastes an address, a
// job looks at it, and the page shows the feeds found with their latest
// stories, scored.
package sourcediscoveries

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/internal/store"
	"app/jobs"
	"app/legal"
	"app/models"
	"app/services"
)

// Each discovery makes requests to someone else's site on the person's
// behalf, so they are limited per person.
var discoveryLimits = []rate.Limit{rate.PerMinute(5), rate.PerHour(30)}

type Address struct {
	URL string `json:"url"`
}

func (f *Address) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.URL, rule.Required, rule.Max(2000)))
}

type Filter struct {
	Discovery int64 `json:"discovery"`
}

func (f *Filter) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Discovery, rule.Min(int64(0))))
}

func Create(r *web.Request) *web.Response {
	filter, err := r.Query[Filter]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.From(r).Store
	user := models.CurrentUser(r)
	now := date.Now(r)

	props := inertia.Props{"discovery": nil, "preview": []store.PreviewItem{}, "limits": user.StreamSettings()}
	if filter.Discovery > 0 {
		d, err := st.Discovery(r, filter.Discovery)
		if errors.Is(err, ingest.ErrNotFound) || (err == nil && d.UserID != user.ID) {
			return web.Abort(http.StatusNotFound)
		}
		if err != nil {
			return web.Fail(err)
		}
		d.Error = legal.Translate(r, d.Error)
		props["discovery"] = d

		ids := make([]int64, len(d.Options))
		for i, o := range d.Options {
			ids[i] = o.SourceID
		}
		if props["preview"], err = st.PreviewItems(r, ids, 3); err != nil {
			return web.Fail(err)
		}
	}

	if props["catalogue"], err = st.PopularSources(r, user.ID, now, 30); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Sources/Add", props)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Address]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)

	if _, err := rate.Attempt(r, "discoveries:"+strconv.FormatInt(user.ID, 10), discoveryLimits[0], discoveryLimits[1:]...); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("url", "You have checked many addresses in a short time. Please wait a little."))
		}
		return web.Fail(err)
	}

	st := services.From(r).Store
	id, err := st.CreateDiscovery(r, user.ID, webAddress(form.URL))
	if err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, jobs.DiscoverSource{DiscoveryID: id}); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/sources/add?discovery=" + strconv.FormatInt(id, 10))
}

// webAddress adds https:// to an address typed without a scheme.
func webAddress(typed string) string {
	typed = strings.TrimSpace(typed)
	if !strings.Contains(typed, "://") {
		return "https://" + typed
	}

	return typed
}
