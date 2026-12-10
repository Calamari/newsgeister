package rubric_test

import (
	"slices"
	"testing"

	"app/internal/ai/decide"
	"app/internal/ai/rubric"
)

func TestLevelsAndProbabilitiesMapOntoOneToHundred(t *testing.T) {
	cases := []struct {
		level  float64
		levels int
		want   int
	}{
		{0, 5, 1}, {1, 5, 26}, {2, 5, 51}, {4, 5, 100}, {1.85, 5, 47}, {9, 5, 100}, {-1, 5, 1},
	}
	for _, c := range cases {
		if got := rubric.LevelToScale(c.level, c.levels); got != c.want {
			t.Errorf("LevelToScale(%v, %d) = %d, want %d", c.level, c.levels, got, c.want)
		}
	}

	for p, want := range map[float64]int{0: 1, 0.5: 51, 1: 100, 1.2: 100} {
		if got := rubric.ProbabilityToScale(p); got != want {
			t.Errorf("ProbabilityToScale(%v) = %d, want %d", p, got, want)
		}
	}

	for level := range 5 {
		if got := rubric.ScaleToLevel(rubric.LevelToScale(float64(level), 5), 5); got != level {
			t.Errorf("level %d goes back as %d", level, got)
		}
	}
}

func TestADecisionBecomesSignals(t *testing.T) {
	labels := []rubric.Label{{Key: "politics"}, {Key: "sports"}, {Key: "science"}}
	questions := rubric.Questions(labels)
	if len(questions) != 6+len(labels) {
		t.Fatalf("%d questions, want 6 and one per label", len(questions))
	}

	d := decide.Decision{Answers: map[string]decide.Answer{
		rubric.FactsDensity:  {Kind: decide.Score, Level: 3, Levels: 5, Confidence: 0.8, Route: decide.RouteAuto},
		rubric.FactsSourcing: {Kind: decide.Score, Level: 1, Levels: 5, Confidence: 0.4, Route: decide.RouteReview},
		rubric.Hype:          {Kind: decide.Score, Level: 0, Levels: 5, Confidence: 0.9, Route: decide.RouteAuto},
		rubric.AILikelihood:  {Kind: decide.YesNo, Probability: 0.1, Confidence: 0.9, Route: decide.RouteAuto},
		rubric.AIDisclosed:   {Kind: decide.YesNo, Probability: 0.02, Confidence: 0.98, Route: decide.RouteAuto},
		rubric.Type:          {Kind: decide.Choice, Choice: "report", Confidence: 0.7, Route: decide.RouteAuto},
		"label_sports":       {Kind: decide.YesNo, Probability: 0.9, Confidence: 0.1, Route: decide.RouteReview},
		"label_politics":     {Kind: decide.YesNo, Probability: 0.6, Confidence: 0.6, Route: decide.RouteAuto},
		"label_science":      {Kind: decide.YesNo, Probability: 0.2, Confidence: 0.8, Route: decide.RouteAuto},
	}}

	got := rubric.Map(d, labels)

	if *got.FactsDensity != 75 || *got.FactsSourcing != 26 || *got.Hype != 1 || *got.AILikelihood != 11 {
		t.Errorf("scores = %d %d %d %d", *got.FactsDensity, *got.FactsSourcing, *got.Hype, *got.AILikelihood)
	}
	if *got.AIDisclosed || got.Type != "report" {
		t.Errorf("disclosed = %v, type = %q", *got.AIDisclosed, got.Type)
	}
	if !slices.Equal(got.Labels, []string{"politics", "sports"}) {
		t.Errorf("labels = %v", got.Labels)
	}
	// A label's low confidence doesn't count: labels aren't routed.
	if got.MinConfidence != 0.4 || got.Route != decide.RouteReview {
		t.Errorf("min confidence %v, route %q; want 0.4 and review from facts_sourcing", got.MinConfidence, got.Route)
	}
}
