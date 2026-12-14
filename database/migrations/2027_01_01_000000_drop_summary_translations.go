package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Summaries are in the article's language only: the queued translations
// would fail as unknown jobs, and the translated summaries would keep
// feeding rules words the reader no longer sees. The match words of the
// last 30 days are worked out again without them. A summary is kept when
// the item has none in its own language. Each statement commits on its own
// (NoTransaction, all of them safe to repeat), so the backfill doesn't hold
// the recent items locked until it ends.
func dropSummaryTranslations(ctx context.Context) error {
	for _, statement := range []string{
		`delete from jobs where queue = 'summaries' and payload like '%"job":"items.translate"%'`,
		`delete from failed_jobs where queue = 'summaries' and payload like '%"job":"items.translate"%'`,
		`delete from item_summaries su using items i
			where i.id = su.item_id and su.language <> coalesce(nullif(i.language, ''), 'en')
				and exists (select from item_summaries own
					where own.item_id = i.id and own.language = coalesce(nullif(i.language, ''), 'en'))`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return backfillMatchWords(ctx)
}
