package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/date"

	"app/internal/ai/rubric"
	"app/internal/evals"
	"app/services"
)

// RunEval is the entry point of cmd/eval: it scores the eval set with one
// scorer and stores the run with its metrics (architecture §7.1).
type RunEval struct {
	task   string
	scorer string
	split  string
}

func (*RunEval) Name() string        { return "eval:run" }
func (*RunEval) Description() string { return "Score the eval set with a scorer and store the run" }

func (r *RunEval) Flags(flags *flag.FlagSet) {
	flags.StringVar(&r.task, "task", evals.TaskSignals, "What to evaluate (signals)")
	flags.StringVar(&r.scorer, "scorer", "", "Scorer, e.g. laya-multilingual or llm-sonnet (default: the active one)")
	flags.StringVar(&r.split, "split", "dev", "Entries to score: dev, test or all")
}

// TaskEval is the task eval runs log their model calls under.
const TaskEval = "eval_signals"

func (r *RunEval) Run(ctx context.Context, c *console.Console) error {
	if r.task != evals.TaskSignals {
		return fmt.Errorf("--task: only %q can be evaluated so far", evals.TaskSignals)
	}
	switch r.split {
	case "dev", "test", "all":
	default:
		return fmt.Errorf("--split: use dev, test or all")
	}

	s := services.From(ctx)
	scorer := r.scorer
	if scorer == "" {
		scorer = s.Enricher.Scorer.Name()
	}
	decider, err := s.AI.Decider(scorer, TaskEval)
	if err != nil {
		return err
	}

	runner := &evals.Runner{Store: s.Store, Now: date.Now}
	run, err := runner.Run(ctx, decider, r.split)
	if errors.Is(err, evals.ErrNoEntries) {
		c.Warnf("No eval entries in the %s split for rubric %s yet: add some on /admin/eval.", r.split, rubric.Version)
		return nil
	}
	if err != nil {
		return err
	}

	m := run.Metrics
	c.Successf("Run %d: %s on %d %s entries (rubric %s), %d errors.", run.ID, run.Scorer, m.Entries, run.Split, rubric.Version, m.Errors)
	rows := [][]string{}
	for _, field := range rubric.ScoreFields {
		sm := m.Scores[field]
		rows = append(rows, []string{field, number(sm.MAE, 1), percent(sm.Within10), fmt.Sprint(sm.N)})
	}
	c.Table([]string{"Score", "MAE", "Within ±10", "Entries"}, rows)
	c.Line(fmt.Sprintf("Type accuracy: %s · cost: %s · latency p50 %s, p95 %s",
		percent(m.TypeAccuracy), dollars(m.Cost), millis(m.P50LatencyMS), millis(m.P95LatencyMS)))

	return nil
}

func number(v *float64, decimals int) string {
	if v == nil {
		return "–"
	}

	return fmt.Sprintf("%.*f", decimals, *v)
}

func percent(v *float64) string {
	if v == nil {
		return "–"
	}

	return fmt.Sprintf("%.0f %%", *v*100)
}

func dollars(v *float64) string {
	if v == nil {
		return "unknown"
	}

	return fmt.Sprintf("$%.4f", *v)
}

func millis(v *int64) string {
	if v == nil {
		return "–"
	}

	return fmt.Sprintf("%d ms", *v)
}
