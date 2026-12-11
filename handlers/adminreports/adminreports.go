// Package adminreports lets admins work through reports of notes and
// comments: hide the text (it then shows "Removed by NewsGeister") or
// dismiss the report. Who reported is never shown.
package adminreports

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
)

type Filter struct {
	Status string `json:"status"`
}

func Index(r *web.Request) *web.Response {
	q, _ := r.Query[Filter]()
	status := q.Status
	switch status {
	case store.ReportOpen, store.ReportHidden, store.ReportDismissed:
	default:
		status = store.ReportOpen
	}
	st := services.From(r).Store
	reports, err := st.Reports(r, status, 200)
	if err != nil {
		return web.Fail(err)
	}
	counts, err := st.CountReports(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Reports/Index", inertia.Props{
		"status":  status,
		"reports": reports,
		"counts":  counts,
	})
}

type Decision struct {
	Action string `json:"action"`
}

func (f *Decision) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Action, rule.Required, rule.In("hide", "dismiss")))
}

func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("report")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Decision]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	done, err := services.From(r).Store.HandleReport(r, id, user.ID, form.Action == "hide")
	if err != nil {
		return web.Fail(err)
	}
	if !done {
		inertia.Flash(r, "toast", "Someone handled this report already.")
	} else if form.Action == "hide" {
		inertia.Flash(r, "toast", "Hidden. It now shows “Removed by NewsGeister”.")
	} else {
		inertia.Flash(r, "toast", "Report dismissed.")
	}

	return web.Back()
}
