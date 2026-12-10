package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// sources are global and shared through the catalogue; users subscribe to them.
func createSourcesTable(ctx context.Context) error {
	return schema.Create(ctx, "sources", func(table *schema.Blueprint) {
		table.ID()
		table.Enum("kind", "rss", "atom", "page")
		table.Text("url").Unique()
		table.Text("site_url").Nullable()
		table.Text("title").Nullable()
		table.String("language").Length(16).Nullable()
		table.JSONB("extraction_config").Nullable()
		table.Enum("health", "ok", "failing", "layout_changed", "paused").Default("ok")
		table.Timestamp("next_fetch_at").Nullable()
		table.Integer("fetch_interval_seconds").Nullable()
		table.Text("etag").Nullable()
		table.Text("last_modified").Nullable()
		table.JSONB("avg_signals").Nullable()
		table.Timestamps()

		// The fetcher claims due sources with FOR UPDATE SKIP LOCKED on next_fetch_at.
		table.Index("next_fetch_at")
	})
}
