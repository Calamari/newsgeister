package ai

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrOverBudget is returned for every call once the day's model spend has
// reached the gateway's DailyBudget. It is ErrDisabled too, so callers
// treat it as a provider that is off for now: enrichment waits for the
// sweeper, the agent says it can't answer.
var ErrOverBudget = fmt.Errorf("%w: the daily budget for model calls is spent", ErrDisabled)

// budgetRefresh is how often the gateway reads the day's spend again from
// the call log; between reads it adds its own calls' costs. Several
// processes share the budget, so it can be overrun by what they spend in
// this time.
const budgetRefresh = time.Minute

// budget is the gateway's view of the day's spend.
type budget struct {
	mu     sync.Mutex
	day    time.Time
	spent  float64
	read   time.Time
	warned bool
}

// allow reports whether another call may start: what the calls of the
// current UTC day cost is below limit. A failed read of the spend lets the
// call through (and is logged): the cap is a guard, not the gate of every
// call.
func (g *Gateway) allow(ctx context.Context) error {
	if g.DailyBudget <= 0 || g.Spent == nil {
		return nil
	}
	now := g.Now(ctx).UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	b := &g.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.day.Equal(day) || now.Sub(b.read) >= budgetRefresh || now.Before(b.read) {
		spent, err := g.Spent(context.WithoutCancel(ctx), day)
		if err != nil {
			slog.ErrorContext(ctx, "Reading the day's model spend failed; the call goes ahead.", "error", err)
			return nil
		}
		if !b.day.Equal(day) {
			b.warned = false
		}
		b.day, b.spent, b.read = day, spent, now
	}
	if b.spent < g.DailyBudget {
		return nil
	}
	if !b.warned {
		slog.WarnContext(ctx, "The daily budget for model calls is spent: no more calls until midnight UTC.",
			"budget_usd", g.DailyBudget, "spent_usd", b.spent)
		b.warned = true
	}

	return ErrOverBudget
}

// spend adds a call's cost to the day's spend.
func (g *Gateway) spend(at time.Time, cost *float64) {
	if cost == nil || g.DailyBudget <= 0 {
		return
	}
	b := &g.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	at = at.UTC()
	if !at.Before(b.day) && at.Before(b.day.Add(24*time.Hour)) {
		b.spent += *cost
	}
}
