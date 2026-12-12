package evals_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"app/internal/ai"
	"app/internal/ai/decide"
	"app/internal/ai/rubric"
	"app/internal/evals"
)

type runStore struct {
	saved int
}

func (*runStore) Labels(context.Context) ([]rubric.Label, error) { return nil, nil }

func (*runStore) EvalEntries(context.Context, string, string) ([]evals.Entry, error) {
	return []evals.Entry{{ID: 1, Title: "One", Content: "Text"}, {ID: 2, Title: "Two", Content: "Text"}}, nil
}

func (s *runStore) SaveRun(context.Context, evals.Run) (int64, error) {
	s.saved++
	return int64(s.saved), nil
}

type overBudget struct{ calls int }

func (*overBudget) Name() string { return "llm-sonnet" }

func (d *overBudget) Decide(context.Context, string, []decide.Question) (decide.Decision, error) {
	d.calls++
	return decide.Decision{}, fmt.Errorf("anthropic: %w", ai.ErrOverBudget)
}

func TestAnEvalRunStopsWhenTheProviderIsOff(t *testing.T) {
	store, decider := &runStore{}, &overBudget{}
	runner := &evals.Runner{Store: store, Now: func(context.Context) time.Time { return time.Now() }}

	_, err := runner.Run(context.Background(), decider, "dev")

	if !errors.Is(err, ai.ErrDisabled) {
		t.Errorf("err = %v, want the provider's", err)
	}
	if store.saved != 0 || decider.calls != 1 {
		t.Errorf("saved %d runs after %d calls; want none after the first", store.saved, decider.calls)
	}
}
