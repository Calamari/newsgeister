package commands

import (
	"context"
	"errors"
	"flag"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/jobs"
	"app/services"
)

// ScoringBackfill queues scoring for items that lack it: items from before
// phase 2 (signals, embedding, cluster), a second scorer's scores, or (with
// --failed) items whose enrichment ran out of retries.
type ScoringBackfill struct {
	since  string
	scorer string
	limit  int
	failed bool
}

func (*ScoringBackfill) Name() string { return "scoring:backfill" }
func (*ScoringBackfill) Description() string {
	return "Queue scoring for items without scores (--since=7d, --scorer=name, --failed)"
}

func (b *ScoringBackfill) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.since, "since", "7d", "Items created within this long ago, e.g. 7d or 36h")
	flags.StringVar(&b.scorer, "scorer", "", "Scorer to score with (default: the active one)")
	flags.IntVar(&b.limit, "limit", 10000, "Queue at most this many items")
	flags.BoolVar(&b.failed, "failed", false, "Re-run items whose enrichment failed after all retries")
}

func (b *ScoringBackfill) Run(ctx context.Context, c *console.Console) error {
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
