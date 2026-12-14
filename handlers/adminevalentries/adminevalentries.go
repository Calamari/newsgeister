// Package adminevalentries manages the eval set's entries: an admin's own
// scores for an article, with a snapshot of its text.
package adminevalentries

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/adminevalitems"
	"app/internal/ai/rubric"
	"app/internal/evals"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
)

// devShare of new entries go to the dev split (tuning), the rest to test.
const devShare = 0.7

var origins = []string{"random", "low_conf", "disagreement", "user_flag", "manual"}

func Index(r *web.Request) *web.Response {
	filter, err := r.Query[store.EntryFilter]()
	if err != nil {
		return web.Fail(err)
	}

	page := r.Page(50)
	entries, total, err := services.From(r).Store.PageEvalEntries(r, filter, page.Size, page.Offset())
	if err != nil {
		return web.Fail(err)
	}
	for i := range entries {
		entries[i].Content = ""
	}

	return inertia.Render("Admin/Eval/Entries/Index", inertia.Props{
		"entries":       pagination.New(entries, total, page).WithQueryString(),
		"filter":        filter,
		"origins":       origins,
		"rubricVersion": rubric.Version,
	})
}

// Values are an admin's rubric values for an article.
type Values struct {
	FactsDensity  int      `json:"facts_density"`
	FactsSourcing int      `json:"facts_sourcing"`
	Hype          int      `json:"hype"`
	AILikelihood  int      `json:"ai_likelihood"`
	AIDisclosed   bool     `json:"ai_disclosed"`
	Type          string   `json:"type"`
	Labels        []string `json:"labels"`
	Notes         *string  `json:"notes"`
}

func (v *Values) rules() []validation.FieldRules {
	types := make([]string, len(rubric.Types))
	for i, t := range rubric.Types {
		types[i] = t.Key
	}

	return []validation.FieldRules{
		rule.Field(&v.FactsDensity, rule.Required, rule.Between(1, 100)),
		rule.Field(&v.FactsSourcing, rule.Required, rule.Between(1, 100)),
		rule.Field(&v.Hype, rule.Required, rule.Between(1, 100)),
		rule.Field(&v.AILikelihood, rule.Required, rule.Between(1, 100)),
		rule.Field(&v.Type, rule.Required, rule.In(types...)),
		rule.Field(&v.Notes, rule.Max(2000)),
	}
}

func (v *Values) signals() rubric.Signals {
	labels := slices.Clone(v.Labels)
	if labels == nil {
		labels = []string{}
	}
	slices.Sort(labels)
	disclosed := v.AIDisclosed

	return rubric.Signals{
		FactsDensity:  &v.FactsDensity,
		FactsSourcing: &v.FactsSourcing,
		Hype:          &v.Hype,
		AILikelihood:  &v.AILikelihood,
		AIDisclosed:   &disclosed,
		Type:          v.Type,
		Labels:        slices.Compact(labels),
	}
}

func (v *Values) notes() string {
	if v.Notes == nil {
		return ""
	}

	return *v.Notes
}

// checkLabels reports a label that isn't in the labels table.
func checkLabels(r *web.Request, labels []string) (*web.Response, error) {
	known, err := services.From(r).Store.Labels(r)
	if err != nil {
		return nil, err
	}
	for i, key := range labels {
		if !slices.ContainsFunc(known, func(l rubric.Label) bool { return l.Key == key }) {
			return web.Invalid(fmt.Sprintf("labels.%d", i), "The label is unknown."), nil
		}
	}

	return nil, nil
}

type StoreEntry struct {
	ItemID int64  `json:"item_id"`
	Origin string `json:"origin"`
	Values
}

func (f *StoreEntry) Rules() validation.Rules {
	return validation.For(f, append(f.Values.rules(),
		rule.Field(&f.ItemID, rule.Required),
		rule.Field(&f.Origin, rule.Required, rule.In(origins...)),
	)...)
}

// Store saves an admin's values for an article as a new entry, with a
// snapshot of the article as it is now and a random split.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreEntry]()
	if err != nil {
		return web.Fail(err)
	}
	if invalid, err := checkLabels(r, form.Labels); invalid != nil || err != nil {
		return orFail(invalid, err)
	}

	s := services.From(r)
	item, err := s.Store.CurationItem(r, form.ItemID)
	if errors.Is(err, sql.ErrNoRows) {
		return web.Invalid("item_id", "The article doesn't exist.")
	}
	if err != nil {
		return web.Fail(err)
	}

	split := "test"
	if rand.Float64() < devShare {
		split = "dev"
	}
	entry := evals.Entry{
		ItemID:        &item.ID,
		Title:         item.Title,
		SourceTitle:   item.SourceTitle,
		URL:           item.URL,
		Language:      item.Language,
		Content:       item.Text,
		Expected:      form.signals(),
		RubricVersion: rubric.Version,
		Split:         split,
		Origin:        form.Origin,
		LabelledBy:    models.CurrentUser(r).Handle,
		Notes:         form.notes(),
	}
	id, err := s.Store.CreateEvalEntry(r, entry)
	if err != nil {
		return web.Fail(err)
	}
	if err := s.Store.HandleEvalFlags(r, item.ID); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Saved as eval entry #%d (%s split). The scorers' values are shown below.", id, split), fmt.Sprintf("Als Eval-Eintrag #%d gespeichert (Split %s). Die Werte der Scorer stehen unten.", id, split)))

	return web.Redirect(fmt.Sprintf("/admin/eval/items/%d?saved=%d", item.ID, id))
}

func Edit(r *web.Request) *web.Response {
	entry, response := find(r)
	if response != nil {
		return response
	}
	form, err := adminevalitems.Form(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Eval/Entries/Edit", inertia.Props{
		"entry":         entry,
		"form":          form,
		"rubricVersion": rubric.Version,
	})
}

type UpdateEntry struct {
	Values
}

func (f *UpdateEntry) Rules() validation.Rules {
	return validation.For(f, f.Values.rules()...)
}

// Update replaces an entry's values and note and moves it to the current
// rubric version; its snapshot and split stay.
func Update(r *web.Request) *web.Response {
	entry, response := find(r)
	if response != nil {
		return response
	}
	form, err := r.Validate[UpdateEntry]()
	if err != nil {
		return web.Fail(err)
	}
	if invalid, err := checkLabels(r, form.Labels); invalid != nil || err != nil {
		return orFail(invalid, err)
	}

	if err := services.From(r).Store.UpdateEvalEntry(r, entry.ID, form.signals(), rubric.Version, form.notes()); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Saved eval entry #%d.", entry.ID), fmt.Sprintf("Eval-Eintrag #%d gespeichert.", entry.ID)))

	return web.RedirectRoute("admin.eval.entries.index")
}

func Destroy(r *web.Request) *web.Response {
	entry, response := find(r)
	if response != nil {
		return response
	}
	if err := services.From(r).Store.DeleteEvalEntry(r, entry.ID); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, fmt.Sprintf("Deleted eval entry #%d.", entry.ID), fmt.Sprintf("Eval-Eintrag #%d gelöscht.", entry.ID)))

	return web.RedirectRoute("admin.eval.entries.index")
}

func find(r *web.Request) (evals.Entry, *web.Response) {
	id, err := r.PathInt("entry")
	if err != nil {
		return evals.Entry{}, web.Abort(http.StatusNotFound)
	}
	entry, err := services.From(r).Store.EvalEntry(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		return entry, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return entry, web.Fail(err)
	}

	return entry, nil
}

func orFail(response *web.Response, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}

	return response
}
