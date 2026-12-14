// Package adminexpanderdryruns runs an expander version on one page
// without writing anything ("Try it"): a stored digest page, or a page the
// admin names, fetched once by the bot. The result comes back as flash
// data; the version counts as tried.
package adminexpanderdryruns

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/expanders"
	"app/internal/ingest"
	"app/legal"
	"app/services"
)

type DryRun struct {
	Version int64  `json:"version"`
	Item    int64  `json:"item"`
	URL     string `json:"url"`
}

func (f *DryRun) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Version, rule.Required, rule.Min(int64(1))),
		rule.Field(&f.Item, rule.Min(int64(0))),
		rule.Field(&f.URL, rule.Max(2000)),
	)
}

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[DryRun]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.From(r).Store
	expander, err := st.ExpanderSummary(r, id)
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	version, err := st.ExpanderVersion(r, id, form.Version)
	if errors.Is(err, ingest.ErrNotFound) {
		return web.Invalid("version", "Pick a version of this expander.")
	}
	if err != nil {
		return web.Fail(err)
	}

	var page expanders.Page
	switch {
	case form.Item > 0:
		stored, err := st.DigestPage(r, form.Item)
		if errors.Is(err, ingest.ErrNotFound) {
			return web.Invalid("item", "Pick a stored page.")
		}
		if err != nil {
			return web.Fail(err)
		}
		page, err = expanders.Load(r, stored, expander.Input)
		if err != nil {
			return pageError(r, "item", err)
		}
	case form.URL != "":
		if ingest.Canonicalize(form.URL) == "" {
			return web.Invalid("url", "Enter the page's full address, starting with https://.")
		}
		page, err = expanders.Fetch(r, form.URL)
		if err != nil {
			return pageError(r, "url", err)
		}
	default:
		return web.Invalid("item", "Pick a stored page or enter an address.")
	}

	run := expanders.Try(r, version.Script, expander.AllowSameSite, page)
	run.VersionID = version.ID
	// Only a run that worked and kept something lets the version be
	// switched on.
	if run.Error == "" && len(run.Kept) > 0 {
		if err := st.MarkVersionTried(r, version.ID); err != nil {
			return web.Fail(err)
		}
	}
	inertia.Flash(r, "dryRun", run)

	return web.Back()
}

func pageError(r *web.Request, field string, err error) *web.Response {
	switch {
	case errors.Is(err, expanders.ErrReserved):
		return web.Invalid(field, "This page reserves text and data mining, so it isn’t read.")
	case errors.Is(err, expanders.ErrPageGone):
		return web.Invalid(field, "This page is no longer stored.")
	case errors.Is(err, expanders.ErrNotHTML):
		return web.Invalid(field, "This address isn’t a web page.")
	}

	return web.Invalid(field, legal.Pick(r, "The page couldn’t be read: ", "Die Seite ließ sich nicht lesen: ")+ingest.ErrorMessage(err))
}
