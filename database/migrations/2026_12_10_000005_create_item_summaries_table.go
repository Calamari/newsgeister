package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// item_summaries caches the "what" summary per item and language.
func createItemSummariesTable(ctx context.Context) error {
	return schema.Create(ctx, "item_summaries", func(table *schema.Blueprint) {
		table.ForeignID("item_id").Constrained().CascadeOnDelete()
		table.String("language").Length(16)
		table.Text("what")
		table.String("model")
		table.Timestamp("created_at").UseCurrent()

		table.Primary("item_id", "language")
	})
}
