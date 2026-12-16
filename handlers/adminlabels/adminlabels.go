// Package adminlabels lets admins review the global labels: how many
// people's rules ask for each (never who), how many rules use it and how
// many stories have it; list a label's stories; turn labels off or on,
// and merge them.
package adminlabels

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/web"

	"app/agent"
	"app/internal/legal"
	"app/internal/store"
	"app/internal/text"
	"app/jobs"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	svc := services.From(r)
	labels, err := svc.Store.AdminLabels(r)
	if err != nil {
		return web.Fail(err)
	}
	labeller := ""
	if svc.Enricher.Labeller != nil {
		labeller = svc.Enricher.Labeller.Name()
	}

	return inertia.Render("Admin/Labels/Index", inertia.Props{
		"labels":    labels,
		"labeller":  labeller,
		"maxActive": svc.Labels.MaxActive,
	})
}

// perPage is the length of a page of a label's stories.
const perPage = 50

// Show lists the stories that have the label, newest first. A merged
// label's stories moved to the label it went into.
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("label")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	st := services.From(r).Store
	label, found, err := st.LabelByID(r, int64(id))
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	var mergedIntoID int64
	if label.MergedInto != "" {
		into, found, err := st.Label(r, label.MergedInto)
		if err != nil {
			return web.Fail(err)
		}
		if found {
			mergedIntoID = into.ID
		}
	}
	page := r.Page(perPage)
	articles, total, err := st.LabelArticles(r, label.Key, page.Size, page.Offset())
	if err != nil {
		return web.Fail(err)
	}
	translations, err := st.LabelTranslations(r, label.ID)
	if err != nil {
		return web.Fail(err)
	}
	// One entry per language, English first: a language without an entry
	// in translations waits for the translation job.
	texts := []store.LabelText{{Language: text.Source, Title: label.Title, Description: label.Description}}
	for _, code := range legal.Languages {
		if code != text.Source {
			t, ok := translations[code]
			if !ok {
				t = store.LabelText{Language: code}
			}
			texts = append(texts, t)
		}
	}

	return inertia.Render("Admin/Labels/Show", inertia.Props{
		"label":        label,
		"texts":        texts,
		"translator":   services.From(r).Labels.Translator != nil,
		"mergedIntoId": mergedIntoID,
		"articles":     pagination.New(articles, total, page).WithQueryString(),
		"now":          date.Now(r),
	})
}

type Change struct {
	Active bool `json:"active"`
}

// Update turns a label on or off. Turned on again, the label's backfill
// asks about it for the stories of the last days.
func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("label")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Change]()
	if err != nil {
		return web.Fail(err)
	}
	svc := services.From(r)
	if form.Active {
		n, err := svc.Store.ActiveLabelCount(r)
		if err != nil {
			return web.Fail(err)
		}
		if n >= svc.Labels.MaxActive {
			return web.Invalid("active", "All active labels are in use; turn another one off first.")
		}
	}
	found, err := svc.Store.SetLabelActive(r, int64(id), form.Active)
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	if form.Active {
		if err := agent.StartBackfill(r, int64(id)); err != nil {
			return web.Fail(err)
		}
	}
	// Rules on the label match nothing while it is off: every stream ranks
	// again.
	if err := jobs.LabelsChanged(r, true); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
