package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The morning digest takes the clusters with a story that became ready
// since the last digest (whole, so each comes with the story the stream
// picks for it). This index finds those stories without reading the rows.
func addItemsReadyIndex(ctx context.Context) error {
	_, err := db.Exec(ctx, `create index if not exists items_source_ready_index
		on items (source_id, (coalesce(ready_at, created_at))) include (cluster_id, published_at) where state = 'ready'`)

	return err
}
