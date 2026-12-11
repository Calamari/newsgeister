// Package objections takes the one objection to a report's decision
// (Art. 20 DSA), from the signed link in the decision's email: the
// reporter's or the author's, for ObjectionWindow after the decision.
package objections

import (
	"net/http"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/legal"
	"app/moderation"
	"app/services"
)

type Objection struct {
	Text string `json:"text"`
}

func (f *Objection) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Text, rule.Required.Message("Say why the decision is wrong."), rule.Min(10), rule.Max(2000)))
}

func party(r *web.Request) (int64, string, bool) {
	id, err := r.PathInt("report")
	p := r.PathValue("party")

	return id, p, err == nil && (p == moderation.PartyReporter || p == moderation.PartyAuthor)
}

// Show shows the decision and the objection form, or the objection and,
// once decided, its outcome.
func Show(r *web.Request) *web.Response {
	id, who, ok := party(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	p, found, err := services.From(r).Store.ReportParties(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if !found || p.HandledAt == nil {
		return web.Abort(http.StatusNotFound)
	}
	statement := ""
	if who == moderation.PartyAuthor {
		statement = p.Statement
	}
	var objected *time.Time
	if p.ObjectedAt != nil {
		objected = p.ObjectedAt
	}

	return inertia.Render("Reports/Objection", inertia.Props{
		"action":     r.URL.RequestURI(),
		"party":      who,
		"decision":   p.Status,
		"ground":     p.Ground,
		"statement":  statement,
		"location":   p.Location,
		"kind":       p.Target,
		"decidedAt":  p.HandledAt,
		"objectedAt": objected,
		"outcome":    p.Outcome,
	})
}

// Store records the objection; there is one per decision, whoever objects.
func Store(r *web.Request) *web.Response {
	id, who, ok := party(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Objection]()
	if err != nil {
		return web.Fail(err)
	}
	text, _ := domain.CleanUserText(form.Text, 2000)
	done, err := services.From(r).Store.Object(r, id, who, text)
	if err != nil {
		return web.Fail(err)
	}
	if !done {
		return web.Invalid("text", legal.Pick(r, "This decision was objected to already.", "Gegen diese Entscheidung wurde bereits widersprochen."))
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Thanks. A person will look at the decision again.",
		"Danke. Ein Mensch prüft die Entscheidung erneut."))

	return web.Back()
}
