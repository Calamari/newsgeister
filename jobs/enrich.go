package jobs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/ai"
	"app/services"
)

// EnrichItem takes an item that passed dedup to ready: language, signals,
// embedding, cluster. It then queues the summary. It is idempotent: a retry
// redoes only the steps whose results aren't stored.
type EnrichItem struct {
	ItemID int64 `json:"item_id"`
}

func (EnrichItem) JobName() string { return "items.enrich" }

func (EnrichItem) JobOptions() queue.Options {
	return queue.Options{
		Queue:     "enrich",
		RetryFor:  6 * time.Hour,
		MaxErrors: 5,
		Backoff:   []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute},
		Timeout:   5 * time.Minute,
	}
}

func (j EnrichItem) Handle(ctx context.Context) error {
	needsSummary, err := services.From(ctx).Enricher.Enrich(ctx, j.ItemID)
	if err != nil {
		return failIfPermanent(err)
	}
	if needsSummary {
		_, err = queue.Dispatch(ctx, SummarizeItem{ItemID: j.ItemID})
	}

	return err
}

func (j EnrichItem) Failed(ctx context.Context, err error) error {
	return services.From(ctx).Store.MarkFailed(ctx, j.ItemID, "enrichment: "+err.Error())
}

// SummarizeItem writes an item's "what" line in Language (the article's own
// when empty). Without an LLM it does nothing; items don't wait for it.
type SummarizeItem struct {
	ItemID   int64  `json:"item_id"`
	Language string `json:"language,omitempty"`
}

func (SummarizeItem) JobName() string { return "items.summarize" }

func (SummarizeItem) JobOptions() queue.Options {
	return queue.Options{
		Queue:     "summaries",
		RetryFor:  6 * time.Hour,
		MaxErrors: 3,
		Backoff:   []time.Duration{time.Minute, 10 * time.Minute},
		Timeout:   3 * time.Minute,
	}
}

func (j SummarizeItem) Handle(ctx context.Context) error {
	err := services.From(ctx).Enricher.Summarize(ctx, j.ItemID, j.Language)
	if errors.Is(err, ai.ErrDisabled) {
		return nil
	}

	return failIfPermanent(err)
}

func (j SummarizeItem) Failed(ctx context.Context, err error) error {
	slog.WarnContext(ctx, "No summary for the item.", "item", j.ItemID, "language", j.Language, "error", err)

	return nil
}

// RescoreItem scores an item with Scorer for the current rubric, for the
// backfill. Scores of the active scorer become the item's signals.
type RescoreItem struct {
	ItemID int64  `json:"item_id"`
	Scorer string `json:"scorer"`
}

func (RescoreItem) JobName() string { return "items.rescore" }

func (RescoreItem) JobOptions() queue.Options {
	return queue.Options{
		Queue:     "enrich",
		RetryFor:  6 * time.Hour,
		MaxErrors: 3,
		Backoff:   []time.Duration{30 * time.Second, 5 * time.Minute},
		Timeout:   5 * time.Minute,
	}
}

func (j RescoreItem) Handle(ctx context.Context) error {
	s := services.From(ctx)
	active := j.Scorer == s.Enricher.Scorer.Name()
	task := ai.TaskSignalsShadow
	if active {
		task = ai.TaskSignals
	}
	decider, err := s.AI.Decider(j.Scorer, task)
	if err != nil {
		return queue.Fail(err)
	}
	_, err = s.Enricher.Rescore(ctx, j.ItemID, decider, active)

	return failIfPermanent(err)
}

// failIfPermanent stops retrying errors a retry can't fix: a disabled
// provider, or a provider's answer that the request is wrong.
func failIfPermanent(err error) error {
	if err == nil {
		return nil
	}
	var status *ai.StatusError
	if errors.Is(err, ai.ErrDisabled) || (errors.As(err, &status) && !status.Retryable() && status.StatusCode != http.StatusUnauthorized) {
		return queue.Fail(err)
	}

	return err
}

// PickEvalSample offers services.Eval.DailySample random items of the last
// day for curation (the "random" eval candidates).
type PickEvalSample struct{}

func (PickEvalSample) JobName() string { return "eval.sample" }

func (PickEvalSample) Handle(ctx context.Context) error {
	s := services.From(ctx)
	now := date.Now(ctx)
	picked, err := s.Store.PickEvalSample(ctx, now, now.Add(-24*time.Hour), s.Eval.DailySample)
	if err == nil {
		slog.InfoContext(ctx, "Picked the daily eval sample.", "items", picked)
	}

	return err
}
