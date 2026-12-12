package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/jobs"
	"app/services"
)

// ImagesBackfill queues the fetching of pictures for recent items that
// have none yet: items from before pictures were fetched, or (with
// --failed) those whose picture failed or was skipped.
type ImagesBackfill struct {
	since  string
	limit  int
	failed bool
}

func (*ImagesBackfill) Name() string { return "images:backfill" }
func (*ImagesBackfill) Description() string {
	return "Queue picture fetches for recent items without one (--since=7d, --failed)"
}

func (b *ImagesBackfill) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.since, "since", "7d", "Items created within this long ago, e.g. 7d or 36h")
	flags.IntVar(&b.limit, "limit", 10000, "Queue at most this many items")
	flags.BoolVar(&b.failed, "failed", false, "Also try again the items whose picture failed or was skipped")
}

func (b *ImagesBackfill) Run(ctx context.Context, c *console.Console) error {
	age, err := parseAge(b.since)
	if err != nil {
		return err
	}
	ids, err := services.From(ctx).Store.ItemsWithoutImages(ctx, date.Now(ctx).Add(-age), b.failed, b.limit)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := queue.Dispatch(ctx, jobs.FetchItemImage{ItemID: id}); err != nil {
			return err
		}
	}
	c.Successf("Queued %d items for their pictures on the images queue. Run `make worker` to work through them.", len(ids))

	return nil
}
