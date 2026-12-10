package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// EmbeddingDimensions is the size of voyage-4 vectors (its default output
// dimension). Another embedding model with another size needs a migration.
const EmbeddingDimensions = 1024

// Phase 2 (scoring): items keep their feed content as a fallback and record
// where their text came from; items without any text are skipped rather than
// failed. ai_calls records the provider and failed calls, whose tokens and
// cost may be unknown. item_enrichments holds the active scorer's values and
// a fixed-size, indexed embedding.
func addScoringColumns(ctx context.Context) error {
	err := schema.Alter(ctx, "items", func(table *schema.Blueprint) {
		table.Text("feed_content").Nullable()
		table.Enum("content_origin", "page", "feed").Nullable()
		table.DropCheck("items_state_check")
		table.Check("items_state_check",
			"state in ('discovered', 'fetched', 'extracted', 'enriched', 'ready', 'failed', 'duplicate', 'skipped')")
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "ai_calls", func(table *schema.Blueprint) {
		table.String("provider").Default("")
		table.Text("error").Nullable()
		table.Integer("input_tokens").Nullable().Change()
		table.Integer("output_tokens").Nullable().Change()
		table.Decimal("cost", 12, 6).Nullable().Change()
		table.Index("at")
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "item_enrichments", func(table *schema.Blueprint) {
		table.String("scorer").Nullable()
		table.String("model").Nullable().Change()
		table.String("rubric_version").Nullable().Change()
		table.String("embedding_model").Nullable()
		table.Timestamp("updated_at").Nullable()
		table.DropColumn("embedding")
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "item_enrichments", func(table *schema.Blueprint) {
		table.Vector("embedding", EmbeddingDimensions).Nullable()
		table.VectorIndex("embedding")
	})
	if err != nil {
		return err
	}

	_, err = db.Exec(ctx, "create index items_state_updated_at_index on items (state, updated_at)")

	return err
}
