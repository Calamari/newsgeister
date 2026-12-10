package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// items move through discovered → fetched → extracted → enriched → ready
// (or failed / duplicate); each step is an idempotent job keyed by item id.
func createItemsTable(ctx context.Context) error {
	return schema.Create(ctx, "items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("source_id").Constrained()
		table.Text("url")
		table.Text("canonical_url").Nullable()
		table.Text("title").Nullable()
		table.Text("author").Nullable()
		table.Timestamp("published_at").Nullable()
		table.Text("image_url").Nullable()
		table.String("language").Length(16).Nullable()
		table.Enum("state", "discovered", "fetched", "extracted", "enriched", "ready", "failed", "duplicate").Default("discovered")
		table.BigInteger("simhash").Nullable()
		table.BigInteger("cluster_id").Nullable()
		table.SmallInteger("reading_minutes").Nullable()
		table.Timestamps()

		table.Unique("source_id", "url")
		table.Index("source_id", "published_at")
		table.Index("state")
		table.Index("cluster_id")
	})
}
