// Package adminlabels lets admins review the global labels: how many
// people's rules ask for each (never who), how many rules use it and how
// many stories have it; turn labels off or on, and merge them.
package adminlabels

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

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

type Change struct {
	Active bool `json:"active"`
}

// Update turns a label on or off.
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

	return web.Back()
}
