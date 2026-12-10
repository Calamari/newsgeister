package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// item_scores holds every scorer's result per item and rubric version: the
// active scorer's, and the shadow scorer's for a share of items. The values
// are mapped to 1–100; raw keeps the decider's full answer.
func createItemScoresTable(ctx context.Context) error {
	err := schema.Create(ctx, "item_scores", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("item_id").Constrained().CascadeOnDelete()
		table.String("scorer")
		table.String("model")
		table.String("rubric_version")
		table.SmallInteger("facts_density").Nullable()
		table.SmallInteger("facts_sourcing").Nullable()
		table.SmallInteger("hype").Nullable()
		table.SmallInteger("ai_likelihood").Nullable()
		table.Boolean("ai_disclosed").Nullable()
		table.String("type").Nullable()
		table.JSONB("confidences")
		table.Double("min_confidence").Nullable()
		table.Enum("route", "auto", "review").Default("auto")
		table.JSONB("raw")
		table.Integer("latency_ms").Nullable()
		table.Timestamp("created_at").UseCurrent()

		table.Unique("item_id", "scorer", "rubric_version")
		table.Index("scorer", "route")
	})
	if err != nil {
		return err
	}

	_, err = db.Exec(ctx, "alter table item_scores add column labels text[] not null default '{}'")

	return err
}
