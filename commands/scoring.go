package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/ingest"
	"app/internal/store"
	"app/jobs"
	"app/services"
)

// ScoringBackfill queues scoring for items that lack it: items from before
// phase 2 (signals, embedding, cluster), a second scorer's scores, (with
// --failed) items whose enrichment ran out of retries, or (with --item)
// the failed items named.
type ScoringBackfill struct {
	since  string
	scorer string
	limit  int
	failed bool
	items  []int64
}

func (*ScoringBackfill) Name() string { return "scoring:backfill" }
func (*ScoringBackfill) Description() string {
	return "Queue scoring for items without scores (--since=7d, --scorer=name, --failed, --item=id)"
}

func (b *ScoringBackfill) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.since, "since", "7d", "Items created within this long ago, e.g. 7d or 36h")
	flags.StringVar(&b.scorer, "scorer", "", "Scorer to score with (default: the active one)")
	flags.IntVar(&b.limit, "limit", 10000, "Queue at most this many items")
	flags.BoolVar(&b.failed, "failed", false, "Re-run items whose enrichment failed after all retries")
	flags.Func("item", "Run this failed item again from the step it failed at (repeatable, or ids separated by commas)",
		func(value string) error {
			for part := range strings.SplitSeq(value, ",") {
				id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
				if err != nil || id <= 0 {
					return fmt.Errorf("%q is not an item id", part)
				}
				b.items = append(b.items, id)
			}
			return nil
		})
}

func (b *ScoringBackfill) Run(ctx context.Context, c *console.Console) error {
	if len(b.items) > 0 {
		if b.failed || b.scorer != "" {
			return errors.New("--item runs the named items again; leave out --failed and --scorer")
		}
		return runItemsAgain(ctx, c, b.items)
	}

	s := services.From(ctx)
	age, err := parseAge(b.since)
	if err != nil {
		return err
	}
	if b.failed {
		ids, err := s.Store.RetryFailedEnrichments(ctx, date.Now(ctx).Add(-age), b.limit)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := queue.Dispatch(ctx, jobs.EnrichItem{ItemID: id}); err != nil {
				return err
			}
		}
		c.Successf("Queued %d failed items for enrichment again. Run `make scoring` to work through them.", len(ids))
		return nil
	}

	active := s.Enricher.Scorer.Name()
	scorer := b.scorer
	if scorer == "" {
		scorer = active
	}
	if _, err := s.AI.Decider(scorer, ""); err != nil {
		return err
	}

	ids, err := s.Store.ItemsToScore(ctx, date.Now(ctx).Add(-age), scorer, scorer == active, b.limit)
	if err != nil {
		return err
	}
	for _, id := range ids {
		var job any = jobs.EnrichItem{ItemID: id}
		if scorer != active {
			job = jobs.RescoreItem{ItemID: id, Scorer: scorer}
		}
		if _, err := queue.Dispatch(ctx, job); err != nil {
			return err
		}
	}

	c.Successf("Queued %d items for %s on the enrich queue. Run `make scoring` to work through them.", len(ids), scorer)

	return nil
}

// runItemsAgain queues each failed item again from the step it failed at,
// and says for each one what it did or why not.
func runItemsAgain(ctx context.Context, c *console.Console, ids []int64) error {
	seen := map[int64]bool{}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id int64) bool {
		defer func() { seen[id] = true }()
		return seen[id]
	})
	queued := 0
	for _, id := range ids {
		item, err := jobs.RunFailedItemAgain(ctx, id)
		switch {
		case err == nil && item.Step == store.StepEnrichment:
			queued++
			c.Infof("Item %d: queued for enrichment again (enrich queue).", id)
		case err == nil:
			queued++
			c.Infof("Item %d: queued to be fetched and extracted again (default queue). It had failed with: %s", id, item.Error)
		case errors.Is(err, ingest.ErrNotFound):
			c.Errorf("Item %d: not found.", id)
		case errors.Is(err, store.ErrItemNotFailed):
			c.Errorf("Item %d: not failed (it is %s); nothing to run again.", id, item.State)
		case errors.Is(err, store.ErrFailedElsewhere):
			c.Errorf("Item %d: failed at %q, which can't be run again here.", id, item.FailedStep)
		default:
			return err
		}
	}
	if skipped := len(ids) - queued; skipped > 0 {
		return fmt.Errorf("%d of the items given were not queued", skipped)
	}
	c.Successf("Queued %d items again. Run `make worker` and `make scoring` to work through them.", queued)

	return nil
}

// parseAge reads durations like "36h" and also days, "7d".
func parseAge(value string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(value, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n < 0 {
			return 0, errors.New("--since: use a duration such as 7d or 36h")
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, errors.New("--since: use a duration such as 7d or 36h")
	}

	return d, nil
}
