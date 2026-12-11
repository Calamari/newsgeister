package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 8a review fixes, accounts:
//
//   - billing_receipts.email may be null: a deleted account's receipts are
//     kept without the address.
//   - users_deletion_requested_index: the hourly sweep finds deletions
//     that are still waiting.
func addAccountReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table billing_receipts alter column email drop not null`,
		`update billing_receipts set email = null where tombstone_id is not null`,
		`create index users_deletion_requested_index on users (deletion_requested_at) where deletion_requested_at is not null`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
