package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/ai"
	"app/services"
)

// EnrichItem takes an item that passed dedup to ready: language, signals,
// embedding, cluster. It then queues the summary, the shadow score and
// the labels. It is idempotent: a retry redoes only the steps whose
// results aren't stored.
type EnrichItem struct {
	ItemID int64 `json:"item_id"`
}

func (EnrichItem) JobName() string { return "items.enrich" }

// JobOptions retry for up to six hours, with waits of up to an hour, so an
// item outlives a Laya restart or a provider outage.
func (EnrichItem) JobOptions() queue.Options {
	return queue.Options{
		Queue:     "enrich",
		RetryFor:  6 * time.Hour,
		MaxErrors: 10,
		Backoff:   []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour},
		Timeout:   5 * time.Minute,
	}
}

func (j EnrichItem) Handle(ctx context.Context) error {
	return withItemLock(ctx, "items.enrich", j.ItemID, func(ctx context.Context) error {
		next, err := services.From(ctx).Enricher.Enrich(ctx, j.ItemID)
		if errors.Is(err, ai.ErrDisabled) {
			slog.WarnContext(ctx, "Enrichment waits for a disabled provider.", "item", j.ItemID, "error", err)
			return nil
		}
		if err != nil {
			return failIfPermanent(err)
		}
		if next.Summary {
			if _, err := queue.Dispatch(ctx, SummarizeItem{ItemID: j.ItemID}); err != nil {
				return err
			}
		}
		if next.Shadow {
			if _, err := queue.Dispatch(ctx, ShadowScoreItem{ItemID: j.ItemID}); err != nil {
				return err
			}
		}
		if next.Labels {
			// Labelling never fails the item: the next label change or
			// backfill asks again.
			if _, err := queue.Dispatch(ctx, LabelItem{ItemID: j.ItemID}); err != nil {
				slog.WarnContext(ctx, "The item's labelling wasn't queued.", "item", j.ItemID, "error", err)
			}
		}

		return nil
	})
}

func (j EnrichItem) Failed(ctx context.Context, err error) error {
	return services.From(ctx).Store.MarkEnrichmentFailed(ctx, j.ItemID, "enrichment: "+err.Error())
}

// withItemLock runs fn unless another job holds the item's lock, so that
// duplicate jobs (backfill, sweeper, a second worker) don't ask the deciders
// twice or cluster the item twice. A duplicate is dropped: the job holding
// the lock finishes the item or retries it. The lock outlives the job's
// timeout in case a worker dies with it.
func withItemLock(ctx context.Context, name string, id int64, fn func(ctx context.Context) error) error {
	acquired, err := cache.Lock(fmt.Sprintf("%s:%d", name, id), 10*time.Minute).Run(ctx, fn)
	if err != nil {
		return err
	}
	if !acquired {
		slog.InfoContext(ctx, "Another job is working on the item; dropping this one.", "job", name, "item", id)
	}

	return nil
}

// ShadowScoreItem scores an item with the shadow scorer, in a job of its own
// so that a slow or failing shadow can't hold up or fail the item.
type ShadowScoreItem struct {
	ItemID int64 `json:"item_id"`
}

func (ShadowScoreItem) JobName() string { return "items.shadow" }

func (ShadowScoreItem) JobOptions() queue.Options {
	return queue.Options{
		Queue:     "shadow",
		RetryFor:  6 * time.Hour,
		MaxErrors: 3,
		Backoff:   []time.Duration{5 * time.Minute, 30 * time.Minute},
		Timeout:   5 * time.Minute,
	}
}

func (j ShadowScoreItem) Handle(ctx context.Context) error {
	return withItemLock(ctx, "items.shadow", j.ItemID, func(ctx context.Context) error {
		err := services.From(ctx).Enricher.ShadowScore(ctx, j.ItemID)
		if errors.Is(err, ai.ErrDisabled) {
			return nil
		}

		return failIfPermanent(err)
	})
}

func (j ShadowScoreItem) Failed(ctx context.Context, err error) error {
	slog.WarnContext(ctx, "No shadow score for the item.", "item", j.ItemID, "error", err)

	return nil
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

// TranslateSummary puts an item's summary into a reader's language, for the
// stream. Without an LLM it does nothing; the stream shows the summary in the
// article's language meanwhile.
type TranslateSummary struct {
	ItemID   int64  `json:"item_id"`
	Language string `json:"language"`
}

func (TranslateSummary) JobName() string { return "items.translate" }

func (TranslateSummary) JobOptions() queue.Options {
	return queue.Options{
		Queue:     "summaries",
		RetryFor:  time.Hour,
		MaxErrors: 3,
		Backoff:   []time.Duration{time.Minute, 10 * time.Minute},
		Timeout:   time.Minute,
	}
}

func (j TranslateSummary) Handle(ctx context.Context) error {
	err := services.From(ctx).Enricher.Translate(ctx, j.ItemID, j.Language)
	if errors.Is(err, ai.ErrDisabled) {
		return nil
	}

	return failIfPermanent(err)
}

func (j TranslateSummary) Failed(ctx context.Context, err error) error {
	slog.WarnContext(ctx, "No translated summary for the item.", "item", j.ItemID, "language", j.Language, "error", err)

	return nil
}

// QueueTranslation queues the translation of an item's summary unless one
// was queued within the hour.
func QueueTranslation(ctx context.Context, itemID int64, language string) error {
	added, err := cache.Add(ctx, fmt.Sprintf("items.translate:%d:%s", itemID, language), true, time.Hour)
	if err != nil || !added {
		return err
	}
	_, err = queue.Dispatch(ctx, TranslateSummary{ItemID: itemID, Language: language})

	return err
}

// RescoreItem scores an item with Scorer for the current rubric, for the
// backfill of a second scorer. For the active scorer it enriches the item.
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
	if j.Scorer == s.Enricher.Scorer.Name() {
		return EnrichItem{ItemID: j.ItemID}.Handle(ctx)
	}
	decider, err := s.AI.Decider(j.Scorer, ai.TaskSignalsShadow)
	if err != nil {
		return queue.Fail(err)
	}

	return withItemLock(ctx, "items.shadow", j.ItemID, func(ctx context.Context) error {
		return failIfPermanent(s.Enricher.Rescore(ctx, j.ItemID, decider))
	})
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
