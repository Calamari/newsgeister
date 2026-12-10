// Package adminevalitems shows one article for curation: its text, the
// scorers' values (hidden in blind mode until saved) and the entry form.
package adminevalitems

import (
	"database/sql"
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/admineval"
	"app/internal/ai/rubric"
	"app/services"
)

type Options struct {
	// Origin is the candidate list the admin came from.
	Origin string `json:"origin"`
	// Blind hides the scorers' values; "0" shows them.
	Blind string `json:"blind"`
	// Saved is the entry just saved from this page; it reveals the values.
	Saved int64 `json:"saved"`
}

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("item")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	options, err := r.Query[Options]()
	if err != nil {
		return web.Fail(err)
	}

	s := services.From(r)
	item, err := s.Store.CurationItem(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	form, err := Form(r)
	if err != nil {
		return web.Fail(err)
	}

	origin := options.Origin
	if origin == "search" || origin == "" {
		origin = "manual"
	}
	blind := options.Blind != "0" && options.Saved == 0
	if blind {
		item.Scores = nil
	}
	// The entry just saved is shown next to the scorers' values.
	var savedSignals *rubric.Signals
	if options.Saved != 0 {
		entry, err := s.Store.EvalEntry(r, options.Saved)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return web.Fail(err)
		}
		if err == nil && entry.ItemID != nil && *entry.ItemID == item.ID {
			savedSignals = &entry.Expected
		}
	}

	return inertia.Render("Admin/Eval/Item", inertia.Props{
		"item":          item,
		"origin":        origin,
		"blind":         blind,
		"saved":         options.Saved,
		"savedSignals":  savedSignals,
		"activeScorer":  s.Enricher.Scorer.Name(),
		"shadowScorer":  admineval.ShadowScorer(s),
		"rubricVersion": rubric.Version,
		"form":          form,
	})
}

// Form describes the rubric for the entry form: the scores' levels, the
// types and the labels.
func Form(r *web.Request) (inertia.Props, error) {
	labels, err := services.From(r).Store.Labels(r)
	if err != nil {
		return nil, err
	}
	questions := rubric.Questions(nil)
	types := []inertia.Props{}
	for _, t := range rubric.Types {
		types = append(types, inertia.Props{"key": t.Key, "description": t.Description})
	}
	labelProps := []inertia.Props{}
	for _, l := range labels {
		labelProps = append(labelProps, inertia.Props{"key": l.Key, "description": l.Description})
	}

	return inertia.Props{
		"scores": []inertia.Props{
			{"key": rubric.FactsDensity, "label": "Facts: density", "levels": questions[0].Levels},
			{"key": rubric.FactsSourcing, "label": "Facts: sourcing", "levels": questions[1].Levels},
			{"key": rubric.Hype, "label": "Hype", "levels": questions[2].Levels},
			{"key": rubric.AILikelihood, "label": "AI likelihood", "levels": []string{"written by a person", "written by AI"}},
		},
		"types":  types,
		"labels": labelProps,
	}, nil
}
