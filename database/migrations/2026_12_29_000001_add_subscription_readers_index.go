package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Sources and the catalogue order sources by their readers, which counts
// the subscriptions of every source that isn't paused. With 2,000 sources
// and 190,000 subscriptions that read every subscription row: 160 ms for
// the Sources page in the load check (docs/planning/results/
// phase-08b-operations.md). This index answers each count from the index
// alone (25 ms). Subscriptions change rarely, so it costs little.
//
// It is built in the migration's transaction, like the earlier indexes;
// on the day this runs production has no subscriptions yet.
func addSubscriptionReadersIndex(ctx context.Context) error {
	_, err := db.Exec(ctx, `create index if not exists subscriptions_readers_index on subscriptions (source_id) where not paused`)

	return err
}
