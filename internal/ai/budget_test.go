package ai_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"app/internal/ai"
)

func TestTheDailyBudgetStopsEveryModelCall(t *testing.T) {
	g, log, _ := testGateway(t)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	g.Now = func(context.Context) time.Time { return now }
	g.Config.Prices["anthropic/priced"] = ai.Price{Input: 1_000_000, Output: 0} // $1 per token
	reads := 0
	var since time.Time
	g.DailyBudget = 2
	g.Spent = func(_ context.Context, from time.Time) (float64, error) {
		reads++
		since = from
		return 0.5, nil
	}
	call := func() error {
		return g.Do(context.Background(), ai.TaskSummary, "anthropic", "priced", func(context.Context) (ai.Usage, error) {
			return ai.Tokens(1, 0), nil
		})
	}

	// $0.50 spent: one call of $1 goes, the next brings the day to $2.50.
	if err := call(); err != nil {
		t.Fatal(err)
	}
	if !since.Equal(time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the day's spend is read from %v", since)
	}
	if err := call(); err != nil {
		t.Fatal(err)
	}
	err := call()
	if !errors.Is(err, ai.ErrOverBudget) || !errors.Is(err, ai.ErrDisabled) {
		t.Fatalf("over the budget: %v", err)
	}
	if len(log.calls) != 2 || reads != 1 {
		t.Errorf("%d calls made, spend read %d times", len(log.calls), reads)
	}

	// A new UTC day starts from what the log says.
	now = now.Add(15 * time.Hour)
	if err := call(); err != nil || reads != 2 {
		t.Errorf("the next day: %v, %d reads", err, reads)
	}

	// Without a budget nothing is read.
	g.DailyBudget = 0
	if err := call(); err != nil || reads != 2 {
		t.Errorf("without a cap: %v, %d reads", err, reads)
	}
}
