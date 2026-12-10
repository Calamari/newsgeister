package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// item_contents keeps the large extracted text apart from items (ADR 0005).
func createItemContentsTable(ctx context.Context) error {
	return schema.Create(ctx, "item_contents", func(table *schema.Blueprint) {
		table.ForeignID("item_id").Primary().Constrained().CascadeOnDelete()
		table.Text("text")
		table.Text("html")
		table.Timestamp("extracted_at")
		table.String("extractor_version")
	})
}
