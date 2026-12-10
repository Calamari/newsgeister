package evals

import (
	"math"
	"slices"
	"time"

	"app/internal/ai/rubric"
)

// ScoreMetrics compare one 1–100 score with the expected values.
type ScoreMetrics struct {
	// N is how many entries had both values.
	N int `json:"n"`
	// MAE is the mean absolute error.
	MAE *float64 `json:"mae"`
	// Within10 is the share of entries off by at most 10.
	Within10 *float64 `json:"within10"`
}

// LabelMetrics count one label's hits and misses.
type LabelMetrics struct {
	TruePositives  int      `json:"tp"`
	FalsePositives int      `json:"fp"`
	FalseNegatives int      `json:"fn"`
	Precision      *float64 `json:"precision"`
	Recall         *float64 `json:"recall"`
	F1             *float64 `json:"f1"`
}

// Metrics summarise a run.
type Metrics struct {
	Entries int `json:"entries"`
	// Errors is how many entries the scorer gave no answer for; they are
	// left out of the other metrics.
	Errors       int                     `json:"errors"`
	Scores       map[string]ScoreMetrics `json:"scores"`
	AIDisclosed  *float64                `json:"ai_disclosed_accuracy"`
	TypeAccuracy *float64                `json:"type_accuracy"`
	TypeN        int                     `json:"type_n"`
	Labels       map[string]LabelMetrics `json:"labels"`
	// Cost is in US dollars; nil when a call had no price.
	Cost         *float64 `json:"cost"`
	P50LatencyMS *int64   `json:"p50_latency_ms"`
	P95LatencyMS *int64   `json:"p95_latency_ms"`
}

// Prediction is a scorer's answer for one entry.
type Prediction struct {
	Signals rubric.Signals `json:"signals"`
	Latency time.Duration  `json:"-"`
	Cost    *float64       `json:"-"`
	Error   string         `json:"-"`
}

// Compute compares predictions with the entries' expected signals; the two
// slices are in the same order. labels are the label keys to report.
func Compute(expected []rubric.Signals, predicted []Prediction, labels []string) Metrics {
	m := Metrics{
		Entries: len(expected),
		Scores:  map[string]ScoreMetrics{},
		Labels:  map[string]LabelMetrics{},
	}

	var latencies []time.Duration
	var cost float64
	costKnown := true
	errs := map[string][]float64{}
	var typeRight, disclosedRight, disclosedN int
	counts := map[string]*LabelMetrics{}
	for _, key := range labels {
		counts[key] = &LabelMetrics{}
	}

	for i, want := range expected {
		p := predicted[i]
		if p.Cost != nil {
			cost += *p.Cost
		} else {
			costKnown = false
		}
		if p.Error != "" {
			m.Errors++
			continue
		}
		latencies = append(latencies, p.Latency)
		got := p.Signals

		for _, field := range rubric.ScoreFields {
			w, g := want.Score(field), got.Score(field)
			if w != nil && g != nil {
				errs[field] = append(errs[field], math.Abs(float64(*w-*g)))
			}
		}
		if want.AIDisclosed != nil && got.AIDisclosed != nil {
			disclosedN++
			if *want.AIDisclosed == *got.AIDisclosed {
				disclosedRight++
			}
		}
		if want.Type != "" {
			m.TypeN++
			if want.Type == got.Type {
				typeRight++
			}
		}
		for key, c := range counts {
			w, g := slices.Contains(want.Labels, key), slices.Contains(got.Labels, key)
			switch {
			case w && g:
				c.TruePositives++
			case g:
				c.FalsePositives++
			case w:
				c.FalseNegatives++
			}
		}
	}

	for _, field := range rubric.ScoreFields {
		e := errs[field]
		sm := ScoreMetrics{N: len(e)}
		if len(e) > 0 {
			var sum float64
			within := 0
			for _, v := range e {
				sum += v
				if v <= 10 {
					within++
				}
			}
			sm.MAE = ratio(sum, float64(len(e)))
			sm.Within10 = ratio(float64(within), float64(len(e)))
		}
		m.Scores[field] = sm
	}
	m.TypeAccuracy = ratio(float64(typeRight), float64(m.TypeN))
	m.AIDisclosed = ratio(float64(disclosedRight), float64(disclosedN))
	for key, c := range counts {
		c.Precision = ratio(float64(c.TruePositives), float64(c.TruePositives+c.FalsePositives))
		c.Recall = ratio(float64(c.TruePositives), float64(c.TruePositives+c.FalseNegatives))
		if c.Precision != nil && c.Recall != nil && *c.Precision+*c.Recall > 0 {
			c.F1 = ratio(2**c.Precision**c.Recall, *c.Precision+*c.Recall)
		}
		m.Labels[key] = *c
	}
	if costKnown && len(expected) > 0 {
		m.Cost = &cost
	}
	m.P50LatencyMS = percentile(latencies, 0.50)
	m.P95LatencyMS = percentile(latencies, 0.95)

	return m
}

func ratio(a, b float64) *float64 {
	if b == 0 {
		return nil
	}
	r := a / b

	return &r
}

// percentile is the nearest-rank percentile in milliseconds.
func percentile(values []time.Duration, p float64) *int64 {
	if len(values) == 0 {
		return nil
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	rank := int(math.Ceil(p*float64(len(sorted)))) - 1
	ms := sorted[max(rank, 0)].Milliseconds()

	return &ms
}
