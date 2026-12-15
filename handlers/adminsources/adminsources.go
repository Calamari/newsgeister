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

	"app/internal/domain"
	"app/internal/ingest"
	"app/legal"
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

	expansions, err := st.SourceExpansionRuns(r, id, 10)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Sources/Show", inertia.Props{
		"expansions": expansions,
		"source":     source,
		"items":      items,
		"failed":     pagination.New(failed, total, page).WithQueryString(),
		"windowDays": int(window.Hours() / 24),
		"now":        now,
	})
}

// Change is the admin's switch for a source's pictures, whether it is a
// digest, or its catalogue category (noCategory clears it). Without a
// field it stays as it is.
type Change struct {
	ShowImages *bool `json:"show_images"`
	// IsDigest marks the source's entries as newsletter issues that
	// expanders turn into their linked articles (ADR 0012).
	IsDigest *bool   `json:"is_digest"`
	Category *string `json:"category"`
}

func (f *Change) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Category, rule.In(categories()...)))
}

// noCategory clears a source's category; an empty string would arrive as
// no field at all.
const noCategory = "none"

func categories() []string {
	list := []string{noCategory}
	for _, c := range domain.SourceCategories {
		list = append(list, string(c))
	}

	return list
}

// Update turns a source's pictures on or off, or sets its category. Off,
// its tiles draw their generated covers at once, no new picture is
// fetched, and the daily purge deletes the stored ones.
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
	if form.Category != nil {
		category := domain.SourceCategory(*form.Category)
		if *form.Category == noCategory {
			category = ""
		}
		found, err := st.SetCategory(r, id, category)
		if err != nil || !found {
			return failOrNotFound(err)
		}
		slog.InfoContext(r, "An admin changed a source's category.",
			"admin", models.CurrentUser(r).Handle, "source", id, "category", string(category))
		inertia.Flash(r, "toast", legal.Pick(r, "Category saved.", "Kategorie gespeichert."))
		if form.IsDigest == nil && form.ShowImages == nil {
			return web.Back()
		}
	}
	if form.IsDigest != nil {
		found, err := st.SetDigest(r, id, *form.IsDigest)
		if err != nil || !found {
			return failOrNotFound(err)
		}
		slog.InfoContext(r, "An admin changed whether a source is a digest.",
			"admin", models.CurrentUser(r).Handle, "source", id, "is_digest", *form.IsDigest)
		if *form.IsDigest {
			inertia.Flash(r, "toast", legal.Pick(r, "Digest: new entries are expanded into their linked articles; an entry no expander matches fails.", "Digest: Neue Einträge werden in ihre verlinkten Artikel aufgeteilt; ein Eintrag, zu dem kein Expander passt, schlägt fehl."))
		} else {
			inertia.Flash(r, "toast", legal.Pick(r, "No longer a digest: entries no expander matches are read as articles again.", "Kein Digest mehr: Einträge, zu denen kein Expander passt, werden wieder als Artikel gelesen."))
		}
		if form.ShowImages == nil {
			return web.Back()
		}
	}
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
		inertia.Flash(r, "toast", legal.Pick(r, "Pictures on: new stories of this source get their picture.", "Bilder an: Neue Artikel dieser Quelle bekommen ihr Bild."))
	} else {
		inertia.Flash(r, "toast", legal.Pick(r, "Pictures off: this source's stories show the generated cover.", "Bilder aus: Die Artikel dieser Quelle zeigen das erzeugte Titelbild."))
	}

	return web.Back()
}

// Selection is the sources an admin ticked in the list, for a bulk action.
type Selection struct {
	Sources []int64 `json:"sources"`
}

// MaxSelection is how many sources one bulk action takes. Delete runs a
// transaction per source, each deleting all the source's items.
const MaxSelection = 100

func (f *Selection) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Sources, rule.Required, rule.Max(MaxSelection)))
}

// Destroy deletes the selected sources, each in a transaction of its own,
// with their items and their people's subscriptions; those people's
// streams are ranked afresh.
func Destroy(r *web.Request) *web.Response {
	form, err := r.Validate[Selection]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.From(r).Store
	deleted, stale := 0, map[int64]bool{}
	for _, id := range form.Sources {
		var (
			found   bool
			readers []int64
		)
		err := db.Transaction(r, func(ctx context.Context) error {
			var err error
			found, readers, err = st.DeleteSource(ctx, id)
			return err
		})
		if err != nil {
			slog.ErrorContext(r, "Deleting a source failed.", "admin", models.CurrentUser(r).Handle, "source", id, "error", err)
			inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Deleted %s; source %d couldn’t be deleted (see the log).", sources(deleted), id), fmt.Sprintf("%s gelöscht; Quelle %d ließ sich nicht löschen (siehe Log).", sourcesDE(deleted), id)))
			return web.RedirectRoute("admin.sources.index")
		}
		if found {
			deleted++
			slog.InfoContext(r, "An admin deleted a source.",
				"admin", models.CurrentUser(r).Handle, "source", id, "readers", len(readers))
		}
		for _, user := range readers {
			stale[user] = true
		}
	}
	// The sources are gone either way; a stream that isn't ranked afresh
	// just shows a removed story until the visit ends.
	for user := range stale {
		if err := stream.Forget(r, user); err != nil {
			slog.WarnContext(r, "A reader's stream wasn't ranked afresh after a source was deleted.", "user", user, "error", err)
		}
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Deleted "+sources(deleted)+".", sourcesDE(deleted)+" gelöscht."))

	return web.RedirectRoute("admin.sources.index")
}

func sources(n int) string {
	if n == 1 {
		return "1 source"
	}

	return fmt.Sprintf("%d sources", n)
}

func sourcesDE(n int) string {
	if n == 1 {
		return "1 Quelle"
	}

	return fmt.Sprintf("%d Quellen", n)
}

func failOrNotFound(err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}

	return web.Abort(http.StatusNotFound)
}
