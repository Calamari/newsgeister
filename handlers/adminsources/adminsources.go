// Package adminsources shows the sources and their fetch health to admins.
package adminsources

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/models"
	"app/services"
	"app/stream"
)

const latestItems = 100

// failedPerPage is the length of a page of the source's failed items.
const failedPerPage = 20

// window is how far back the item counts reach.
const window = 7 * 24 * time.Hour

func Index(r *web.Request) *web.Response {
	now := date.Now(r)
	sources, err := services.From(r).Store.SourceSummaries(r, now.Add(-window), now.Add(-24*time.Hour))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Sources/Index", inertia.Props{
		"sources":    sources,
		"windowDays": int(window.Hours() / 24),
		"now":        now,
	})
}

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("source")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	now := date.Now(r)
	st := services.From(r).Store
	source, err := st.SourceSummary(r, id, now.Add(-window), now.Add(-24*time.Hour))
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	items, err := st.LatestItems(r, id, latestItems)
	if err != nil {
		return web.Fail(err)
	}
	page := r.PageNamed("failed", failedPerPage)
	failed, total, err := st.FailedItems(r, id, page.Size, page.Offset())
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Sources/Show", inertia.Props{
		"source":     source,
		"items":      items,
		"failed":     pagination.New(failed, total, page).WithQueryString(),
		"windowDays": int(window.Hours() / 24),
		"now":        now,
	})
}

// Change is the admin's switch for a source's pictures. Without the
// field the switch stays as it is.
type Change struct {
	ShowImages *bool `json:"show_images"`
}

// Update turns a source's pictures on or off. Off, its tiles draw their
// generated covers at once, no new picture is fetched, and the daily
// purge deletes the stored ones.
func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("source")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Change]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.From(r).Store
	if form.ShowImages == nil {
		if _, found, err := st.ShowImages(r, id); err != nil || !found {
			return failOrNotFound(err)
		}
		return web.Back()
	}
	show := *form.ShowImages
	found, err := st.SetShowImages(r, id, show)
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	slog.InfoContext(r, "An admin changed a source's pictures.",
		"admin", models.CurrentUser(r).Handle, "source", id, "show_images", show)
	if show {
		inertia.Flash(r, "toast", "Pictures on: new stories of this source get their picture.")
	} else {
		inertia.Flash(r, "toast", "Pictures off: this source's stories show the generated cover.")
	}

	return web.Back()
}

// Selection is the sources an admin ticked in the list, for a bulk action.
type Selection struct {
	Sources []int64 `json:"sources"`
}

// MaxSelection is how many sources one bulk action takes.
const MaxSelection = 500

func (f *Selection) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Sources, rule.Required, rule.Max(MaxSelection)))
}

// Destroy deletes the selected sources with their items and their people's
// subscriptions; those people's streams are ranked afresh.
func Destroy(r *web.Request) *web.Response {
	form, err := r.Validate[Selection]()
	if err != nil {
		return web.Fail(err)
	}
	var (
		deleted int64
		readers []int64
	)
	err = db.Transaction(r, func(ctx context.Context) error {
		deleted, readers, err = services.From(ctx).Store.DeleteSources(ctx, form.Sources)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	for _, user := range readers {
		if err := stream.Forget(r, user); err != nil {
			return web.Fail(err)
		}
	}

	slog.InfoContext(r, "An admin deleted sources.",
		"admin", models.CurrentUser(r).Handle, "sources", form.Sources, "deleted", deleted, "readers", len(readers))
	if deleted == 1 {
		inertia.Flash(r, "toast", "Deleted 1 source.")
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Deleted %d sources.", deleted))
	}

	return web.RedirectRoute("admin.sources.index")
}

func failOrNotFound(err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}

	return web.Abort(http.StatusNotFound)
}
