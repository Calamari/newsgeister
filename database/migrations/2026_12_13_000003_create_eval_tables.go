package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The eval set (architecture §7.1): entries are articles an admin scored by
// hand, with a snapshot of the text; runs score every entry of a split with
// one scorer and keep the metrics; results keep each entry's prediction.
// eval_samples holds the random daily sample offered for curation.
func createEvalTables(ctx context.Context) error {
	err := schema.Create(ctx, "eval_entries", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("item_id").Nullable().References("items").NullOnDelete()
		table.Text("title")
		table.String("source_title").Nullable()
		table.Text("url").Nullable()
		table.String("language").Length(16).Nullable()
		table.Text("content_snapshot")
		table.JSONB("expected")
		table.String("rubric_version")
		table.Enum("split", "dev", "test")
		table.Enum("origin", "random", "low_conf", "disagreement", "user_flag", "manual")
		table.String("labelled_by").Nullable()
		table.Text("notes").Nullable()
		table.Timestamps()

		table.Index("split", "rubric_version")
		table.Index("item_id")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "eval_runs", func(table *schema.Blueprint) {
		table.ID()
		table.String("task")
		table.String("scorer")
		table.String("model").Nullable()
		table.Enum("split", "dev", "test", "all")
		table.String("rubric_version")
		table.Integer("entries")
		table.Integer("errors").Default(0)
		table.JSONB("metrics")
		table.Decimal("cost", 12, 6).Nullable()
		table.Integer("p50_latency_ms").Nullable()
		table.Integer("p95_latency_ms").Nullable()
		table.Timestamp("created_at").UseCurrent()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "eval_results", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("run_id").References("eval_runs").CascadeOnDelete()
		table.ForeignID("entry_id").Nullable().References("eval_entries").NullOnDelete()
		table.JSONB("predicted").Nullable()
		table.Integer("latency_ms").Nullable()
		table.Decimal("cost", 12, 6).Nullable()
		table.Text("error").Nullable()

		table.Index("run_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "eval_samples", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("item_id").Unique().Constrained().CascadeOnDelete()
		table.Date("day").Index()
		table.Timestamp("created_at").UseCurrent()
	})
}
