package evals

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"app/internal/ai"
	"app/internal/ai/decide"
	"app/internal/ai/enrich"
	"app/internal/ai/rubric"
)

// Task names what a run evaluates; signals is the only one so far.
const TaskSignals = "signals"

// Entry is an article an admin scored by hand.
type Entry struct {
	ID            int64          `json:"id"`
	ItemID        *int64         `json:"itemId"`
	Title         string         `json:"title"`
	SourceTitle   string         `json:"sourceTitle"`
	URL           string         `json:"url"`
	Language      string         `json:"language"`
	Content       string         `json:"content"`
	Expected      rubric.Signals `json:"expected"`
	RubricVersion string         `json:"rubricVersion"`
	Split         string         `json:"split"`
	Origin        string         `json:"origin"`
	LabelledBy    string         `json:"labelledBy"`
	Notes         string         `json:"notes"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

// Run is one scorer's pass over a split.
type Run struct {
	ID            int64
	Task          string
	Scorer        string
	Model         string
	Split         string
	RubricVersion string
	Metrics       Metrics
	Results       []Result
	CreatedAt     time.Time
}

// Result is one entry's prediction in a run.
type Result struct {
	EntryID   int64
	Predicted *rubric.Signals
	Latency   time.Duration
	Cost      *float64
	Error     string
}

// Store is the database side of the eval set.
type Store interface {
	Labels(ctx context.Context) ([]rubric.Label, error)
	// EvalEntries returns the entries of split ("all" for both) made with
	// rubricVersion.
	EvalEntries(ctx context.Context, split, rubricVersion string) ([]Entry, error)
	SaveRun(ctx context.Context, run Run) (int64, error)
}

// Runner scores eval entries and records the run.
type Runner struct {
	Store Store
	Now   func(ctx context.Context) time.Time
}

// Run scores every entry of split for the current rubric with decider,
// stores the run and its results, and returns it.
// ErrNoEntries means the split has no entries for the current rubric.
var ErrNoEntries = errors.New("no eval entries")

func (r *Runner) Run(ctx context.Context, decider decide.Decider, split string) (Run, error) {
	entries, err := r.Store.EvalEntries(ctx, split, rubric.Version)
	if err != nil {
		return Run{}, err
	}
	if len(entries) == 0 {
		return Run{}, ErrNoEntries
	}
	labels, err := r.Store.Labels(ctx)
	if err != nil {
		return Run{}, err
	}

	run := Run{Task: TaskSignals, Scorer: decider.Name(), Split: split, RubricVersion: rubric.Version, CreatedAt: r.Now(ctx)}
	expected := make([]rubric.Signals, len(entries))
	predictions := make([]Prediction, len(entries))
	for i, entry := range entries {
		expected[i] = entry.Expected

		meter := &ai.Meter{}
		score, err := enrich.Rate(ai.WithMeter(ctx, meter), r.Store, decider, entry.Title, entry.Content)
		result := Result{EntryID: entry.ID, Latency: score.Latency, Cost: meter.Cost()}
		if errors.Is(err, ai.ErrDisabled) {
			// The provider is off (no key, or the day's budget is spent):
			// every entry would fail the same way, and a run of errors
			// would only clutter the comparison.
			return Run{}, err
		}
		if err != nil {
			result.Error = err.Error()
			slog.WarnContext(ctx, "Eval entry not scored.", "entry", entry.ID, "scorer", decider.Name(), "error", err)
		} else {
			result.Predicted = &score.Signals
			run.Model = score.Model
		}
		run.Results = append(run.Results, result)
		predictions[i] = Prediction{Latency: result.Latency, Cost: result.Cost, Error: result.Error}
		if result.Predicted != nil {
			predictions[i].Signals = *result.Predicted
		}
	}

	keys := make([]string, len(labels))
	for i, l := range labels {
		keys[i] = l.Key
	}
	run.Metrics = Compute(expected, predictions, keys)
	run.ID, err = r.Store.SaveRun(ctx, run)

	return run, err
}
