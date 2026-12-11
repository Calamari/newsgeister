package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/ai"
	"app/internal/ai/enrich"
	"app/services"
)

// QueueLabels takes the backfills of new labels, behind ingest and
// enrichment: new stories are labelled in enrichment first.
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
		return svc.Store.FinishLabelBackfill(ctx, label.ID)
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
	_, err = queue.Dispatch(ctx, j)

	return err
}

// QueueAgent takes the agent's replies, which a person is waiting for
// (agent.Reply; the job lives with the agent).
const QueueAgent = "agent"
