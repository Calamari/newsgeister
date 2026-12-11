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

// The cap is about money: calls to models without a price (Laya, the
// fake provider, local scoring) go through when the day's budget is
// spent.
func TestTheDailyBudgetLeavesFreeModelsAlone(t *testing.T) {
	g, log, _ := testGateway(t)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	g.Now = func(context.Context) time.Time { return now }
	g.DailyBudget = 25
	g.Spent = func(context.Context, time.Time) (float64, error) { return 25.01, nil }
	for _, route := range [][2]string{{"laya", "multilingual"}, {"fake", "fake"}, {"laya", "a-model-without-a-price"}} {
		err := g.Do(context.Background(), "signals", route[0], route[1], func(context.Context) (ai.Usage, error) {
			return ai.Tokens(1000, 0), nil
		})
		if err != nil {
			t.Errorf("%s/%s, which costs nothing, is refused: %v", route[0], route[1], err)
		}
	}
	// A paid provider's model, even one missing from the price table, is
	// capped.
	for _, model := range []string{"claude-haiku-5-5", "a-new-model"} {
		err := g.Do(context.Background(), ai.TaskSummary, "anthropic", model, func(context.Context) (ai.Usage, error) {
			return ai.Tokens(1, 0), nil
		})
		if !errors.Is(err, ai.ErrOverBudget) {
			t.Errorf("anthropic/%s over the budget: %v", model, err)
		}
	}
	if len(log.calls) != 3 {
		t.Errorf("%d calls made, want the 3 free ones", len(log.calls))
	}
}

// A failed read of the spend goes on with what is known: an overspend the
// gateway knows of keeps refusing; a spend never read lets calls through.
func TestAFailedSpendReadKeepsAKnownOverspend(t *testing.T) {
	g, log, _ := testGateway(t)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	g.Now = func(context.Context) time.Time { return now }
	g.DailyBudget = 2
	fail := true
	g.Spent = func(context.Context, time.Time) (float64, error) {
		if fail {
			return 0, errors.New("statement timeout")
		}
		return 30, nil
	}
	call := func() error {
		return g.Do(context.Background(), ai.TaskSummary, "anthropic", "claude-haiku-5-5", func(context.Context) (ai.Usage, error) {
			return ai.Tokens(1, 0), nil
		})
	}
	// Never read: the call goes.
	if err := call(); err != nil {
		t.Fatalf("never read: %v", err)
	}
	fail = false
	now = now.Add(budgetRetry)
	if err := call(); !errors.Is(err, ai.ErrOverBudget) {
		t.Fatalf("want over budget, got %v", err)
	}
	fail = true
	now = now.Add(2 * time.Minute)
	before := len(log.calls)
	for range 5 {
		now = now.Add(budgetRetry)
		_ = call()
	}
	if n := len(log.calls) - before; n > 0 {
		t.Errorf("$30 spent of a $2 cap, but %d calls went out once the spend could not be read again", n)
	}
}

// budgetRetry is how soon the gateway reads the spend again after a
// failed read (budget.go).
const budgetRetry = 10 * time.Second

// One read at a time, bounded by a timeout, and without holding the lock:
// a slow read doesn't stall other calls, which go on with what is known.
func TestASlowSpendReadDoesNotStallOtherCalls(t *testing.T) {
	g, _, _ := testGateway(t)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	g.Now = func(context.Context) time.Time { return now }
	g.DailyBudget = 25
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	var deadline bool
	g.Spent = func(ctx context.Context, _ time.Time) (float64, error) {
		_, deadline = ctx.Deadline()
		started <- struct{}{}
		<-release
		return 1, nil
	}
	call := func() error {
		return g.Do(context.Background(), ai.TaskSummary, "anthropic", "claude-haiku-5-5", func(context.Context) (ai.Usage, error) {
			return ai.Tokens(1, 0), nil
		})
	}
	first := make(chan error, 1)
	go func() { first <- call() }()
	<-started
	done := make(chan error, 1)
	go func() { done <- call() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the second call: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a call waited for another's read of the spend")
	}
	close(release)
	if err := <-first; err != nil {
		t.Errorf("the first call: %v", err)
	}
	if !deadline {
		t.Error("the spend is read without a timeout")
	}
}
