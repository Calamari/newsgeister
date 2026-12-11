// Package adminreports lets admins work through reports of notes,
// comments and pages: hide the text (it then shows "Removed by
// NewsGeister") or dismiss the report, with the basis, the ground and the
// facts that the statement of reasons tells the author (Art. 17 DSA); and
// decide objections. Who reported is never shown (docs/how-to/moderation.md).
package adminreports

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/moderation"
	"app/services"
)

type Filter struct {
	Status string `json:"status"`
}

func Index(r *web.Request) *web.Response {
	q, _ := r.Query[Filter]()
	status := q.Status
	switch status {
	case store.ReportOpen, store.ReportHidden, store.ReportDismissed, store.ReportsObjected:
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
		"grounds": moderation.Grounds,
		// The app's own target for a decision, for the deadline badges.
		"decideWithinHours": int(moderation.DecideWithin.Hours()),
	})
}

type Decision struct {
	Action    string `json:"action"`
	Basis     string `json:"basis"`
	Ground    string `json:"ground"`
	Statement string `json:"statement"`
}

func (f *Decision) Rules() validation.Rules {
	hide := f.Action == "hide"

	return validation.For(f,
		rule.Field(&f.Action, rule.Required, rule.In("hide", "dismiss")),
		rule.Field(&f.Basis, rule.When(hide, rule.Required), rule.When(f.Basis != "", rule.In("law", "terms"))),
		rule.Field(&f.Ground, rule.When(hide, rule.Required)),
		rule.Field(&f.Statement, rule.When(hide, rule.Required.Message("Write the facts: the author gets them.")), rule.Max(2000)),
	)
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
	hide := form.Action == "hide"
	if hide && !moderation.ValidGround(form.Basis, form.Ground) {
		return web.Invalid("ground", "Pick a ground for this basis.")
	}
	user := models.CurrentUser(r)
	st := services.From(r).Store
	var ids []int64
	err = db.Transaction(r, func(ctx context.Context) error {
		var err error
		d := store.Decision{Hide: hide}
		if hide {
			d.Basis, d.Ground, d.Statement = form.Basis, form.Ground, form.Statement
		}
		if ids, err = st.DecideReport(ctx, id, user.ID, d); err != nil || len(ids) == 0 {
			return err
		}
		return moderation.Decided(ctx, ids)
	})
	if err != nil {
		return web.Fail(err)
	}
	if len(ids) == 0 {
		inertia.Flash(r, "toast", "Someone handled this report already.")
	} else if form.Action == "hide" {
		inertia.Flash(r, "toast", "Hidden. It now shows “Removed by NewsGeister”.")
	} else {
		inertia.Flash(r, "toast", "Report dismissed.")
	}

	return web.Back()
}

// ObjectionDecision is an admin's decision on an objection. Reversing a
// dismissal hides the text, so it needs the basis, the ground and the facts
// as a first decision to hide does.
type ObjectionDecision struct {
	Outcome   string `json:"outcome"`
	Note      string `json:"note"`
	Basis     string `json:"basis"`
	Ground    string `json:"ground"`
	Statement string `json:"statement"`
}

func (f *ObjectionDecision) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Outcome, rule.Required, rule.In(store.ObjectionUpheld, store.ObjectionReversed)),
		rule.Field(&f.Note, rule.Max(1000)),
		rule.Field(&f.Basis, rule.When(f.Basis != "", rule.In("law", "terms"))),
		rule.Field(&f.Statement, rule.Max(2000)),
	)
}

// UpdateObjection decides an objection: the decision stands (upheld) or
// is turned around (reversed); the objector is told.
func UpdateObjection(r *web.Request) *web.Response {
	id, err := r.PathInt("report")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[ObjectionDecision]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.From(r).Store
	user := models.CurrentUser(r)
	p, ok, err := st.ReportParties(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	d := store.Decision{Basis: form.Basis, Ground: form.Ground, Statement: strings.TrimSpace(form.Statement)}
	if form.Outcome == store.ObjectionReversed && p.Status == store.ReportDismissed {
		if !moderation.ValidGround(d.Basis, d.Ground) {
			return web.Invalid("ground", "Pick a ground for this basis.")
		}
		if d.Statement == "" {
			return web.Invalid("statement", "Write the facts: the author gets them.")
		}
	}
	var done bool
	err = db.Transaction(r, func(ctx context.Context) error {
		var err error
		if done, err = st.DecideObjection(ctx, id, user.ID, form.Outcome, form.Note, d); err != nil || !done {
			return err
		}
		party, err := objector(ctx, id)
		if err != nil {
			return err
		}
		if err := moderation.ObjectionDecided(ctx, id, party); err != nil {
			return err
		}
		// Reversed into hiding: the author gets a statement of reasons now.
		if form.Outcome == store.ObjectionReversed {
			return moderation.StatementOfReasons(ctx, id)
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	if !done {
		inertia.Flash(r, "toast", "This objection was decided already.")
	} else {
		inertia.Flash(r, "toast", "Objection decided: "+form.Outcome+".")
	}

	return web.Back()
}

// objector is who objected, from the report's history.
func objector(ctx context.Context, id int64) (string, error) {
	var kind string
	err := db.From(ctx).QueryRowContext(ctx, `select kind from report_events where report_id = $1 and kind like 'objected:%'
		order by id desc limit 1`, id).Scan(&kind)

	return strings.TrimPrefix(kind, "objected:"), err
}
