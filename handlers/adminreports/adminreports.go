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
	"app/legal"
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
		return moderation.Decided(ctx, ids, "")
	})
	if err != nil {
		return web.Fail(err)
	}
	if len(ids) == 0 {
		inertia.Flash(r, "toast", legal.Pick(r, "Someone handled this report already.", "Jemand hat diese Meldung schon bearbeitet."))
	} else if form.Action == "hide" {
		inertia.Flash(r, "toast", legal.Pick(r, "Hidden. It now shows “Removed by NewsGeister”.", "Ausgeblendet. Dort steht jetzt „Von NewsGeister entfernt“."))
	} else {
		inertia.Flash(r, "toast", legal.Pick(r, "Report dismissed.", "Meldung abgewiesen."))
	}

	return web.Back()
}

// ObjectionDecision is an admin's decision on an objection. Reversing a
// dismissal hides the text, so it needs the basis, the ground and the facts
// as a first decision to hide does.
type ObjectionDecision struct {
	// Party is whose objection is decided; empty for the oldest waiting.
	Party     string `json:"party"`
	Outcome   string `json:"outcome"`
	Note      string `json:"note"`
	Basis     string `json:"basis"`
	Ground    string `json:"ground"`
	Statement string `json:"statement"`
}

func (f *ObjectionDecision) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Party, rule.When(f.Party != "", rule.In(moderation.PartyReporter, moderation.PartyAuthor))),
		rule.Field(&f.Outcome, rule.Required, rule.In(store.ObjectionUpheld, store.ObjectionReversed)),
		rule.Field(&f.Note, rule.Max(1000)),
		rule.Field(&f.Basis, rule.When(f.Basis != "", rule.In("law", "terms"))),
		rule.Field(&f.Statement, rule.Max(2000)),
	)
}

// UpdateObjection decides an objection: the decision stands (upheld) or
// is turned around (reversed) for the content; the objector is told, and
// after a reversal everyone else as of a new decision.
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
		decided, ok, err := st.DecideObjection(ctx, id, user.ID, form.Party, form.Outcome, form.Note, d)
		if done = ok; err != nil || !ok {
			return err
		}
		if err := moderation.ObjectionDecided(ctx, id, decided.Party, form.Outcome); err != nil {
			return err
		}
		// A reversal is a new decision for every report of the content:
		// their parties are told as of a first decision, but the objector,
		// whom ObjectionDecided told.
		return moderation.Decided(ctx, decided.Decided, decided.Party)
	})
	if err != nil {
		return web.Fail(err)
	}
	if !done {
		inertia.Flash(r, "toast", legal.Pick(r, "This objection was decided already.", "Über diesen Widerspruch wurde schon entschieden."))
	} else {
		inertia.Flash(r, "toast", legal.Pick(r, "Objection decided: "+form.Outcome+".", "Widerspruch entschieden: "+outcomeDE(form.Outcome)+"."))
	}

	return web.Back()
}

// outcomeDE is an objection's outcome in German.
func outcomeDE(outcome string) string {
	switch outcome {
	case store.ObjectionUpheld:
		return "bestätigt"
	case store.ObjectionReversed:
		return "aufgehoben"
	}

	return outcome
}
