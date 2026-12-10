package evals_test

import (
	"testing"
	"time"

	"app/internal/ai/rubric"
	"app/internal/evals"
)

func ptr[T any](v T) *T { return &v }

func TestMetricsCompareThePredictionsWithTheExpectedSignals(t *testing.T) {
	expected := []rubric.Signals{
		{FactsDensity: ptr(80), AIDisclosed: ptr(false), Type: "report", Labels: []string{"politics"}},
		{FactsDensity: ptr(20), AIDisclosed: ptr(true), Type: "opinion", Labels: []string{"politics", "economy"}},
		{FactsDensity: ptr(50), Type: "report"},
		{FactsDensity: ptr(50), Type: "report"},
	}
	predicted := []evals.Prediction{
		{Signals: rubric.Signals{FactsDensity: ptr(75), AIDisclosed: ptr(false), Type: "report", Labels: []string{"politics"}}, Latency: 100 * time.Millisecond, Cost: ptr(0.01)},
		{Signals: rubric.Signals{FactsDensity: ptr(50), AIDisclosed: ptr(false), Type: "report", Labels: []string{"sports"}}, Latency: 300 * time.Millisecond, Cost: ptr(0.01)},
		{Signals: rubric.Signals{FactsDensity: ptr(50), Type: "report"}, Latency: 200 * time.Millisecond, Cost: ptr(0.01)},
		{Error: "laya: HTTP 503", Cost: ptr(0.0)},
	}

	m := evals.Compute(expected, predicted, []string{"politics", "economy", "sports"})

	if m.Entries != 4 || m.Errors != 1 {
		t.Errorf("entries %d, errors %d", m.Entries, m.Errors)
	}
	facts := m.Scores[rubric.FactsDensity]
	if facts.N != 3 || *facts.MAE != 35.0/3 || *facts.Within10 != 2.0/3 {
		t.Errorf("facts_density = n %d, MAE %v, within10 %v", facts.N, *facts.MAE, *facts.Within10)
	}
	if m.Scores[rubric.Hype].N != 0 || m.Scores[rubric.Hype].MAE != nil {
		t.Errorf("hype = %+v, want no values", m.Scores[rubric.Hype])
	}
	if *m.TypeAccuracy != 2.0/3 || m.TypeN != 3 || *m.AIDisclosed != 0.5 {
		t.Errorf("type accuracy %v of %d, disclosed %v", *m.TypeAccuracy, m.TypeN, *m.AIDisclosed)
	}
	politics := m.Labels["politics"]
	if politics.TruePositives != 1 || politics.FalseNegatives != 1 || *politics.Precision != 1 || *politics.Recall != 0.5 {
		t.Errorf("politics = %+v", politics)
	}
	if sports := m.Labels["sports"]; sports.FalsePositives != 1 || *sports.Precision != 0 || sports.Recall != nil {
		t.Errorf("sports = %+v", sports)
	}
	if m.Cost == nil || *m.Cost < 0.0299 || *m.Cost > 0.0301 {
		t.Errorf("cost = %v", m.Cost)
	}
	if *m.P50LatencyMS != 200 || *m.P95LatencyMS != 300 {
		t.Errorf("p50 %d, p95 %d", *m.P50LatencyMS, *m.P95LatencyMS)
	}
}

func TestACallWithoutAPriceLeavesTheRunsCostUnknown(t *testing.T) {
	m := evals.Compute([]rubric.Signals{{}}, []evals.Prediction{{}}, nil)

	if m.Cost != nil {
		t.Errorf("cost = %v, want unknown", *m.Cost)
	}
}
