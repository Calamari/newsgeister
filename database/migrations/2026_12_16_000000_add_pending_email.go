package migrations

import (
	"context"

	"go.laravel.com/db"
)

// A new email waits in pending_email until a link sent to it is opened; the
// current address stays in use until then.
func addPendingEmail(ctx context.Context) error {
	_, err := db.Exec(ctx, `alter table users add column pending_email varchar(255)`)

	return err
}
