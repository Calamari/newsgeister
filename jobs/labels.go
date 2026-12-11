package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/ai"
	"app/internal/ai/enrich"
	"app/services"
)

// QueueLabels takes the labelling of new stories and the backfills of new
// labels, behind ingest and enrichment, so that labels never hold a story up.
const QueueLabels = "labels"

// backfillBatch is how many stories one run of a backfill labels.
const backfillBatch = 25

// BackfillLabel asks the labeller about a new label for the ready stories
// of the last days, newest first, a batch per run; each run queues the
// next until none are left. Each story's call also answers any other label
// it hasn't been asked yet.
type BackfillLabel struct {
	LabelID int64 `json:"label_id"`
}

func (BackfillLabel) JobName() string { return "labels.backfill" }

func (BackfillLabel) JobOptions() queue.Options {
	return queue.Options{
		Queue:     QueueLabels,
		RetryFor:  6 * time.Hour,
		MaxErrors: 10,
		Backoff:   []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour},
		Timeout:   10 * time.Minute,
	}
}

func (j BackfillLabel) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	labeller := svc.Enricher.Labeller
	label, found, err := svc.Store.LabelByID(ctx, j.LabelID)
	if err != nil || !found || !label.Active || labeller == nil {
		return err
	}
	since := date.Now(ctx).Add(-svc.Labels.BackfillWindow)
	ids, err := svc.Store.LabelBackfillBatch(ctx, label.Key, since, labeller.Name(), backfillBatch)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		if err := svc.Store.FinishLabelBackfill(ctx, label.ID); err != nil {
			return err
		}
		return LabelsChanged(ctx, true)
	}
	for _, id := range ids {
		err := enrich.Label(ctx, svc.Store, labeller, id)
		if errors.Is(err, ai.ErrDisabled) {
			slog.WarnContext(ctx, "The label backfill waits for a disabled labeller.", "label", label.Key, "error", err)
			return nil
		}
		if err != nil {
			return err
		}
		if err := svc.Store.AddBackfillProgress(ctx, label.ID, 1); err != nil {
			return err
		}
	}
	if err := LabelsChanged(ctx, false); err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, j)

	return err
}

// LabelItem asks the labeller about the global labels of a ready item, in
// a job of its own on the labels queue: labelling never holds an item up
// or fails it. A failure is logged and retried; when the retries run out
// the item simply has no labels yet, and a backfill or the next label
// change asks again.
type LabelItem struct {
	ItemID int64 `json:"item_id"`
}

func (LabelItem) JobName() string { return "items.label" }

func (LabelItem) JobOptions() queue.Options {
	return queue.Options{
		Queue:     QueueLabels,
		RetryFor:  6 * time.Hour,
		MaxErrors: 10,
		Backoff:   []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour},
		Timeout:   5 * time.Minute,
	}
}

func (j LabelItem) Handle(ctx context.Context) error {
	return withItemLock(ctx, "items.label", j.ItemID, func(ctx context.Context) error {
		err := services.From(ctx).Enricher.Label(ctx, j.ItemID)
		if errors.Is(err, ai.ErrDisabled) {
			slog.WarnContext(ctx, "Labelling waits for a disabled labeller.", "item", j.ItemID, "error", err)
			return nil
		}
		if err != nil {
			slog.WarnContext(ctx, "Labelling failed; it is retried.", "item", j.ItemID, "error", err)
			return failIfPermanent(err)
		}

		return LabelsChanged(ctx, false)
	})
}

func (j LabelItem) Failed(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "Labelling gave up; the item stays without labels until it is asked again.", "item", j.ItemID, "error", err)

	return nil
}

// labelsGenerationKey holds the global label generation: the streams'
// cached rankings carry it in their keys, since rules match labels.
const labelsGenerationKey = "stream.labels.generation"

// LabelsGeneration is the global label generation.
func LabelsGeneration(ctx context.Context) (int64, error) {
	generation, _, err := cache.Get[int64](ctx, labelsGenerationKey)

	return generation, err
}

// LabelsChanged moves the global label generation on, so that rankings
// cached before match the new labels. Labelled stories move it at most
// once a minute (now false), so that a busy labeller doesn't empty every
// cache; a finished backfill and a label turned on, off or merged move it
// at once.
func LabelsChanged(ctx context.Context, now bool) error {
	if !now {
		first, err := cache.Add(ctx, labelsGenerationKey+".recent", true, time.Minute)
		if err != nil || !first {
			return err
		}
	}
	_, err := cache.IncrementOrAdd(ctx, labelsGenerationKey, 1, 30*24*time.Hour)

	return err
}

// QueueAgent takes the agent's replies, which a person is waiting for
// (agent.Reply; the job lives with the agent).
const QueueAgent = "agent"
