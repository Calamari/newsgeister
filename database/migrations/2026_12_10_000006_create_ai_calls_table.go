package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// ai_calls logs every model call made through internal/ai, for the cost dashboard.
func createAICallsTable(ctx context.Context) error {
	return schema.Create(ctx, "ai_calls", func(table *schema.Blueprint) {
		table.ID()
		table.String("task")
		table.String("model")
		table.Integer("input_tokens")
		table.Integer("output_tokens")
		table.Decimal("cost", 12, 6)
		table.Integer("latency_ms")
		table.ForeignID("item_id").Nullable().References("items").NullOnDelete()
		table.Timestamp("at").UseCurrent()

		table.Index("task", "at")
		table.Index("model", "at")
	})
}
