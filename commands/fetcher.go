package commands

import (
	"context"
	"flag"
	"log/slog"
	"sync"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/task"

	"app/internal/domain"
	"app/internal/ingest"
	"app/jobs"
	"app/services"
)

// RunFetcher is the entry point of cmd/fetcher: it claims due sources, fetches
// their feeds and queues their new items, until stopped. Several fetchers may
// run at once; each source is claimed by one.
type RunFetcher struct {
	once bool
}

func (*RunFetcher) Name() string { return "fetcher:run" }
func (*RunFetcher) Description() string {
	return "Fetch due feeds until stopped (--once: fetch what is due, then exit)"
}
func (*RunFetcher) LongRunning() bool { return true }

func (f *RunFetcher) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&f.once, "once", false, "Fetch every source that is due now, then exit")
}

func (f *RunFetcher) Run(ctx context.Context, c *console.Console) error {
	settings := services.From(ctx).Fetcher
	fetcher := newFetcher(ctx)

	for {
		total, err := fetchDue(ctx, fetcher, settings)
		if f.once {
			c.Successf("Fetched %d sources: %d new items, %d failed.", total.sources, total.newItems, total.failed)
			return err
		}
		if ctx.Err() != nil {
			slog.InfoContext(ctx, "Fetcher stopped.")
			return nil
		}
		if err != nil {
			slog.ErrorContext(ctx, "Fetcher round failed.", "error", err)
		}

		select {
		case <-ctx.Done():
			slog.InfoContext(ctx, "Fetcher stopped.")
			return nil
		case <-time.After(settings.Idle):
		}
	}
}

// newFetcher wires ingest.Fetcher to the app's database, queue and clock.
func newFetcher(ctx context.Context) *ingest.Fetcher {
	s := services.From(ctx)

	return &ingest.Fetcher{
		Config:      s.Ingest,
		Client:      s.Client,
		Store:       s.Store,
		Schedule:    s.Ingest.Schedule(),
		Transaction: db.Transaction,
		Enqueue: func(ctx context.Context, itemIDs []int64) error {
			return jobs.EnqueueItems(ctx, itemIDs, s.Ingest.HostDelay)
		},
		Now: date.Now,
	}
}

type fetchTotals struct {
	sources, newItems, failed int
}

// fetchDue claims and fetches batches of due sources until none is due.
func fetchDue(ctx context.Context, fetcher *ingest.Fetcher, settings services.Fetcher) (fetchTotals, error) {
	var (
		mu     sync.Mutex
		totals fetchTotals
	)

	for ctx.Err() == nil {
		sources, err := fetcher.ClaimDue(ctx, settings.BatchSize, settings.Lease)
		if err != nil || len(sources) == 0 {
			return totals, err
		}

		err = task.Each(ctx, sources, settings.Concurrency, func(ctx context.Context, src domain.Source) error {
			poll, err := fetcher.Poll(ctx, src)
			logPoll(ctx, src, poll, err)

			mu.Lock()
			defer mu.Unlock()
			totals.sources++
			totals.newItems += poll.NewItems
			if poll.Err != nil || err != nil {
				totals.failed++
			}

			return nil
		})
		if err != nil {
			return totals, err
		}
	}

	return totals, nil
}

func logPoll(ctx context.Context, src domain.Source, poll ingest.Poll, err error) {
	attrs := []any{"source", src.ID, "url", src.URL}
	switch {
	case err != nil:
		slog.ErrorContext(ctx, "Recording the fetch failed.", append(attrs, "error", err)...)
	case poll.Err != nil:
		slog.WarnContext(ctx, "Feed fetch failed.", append(attrs, "error", poll.Err, "failures", src.ConsecutiveFailures+1)...)
	default:
		slog.InfoContext(ctx, "Feed fetched.", append(attrs, "entries", poll.Entries, "new", poll.NewItems, "not_modified", poll.NotModified)...)
	}
}
