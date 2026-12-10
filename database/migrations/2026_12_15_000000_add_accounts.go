package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Phase 3 (accounts): a person is a unique handle (citext, stored in
// lowercase) and an email, without a display name. Social logins have no
// password. Settings live in one JSON column; is_admin opens /admin. An old
// handle stays reserved for its owner for 90 days after a rename. The taste
// vector has its own table, so the user row that every request loads stays
// small.
func addAccounts(ctx context.Context) error {
	if _, err := db.Exec(ctx, "create extension if not exists citext"); err != nil {
		return err
	}

	err := schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.DropColumn("name")
		table.String("password").Nullable().Change()
		table.String("provider").Nullable()
		table.String("provider_id").Nullable()
		table.Boolean("is_admin").Default(false)
		table.String("plan").Default("free")
		table.JSONB("settings").Default("{}")

		table.Unique("provider", "provider_id")
	})
	if err != nil {
		return err
	}

	for _, statement := range []string{
		`alter table users add column handle citext`,
		`update users set handle = 'user_' || id`,
		`alter table users alter column handle set not null`,
		`alter table users add constraint users_handle_unique unique (handle)`,
		`create table handle_reservations (
			handle citext primary key,
			user_id bigint not null references users (id) on delete cascade,
			reserved_until timestamp(0) without time zone not null
		)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return schema.Create(ctx, "user_tastes", func(table *schema.Blueprint) {
		table.ForeignID("user_id").Primary().Constrained().CascadeOnDelete()
		table.Vector("vector", EmbeddingDimensions).Nullable()
		table.Integer("votes").Default(0)
		table.Timestamp("updated_at").Nullable()
	})
}
