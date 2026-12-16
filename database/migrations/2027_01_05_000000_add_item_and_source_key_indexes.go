package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Deleting a source deletes its items, and Postgres then runs every foreign
// key action that points at items once per item. These keys had no index
// of their own (votes, saves and stats_daily only one that starts with
// user_id), so each deleted item scanned the table or the whole index. Built
// in migrate's transaction, as concurrent builds deadlock with its lock
// (2026_12_25); "if not exists" lets a big install build them by hand first
// (docs/how-to/deploy.md).
func addItemAndSourceKeyIndexes(ctx context.Context) error {
	for _, statement := range []string{
		`create index if not exists votes_item_index on votes (item_id)`,
		`create index if not exists saves_item_index on saves (item_id)`,
		`create index if not exists items_duplicate_of_index on items (duplicate_of) where duplicate_of is not null`,
		`create index if not exists agent_conversations_item_index on agent_conversations (item_id) where item_id is not null`,
		`create index if not exists eval_flags_item_index on eval_flags (item_id)`,
		`create index if not exists stats_daily_source_index on stats_daily (source_id)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
