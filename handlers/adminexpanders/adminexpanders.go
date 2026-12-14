// Package adminexpanders lets admins manage expanders: the scripts that
// turn a digest's entries (a newsletter issue such as TLDR) into their
// linked articles (ADR 0012, docs/how-to/expanders.md).
package adminexpanders

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/expanders"
	"app/internal/domain"
	"app/internal/ingest"
	"app/internal/ingest/expand"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	st := services.From(r).Store
	list, err := st.ExpanderSummaries(r)
	if err != nil {
		return web.Fail(err)
	}
	sources, err := st.SourceSummaries(r, date.Now(r), date.Now(r))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Expanders/Index", inertia.Props{
		"expanders": list,
		"sources":   options(sources),
		"now":       date.Now(r),
	})
}

// SourceOption is a source an expander can be limited to.
type SourceOption struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	IsDigest bool   `json:"isDigest"`
}

func options(sources []store.SourceSummary) []SourceOption {
	list := make([]SourceOption, 0, len(sources))
	for _, s := range sources {
		list = append(list, SourceOption{ID: s.ID, Title: cmpOr(s.Title, s.URL), IsDigest: s.IsDigest})
	}

	return list
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// Settings are an expander's fields beside its script.
type Settings struct {
	Name          string  `json:"name"`
	URLPattern    string  `json:"url_pattern"`
	Sources       []int64 `json:"sources"`
	Input         string  `json:"input"`
	AllowSameSite bool    `json:"allow_same_site"`
}

func (f *Settings) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.URLPattern, rule.Required, rule.Max(500)),
		rule.Field(&f.Sources, rule.Max(100)),
		rule.Field(&f.Input, rule.In("", string(domain.InputPage), string(domain.InputEntry))),
	)
}

// settings checks the pattern and returns the store's form of f.
func (f *Settings) settings() (store.ExpanderSettings, *web.Response) {
	if _, err := ingest.ExpanderPattern(f.URLPattern); err != nil {
		return store.ExpanderSettings{}, web.Invalid("url_pattern", "A pattern starts with the site's host, such as tldr.tech/tech/.")
	}
	input := domain.ExpanderInput(cmpOr(f.Input, string(domain.InputPage)))
	sources := slices.Compact(slices.Sorted(slices.Values(f.Sources)))

	return store.ExpanderSettings{
		Name:          strings.TrimSpace(f.Name),
		URLPattern:    strings.TrimSpace(f.URLPattern),
		SourceIDs:     sources,
		Input:         input,
		AllowSameSite: f.AllowSameSite,
	}, nil
}

// Store creates an expander with the worked example as its first draft.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Settings]()
	if err != nil {
		return web.Fail(err)
	}
	settings, invalid := form.settings()
	if invalid != nil {
		return invalid
	}
	st := services.From(r).Store
	admin := models.CurrentUser(r).ID
	id, err := st.CreateExpander(r, settings, &admin)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := st.AddExpanderVersion(r, store.NewExpanderVersion{
		ExpanderID: id, Script: expand.Example, Note: "The worked example for TLDR; adapt it to this page.", By: &admin,
	}); err != nil {
		return web.Fail(err)
	}
	slog.InfoContext(r, "An admin created an expander.", "admin", models.CurrentUser(r).Handle, "expander", id, "pattern", settings.URLPattern)
	inertia.Flash(r, "toast", legal.Pick(r,
		"Expander created. Its first draft is the TLDR example: adapt it, try it on a stored page, then switch it on.",
		"Expander angelegt. Sein erster Entwurf ist das TLDR-Beispiel: Pass es an, probier es an einer gespeicherten Seite aus und schalte es dann ein."))

	return web.RedirectRoute("admin.expanders.show", "expander", id)
}

// runsPerPage is the length of a page of an expander's runs.
const runsPerPage = 20

// pagesShown is how many stored pages "Try it" and the assistant offer.
const pagesShown = 20

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	st := services.From(r).Store
	expander, err := st.ExpanderSummary(r, int64(id))
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	versions, err := st.ExpanderVersions(r, expander.ID, 20)
	if err != nil {
		return web.Fail(err)
	}
	pages, err := expanders.Pages(r, expander, false, pagesShown)
	if err != nil {
		return web.Fail(err)
	}
	failed, err := expanders.Pages(r, expander, true, 500)
	if err != nil {
		return web.Fail(err)
	}
	page := r.PageNamed("runs", runsPerPage)
	runs, total, err := st.ExpansionRuns(r, expander.ID, page.Size, page.Offset())
	if err != nil {
		return web.Fail(err)
	}
	links := map[int64][]store.ExpandedLink{}
	for _, run := range runs {
		if _, ok := links[run.ItemID]; ok || run.Outcome != string(domain.ExpansionExpanded) {
			continue
		}
		if links[run.ItemID], err = st.ExpandedLinks(r, run.ItemID); err != nil {
			return web.Fail(err)
		}
	}
	drafts, err := st.ExpanderDrafts(r, expander.ID, 5)
	if err != nil {
		return web.Fail(err)
	}
	sources, err := st.SourceSummaries(r, date.Now(r), date.Now(r))
	if err != nil {
		return web.Fail(err)
	}
	limits := services.From(r).Processor.ExpandLimits

	return inertia.Render("Admin/Expanders/Show", inertia.Props{
		"expander":    expander,
		"versions":    versions,
		"pages":       pages,
		"failedPages": len(failed),
		"runs":        pagination.New(runs, total, page).WithQueryString(),
		"links":       links,
		"drafts":      drafts,
		"sources":     options(sources),
		"example":     expand.Example,
		"reference":   expand.APIReference,
		"assistant":   services.From(r).ExpanderWriter != nil,
		"maxSteps":    limits.MaxSteps,
		"timeoutMs":   limits.Timeout.Milliseconds(),
		"now":         date.Now(r),
	})
}

func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Settings]()
	if err != nil {
		return web.Fail(err)
	}
	settings, invalid := form.settings()
	if invalid != nil {
		return invalid
	}
	found, err := services.From(r).Store.UpdateExpander(r, int64(id), settings)
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	slog.InfoContext(r, "An admin changed an expander.", "admin", models.CurrentUser(r).Handle, "expander", id, "pattern", settings.URLPattern)
	inertia.Flash(r, "toast", legal.Pick(r, "Saved.", "Gespeichert."))

	return web.Back()
}

// Destroy deletes an expander with its versions; the items it made stay.
func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	found, err := services.From(r).Store.DeleteExpander(r, int64(id))
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	slog.InfoContext(r, "An admin deleted an expander.", "admin", models.CurrentUser(r).Handle, "expander", id)
	inertia.Flash(r, "toast", legal.Pick(r, "Expander deleted. The articles it made stay.", "Expander gelöscht. Die Artikel, die er erzeugt hat, bleiben."))

	return web.RedirectRoute("admin.expanders.index")
}
