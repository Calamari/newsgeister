package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Fixes from the pictures review (docs/how-to/ingest.md, Pictures):
//
//   - item_images.checked_at: when the picture itself was fetched and
//     checked. A picture URL that failed for a reason of its own is not
//     fetched again for any item for a week after it; an item that takes
//     the failure over keeps its checked_at, so the week doesn't restart.
//   - a hash index on source_url for that lookup (a URL can be longer
//     than a btree entry may be).
func addItemImagesReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table item_images add column checked_at timestamp(0) without time zone`,
		`update item_images set checked_at = updated_at`,
		`create index item_images_source_url_index on item_images using hash (source_url)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
