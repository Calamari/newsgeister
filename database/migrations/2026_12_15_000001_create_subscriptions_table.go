package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Phase 3 (sources): people subscribe to the shared sources. A source found
// by "Add a source" exists before anyone subscribes, so that its latest
// stories can be scored for the preview; it is fetched and listed in the
// catalogue only once activated (activated_at), when the first person adds
// it. A discovery is one look at an address, run by a job; the page polls it.
func createSubscriptionsTable(ctx context.Context) error {
	err := schema.Create(ctx, "subscriptions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("source_id").Constrained().CascadeOnDelete()
		table.String("mode").Default("filter")
		table.Boolean("paused").Default(false)
		table.Timestamps()

		table.Unique("user_id", "source_id")
		table.Index("source_id")
		table.Check("subscriptions_mode_check", "mode in ('filter', 'strong_only')")
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "sources", func(table *schema.Blueprint) {
		table.Timestamp("activated_at").Nullable()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "source_discoveries", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.Text("url")
		table.String("status").Default("pending")
		table.Text("error").Nullable()
		table.JSONB("options").Default("[]")
		table.Timestamps()

		table.Index("user_id", "created_at")
		table.Check("source_discoveries_status_check", "status in ('pending', 'done', 'failed')")
	})
	if err != nil {
		return err
	}

	for _, statement := range []string{
		`alter table subscriptions add column topics text[] not null default '{}'`,
		`update sources set activated_at = created_at`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
