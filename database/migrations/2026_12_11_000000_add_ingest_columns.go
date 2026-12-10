package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// Phase 1 (ingest): fetch state on sources; guid, fetch time, error and
// duplicate link on items; one item per canonical URL and source.
func addIngestColumns(ctx context.Context) error {
	err := schema.Alter(ctx, "sources", func(table *schema.Blueprint) {
		table.Timestamp("last_fetched_at").Nullable()
		table.Integer("consecutive_failures").Default(0)
		table.Text("last_error").Nullable()
	})
	if err != nil {
		return err
	}

	return schema.Alter(ctx, "items", func(table *schema.Blueprint) {
		table.Text("guid").Nullable()
		table.Timestamp("fetched_at").Nullable()
		table.Text("error").Nullable()
		table.ForeignID("duplicate_of").Nullable().References("items").NullOnDelete()

		table.Unique("source_id", "canonical_url")
		// Dedup searches the items of the last days; the admin counts items
		// per source and day.
		table.Index("created_at")
		table.Index("source_id", "created_at")
	})
}
