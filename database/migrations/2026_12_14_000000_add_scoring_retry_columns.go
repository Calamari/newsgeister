package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Phase 2 review: item_scores records a scorer that gave no usable answer
// (error) and whether the scorer read only part of the article (truncated);
// items record which step failed them, so failed enrichments can be re-run.
// The cluster lookup scans the time window exactly, so the HNSW index goes
// and partial indexes serve the window and the source averages instead.
func addScoringRetryColumns(ctx context.Context) error {
	err := schema.Alter(ctx, "item_scores", func(table *schema.Blueprint) {
		table.Text("error").Nullable()
		table.Boolean("truncated").Default(false)
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "items", func(table *schema.Blueprint) {
		table.String("failed_step").Nullable()
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "ai_calls", func(table *schema.Blueprint) {
		table.Index("item_id")
	})
	if err != nil {
		return err
	}

	for _, statement := range []string{
		"drop index if exists item_enrichments_embedding_vectorindex",
		`create index items_scored_at_index on items ((coalesce(published_at, created_at)))
			where state in ('enriched', 'ready')`,
		`create index items_source_scored_at_index on items (source_id, (coalesce(published_at, created_at)) desc)
			where state in ('enriched', 'ready')`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
