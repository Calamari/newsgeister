package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// host_turns shares the politeness per host between all fetchers and
// workers: the token of the request running at the host (held until at most
// held_until) and when the next request may start (free_at).
func createHostTurnsTable(ctx context.Context) error {
	return schema.Create(ctx, "host_turns", func(table *schema.Blueprint) {
		table.String("host").Primary()
		table.String("token").Nullable()
		table.Timestamp("held_until").Nullable()
		table.Timestamp("free_at").Nullable()
	})
}
