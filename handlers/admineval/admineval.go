// Package admineval shows the eval set's candidate articles to admins: the
// random daily sample, low-confidence scores, shadow disagreements, search.
package admineval

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/ai"
	"app/internal/ai/rubric"
	"app/internal/store"
	"app/services"
)

const listLength = 50

// Lists are the candidate lists, keyed as the origin their entries get.
var Lists = []string{"random", "low_conf", "disagreement", "search"}

type Filters struct {
	List string `json:"list"`
	Q    string `json:"q"`
}

func Index(r *web.Request) *web.Response {
	filters, err := r.Query[Filters]()
	if err != nil {
		return web.Fail(err)
	}
	if filters.List == "" {
		filters.List = "random"
	}

	s := services.From(r)
	active := s.Enricher.Scorer.Name()
	shadow := ShadowScorer(s)

	var candidates []store.Candidate
	switch filters.List {
	case "random":
		candidates, err = s.Store.SampleCandidates(r, listLength)
	case "low_conf":
		candidates, err = s.Store.LowConfidenceCandidates(r, active, listLength)
	case "disagreement":
		candidates, err = s.Store.DisagreementCandidates(r, active, shadow, listLength)
	case "search":
		if filters.Q != "" {
			candidates, err = s.Store.SearchCandidates(r, filters.Q, listLength)
		}
	default:
		filters.List = "random"
		candidates, err = s.Store.SampleCandidates(r, listLength)
	}
	if err != nil {
		return web.Fail(err)
	}
	if candidates == nil {
		candidates = []store.Candidate{}
	}

	entries, err := s.Store.ListEvalEntries(r, store.EntryFilter{RubricVersion: rubric.Version})
	if err != nil {
		return web.Fail(err)
	}
	dev := 0
	for _, e := range entries {
		if e.Split == "dev" {
			dev++
		}
	}

	return inertia.Render("Admin/Eval/Index", inertia.Props{
		"list":          filters.List,
		"q":             filters.Q,
		"candidates":    candidates,
		"activeScorer":  active,
		"shadowScorer":  shadow,
		"rubricVersion": rubric.Version,
		"entries":       map[string]int{"total": len(entries), "dev": dev, "test": len(entries) - dev},
		"dailySample":   s.Eval.DailySample,
	})
}

// ShadowScorer names the shadow scorer, or "" when none runs.
func ShadowScorer(s *services.Services) string {
	if s.Enricher.Shadow == nil {
		return ""
	}

	return s.AI.Config.Tasks[ai.TaskSignalsShadow].Scorer
}
