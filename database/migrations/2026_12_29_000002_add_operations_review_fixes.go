package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Fixes from the operations review:
//
//   - email_bounces.digest_opt_in_at: the person turned the digest back
//     on in Settings after a complaint, so the digest goes to them again.
//     A new complaint clears it.
//   - monitor_alert_recipients: which admin monitor:check emailed about
//     which warning, so a failure for one admin doesn't mail the others
//     again. It replaces monitor_alerts' notified_at and episode_notified.
func addOperationsReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table email_bounces add column digest_opt_in_at timestamp(0) without time zone`,
		`create table monitor_alert_recipients (
			key text not null references monitor_alerts (key) on delete cascade,
			user_id bigint not null references users (id) on delete cascade,
			notified_at timestamp(0) without time zone,
			episode_notified boolean not null default false,
			primary key (key, user_id)
		)`,
		`alter table monitor_alerts drop column notified_at, drop column episode_notified`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
