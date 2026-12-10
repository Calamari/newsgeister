package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// item_enrichments holds the once-per-article signals, type, labels and
// embedding. Signals are 1–100; model and rubric_version allow re-scoring.
func createItemEnrichmentsTable(ctx context.Context) error {
	err := schema.Create(ctx, "item_enrichments", func(table *schema.Blueprint) {
		table.ForeignID("item_id").Primary().Constrained().CascadeOnDelete()
		table.SmallInteger("facts_density").Nullable()
		table.SmallInteger("facts_sourcing").Nullable()
		table.SmallInteger("hype").Nullable()
		table.SmallInteger("ai_likelihood").Nullable()
		table.Boolean("ai_disclosed").Nullable()
		table.JSONB("confidences").Nullable()
		table.String("type").Nullable()
		table.String("model")
		table.String("rubric_version")
		table.Timestamp("created_at").UseCurrent()
	})
	if err != nil {
		return err
	}

	// The schema builder has no array type, and its vector type needs a fixed
	// dimension count. The embedding model is chosen in phase 2, so the column
	// stays dimensionless (and unindexed) until then.
	_, err = db.Exec(ctx, `alter table item_enrichments
		add column labels text[] not null default '{}',
		add column embedding vector`)
	if err != nil {
		return err
	}

	_, err = db.Exec(ctx, "create index item_enrichments_labels_index on item_enrichments using gin (labels)")

	return err
}
