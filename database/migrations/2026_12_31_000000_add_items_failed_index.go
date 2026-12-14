package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The admin's Sources page counts every source's failed items, also those
// older than its window, so that "Retry failed" knows what a selection
// holds. Failed items are few, so this partial index is small; it also
// serves a source's list of failed items, newest first.
func addItemsFailedIndex(ctx context.Context) error {
	_, err := db.Exec(ctx, `create index if not exists items_source_failed_index on items (source_id, updated_at desc)
		where state = 'failed'`)

	return err
}
