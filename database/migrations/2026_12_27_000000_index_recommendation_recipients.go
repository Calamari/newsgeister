package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 8a: recommendation_recipients.recommendation_id had only a partial
// index (where user_id is not null), which can't find the invites'
// recipient rows, so deleting a recommendation (and with it an account)
// scanned the table once per recommendation. A plain index serves the
// cascade.
func indexRecommendationRecipients(ctx context.Context) error {
	_, err := db.Exec(ctx, `create index if not exists recommendation_recipients_recommendation_index
		on recommendation_recipients (recommendation_id)`)

	return err
}
