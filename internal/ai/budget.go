package ai

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrOverBudget is returned for every call to a paid model once the day's
// model spend has reached the gateway's DailyBudget. It is ErrDisabled too,
// so callers treat it as a provider that is off for now: enrichment waits
// for the sweeper, the agent says it can't answer. Calls to models without
// a price (Laya, local scoring) are never refused: they cost nothing.
var ErrOverBudget = fmt.Errorf("%w: the daily budget for model calls is spent", ErrDisabled)

// budgetRefresh is how often the gateway reads the day's spend again from
// the call log; between reads it adds its own calls' costs. Several
// processes share the budget, so it can be overrun by what they spend in
// this time.
const budgetRefresh = time.Minute

// budgetReadTimeout bounds one read of the day's spend, and budgetRetry
// is how soon a read is tried again after one failed.
const (
	budgetReadTimeout = 2 * time.Second
	budgetRetry       = 10 * time.Second
)

// budget is the gateway's view of the day's spend.
type budget struct {
	mu    sync.Mutex
	day   time.Time
	spent float64
	// known is whether the day's spend was read successfully at least
	// once; read is when it was last, tried when a read last started.
	known      bool
	read       time.Time
	tried      time.Time
	refreshing bool
	warned     bool
}

// allow reports whether another call to provider's model may start: the
// model isn't paid for (Config.Paid), or what the calls of the current UTC
// day cost is below the budget. The spend is read again every
// budgetRefresh, by one caller at a time and without holding the lock;
// the others go on with what is known. A failed read falls back to what
// is known: over the budget refuses; never read today lets the call
// through, with a warning (the cap is a guard, not the gate of every
// call).
func (g *Gateway) allow(ctx context.Context, provider, model string) error {
	if g.DailyBudget <= 0 || g.Spent == nil || !g.Config.Paid(provider, model) {
		return nil
	}
	now := g.Now(ctx).UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	b := &g.budget
	b.mu.Lock()
	if !b.day.Equal(day) {
		b.day, b.spent, b.known, b.warned = day, 0, false, false
	}
	stale := !b.known || now.Sub(b.read) >= budgetRefresh || now.Before(b.read)
	if stale && !b.refreshing && (now.Sub(b.tried) >= budgetRetry || now.Before(b.tried)) {
		b.refreshing, b.tried = true, now
		b.mu.Unlock()
		read, cancel := context.WithTimeout(context.WithoutCancel(ctx), budgetReadTimeout)
		spent, err := g.Spent(read, day)
		cancel()
		b.mu.Lock()
		b.refreshing = false
		switch {
		case err != nil && b.known:
			slog.ErrorContext(ctx, "Reading the day's model spend failed; going on with the last known spend.",
				"error", err, "spent_usd", b.spent)
		case err != nil:
			slog.WarnContext(ctx, "Reading the day's model spend failed and it was never read today; the call goes ahead.",
				"error", err)
		case b.day.Equal(day):
			b.spent, b.read, b.known = spent, now, true
		}
	}
	defer b.mu.Unlock()
	if b.spent < g.DailyBudget {
		return nil
	}
	if !b.warned {
		slog.WarnContext(ctx, "The daily budget for model calls is spent: no more paid calls until midnight UTC.",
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
