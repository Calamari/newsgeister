package jobs

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/internal/ingest"
	"app/internal/store"
	"app/services"
)

// ProcessItem takes an item from discovered to extracted (fetch, extract,
// dedup) and queues its enrichment.
// It is idempotent: a run after a crash continues from the item's state.
type ProcessItem struct {
	ItemID int64 `json:"item_id"`
	// Preview items belong to a source someone is looking at in "Add a
	// source"; their enrichment goes to the enrich-preview queue, ahead of
	// the backlog.
	Preview bool `json:"preview,omitempty"`
}

func (ProcessItem) JobName() string { return "items.process" }

// Releases for a busy host don't count as errors: an item may wait a while
// for its turn, and fails for good after four errors.
func (ProcessItem) JobOptions() queue.Options {
	return queue.Options{
		RetryFor:  6 * time.Hour,
		MaxErrors: 4,
		Backoff:   []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute},
		Timeout:   2 * time.Minute,
	}
}

func (j ProcessItem) Handle(ctx context.Context) error {
	processor := *services.From(ctx).Processor
	enrich := EnqueueEnrichment
	if j.Preview {
		enrich = enqueuePreviewEnrichment
	}
	// An item that passed dedup goes on to its enrichment and, beside it,
	// its picture; a preview item to its enrichment only (its tile in "Add
	// a source" shows the generated cover).
	processor.Enrich = func(ctx context.Context, id int64) error {
		if err := enrich(ctx, id); err != nil || j.Preview {
			return err
		}
		return EnqueueImage(ctx, id)
	}
	// The articles an expanded digest links to start at once: they are on
	// other hosts than each other, so they don't queue up on one.
	processor.Enqueue = func(ctx context.Context, ids []int64) error { return EnqueueItems(ctx, ids, 0) }
	err := processor.Process(ctx, j.ItemID)

	// The database queue hands out the oldest job first, so a backlog of one
	// host's items would keep every worker queueing for that host. A random
	// extra delay spreads them out and lets other hosts' items through.
	var busy *ingest.BusyError
	if errors.As(err, &busy) {
		return queue.Release(busy.RetryAfter + rand.N(time.Minute))
	}

	return err
}

func (j ProcessItem) Failed(ctx context.Context, err error) error {
	return services.From(ctx).Processor.Fail(ctx, j.ItemID, err)
}

// EnqueueItems queues a ProcessItem job per item. A source's new items
// usually share a host, so their jobs start spacing apart rather than all at
// once: workers would otherwise queue up on that host's politeness delay.
func EnqueueItems(ctx context.Context, itemIDs []int64, spacing time.Duration) error {
	if spacing <= 0 {
		items := make([]ProcessItem, len(itemIDs))
		for i, id := range itemIDs {
			items[i] = ProcessItem{ItemID: id}
		}
		_, err := queue.Bulk(ctx, items)

		return err
	}

	for i, id := range itemIDs {
		if _, err := queue.Delay(time.Duration(i)*spacing).Dispatch(ctx, ProcessItem{ItemID: id}); err != nil {
			return err
		}
	}

	return nil
}

// EnqueueEnrichment queues an item's enrichment. Inside a transaction the
// job is pushed after the commit.
func EnqueueEnrichment(ctx context.Context, id int64) error {
	_, err := queue.Dispatch(ctx, EnrichItem{ItemID: id})

	return err
}

func enqueuePreviewEnrichment(ctx context.Context, id int64) error {
	_, err := queue.OnQueue(QueueEnrichPreview).Dispatch(ctx, EnrichItem{ItemID: id})

	return err
}

// PruneRawHTML deletes stored article HTML past its retention.
type PruneRawHTML struct{}

func (PruneRawHTML) JobName() string { return "raw-html.prune" }

func (PruneRawHTML) Handle(ctx context.Context) error {
	_, err := services.From(ctx).RawHTML.Prune(ctx)

	return err
}

// SweepItems re-queues items whose job was lost: unfinished, and untouched by
// any job for services.Sweeper.After. ProcessItem continues from the item's
// state, so an item that still had a job is only processed once more.
type SweepItems struct{}

func (SweepItems) JobName() string { return "items.sweep" }

func (SweepItems) Handle(ctx context.Context) error {
	s := services.From(ctx)

	return db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx)
		ids, err := s.Store.StuckItems(ctx, now.Add(-s.Sweeper.After), now.Add(-s.Sweeper.EnrichAfter), s.Sweeper.Limit)
		if err != nil || len(ids) == 0 {
			return err
		}
		slog.InfoContext(ctx, "Re-queued items whose job was lost.", "items", len(ids))

		return EnqueueItems(ctx, ids, 0)
	})
}

// RunFailedItemAgain sets a failed item to run again from the step it
// failed at and queues that step's job: EnrichItem after a failed
// enrichment, ProcessItem after a failed fetch, extraction or dedup. Both
// scoring:backfill --item and the admin's "Run again" use it. The job is
// pushed when the transaction commits.
func RunFailedItemAgain(ctx context.Context, id int64) (store.FailedItem, error) {
	var item store.FailedItem
	err := db.Transaction(ctx, func(ctx context.Context) error {
		var err error
		item, err = services.From(ctx).Store.RunFailedItemAgain(ctx, id)
		if err != nil {
			return err
		}
		var job any = ProcessItem{ItemID: id}
		if item.Step == store.StepEnrichment {
			job = EnrichItem{ItemID: id}
		}
		_, err = queue.Dispatch(ctx, job)

		return err
	})

	return item, err
}
