package migrations

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"app/internal/store"
)

// Phase 3 (stream): votes and saves per person and item, and the events log
// (impressions, opens, votes, saves) partitioned by month (architecture §9).
// Months get their partition ahead of time from the events.partitions job,
// and an insert into a month without one creates it.
func createReadingTables(ctx context.Context) error {
	err := schema.Create(ctx, "votes", func(table *schema.Blueprint) {
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("item_id").Constrained().CascadeOnDelete()
		table.SmallInteger("value")
		table.Text("reason").Nullable()
		table.Timestamps()

		table.Primary("user_id", "item_id")
		table.Index("user_id", "updated_at")
		table.Check("votes_value_check", "value in (-1, 1)")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "saves", func(table *schema.Blueprint) {
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("item_id").Constrained().CascadeOnDelete()
		table.Timestamp("created_at").UseCurrent()

		table.Primary("user_id", "item_id")
		table.Index("user_id", "created_at")
	})
	if err != nil {
		return err
	}

	for _, statement := range []string{
		`create table events (
			user_id bigint not null references users (id) on delete cascade,
			item_id bigint,
			kind text not null check (kind in ('impression', 'open', 'vote', 'save', 'unsave')),
			at timestamp(0) without time zone not null,
			meta jsonb
		) partition by range (at)`,
		`create index events_user_kind_item_index on events (user_id, kind, item_id)`,
		`create index events_user_at_index on events (user_id, at)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	// Migrations run without the app's clock; later months are added by
	// RecordEvents and the scheduled events.partitions job.
	now := time.Now()
	st := store.New(func(ctx context.Context) store.DB { return db.From(ctx) }, func(context.Context) time.Time { return now })

	return st.EnsureEventPartitions(ctx, now, 3)
}
