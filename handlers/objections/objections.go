// Package objections takes objections to a report's decision (Art. 20
// DSA), from the signed link in the decision's email: the reporter and the
// author may each object once to each decision, for ObjectionWindow after
// the first one.
package objections

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/store"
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
	objections, err := services.From(r).Store.Objections(r, id, who)
	if err != nil {
		return web.Fail(err)
	}
	// The party's objection to this decision, and the outcome of one to
	// an earlier decision (a reversal made this one).
	var current *store.Objection
	previous := ""
	for _, o := range objections {
		if o.Decision == p.Decision {
			current = &o
		} else if o.Outcome != "" {
			previous = o.Outcome
		}
	}
	props := inertia.Props{
		"action":     r.URL.RequestURI(),
		"party":      who,
		"decision":   p.Status,
		"ground":     p.Ground,
		"statement":  statement,
		"location":   p.Location,
		"kind":       p.Target,
		"decidedAt":  p.HandledAt,
		"objectedAt": nil,
		"outcome":    "",
		"previous":   previous,
		// The author may object only while their content is hidden.
		"canObject": current == nil && (who == moderation.PartyReporter || p.Status == store.ReportHidden),
	}
	if current != nil {
		props["objectedAt"], props["outcome"] = current.At, current.Outcome
	}

	// A page per report and party, reached by a signed link: not for search engines.
	return inertia.Render("Reports/Objection", props).WithHeader("X-Robots-Tag", "noindex")
}

// Store records the party's objection to the current decision.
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
		return web.Invalid("text", legal.Pick(r, "You objected to this decision already, or there is nothing to object to.",
			"Du hast dieser Entscheidung schon widersprochen, oder es gibt nichts zu widersprechen."))
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Thanks. A person will look at the decision again.",
		"Danke. Ein Mensch prüft die Entscheidung erneut."))

	return web.Back()
}
