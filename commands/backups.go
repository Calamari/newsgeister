package commands

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/console"

	"app/backups"
)

// RunBackup takes a database backup now (docs/how-to/backups.md).
type RunBackup struct{}

func (*RunBackup) Name() string { return "backup:run" }
func (*RunBackup) Description() string {
	return "Back up the database: pg_dump, encrypted with age, to the backups bucket; then delete expired backups"
}

func (*RunBackup) Run(ctx context.Context, c *console.Console) error {
	res, err := backups.Run(ctx)
	if err != nil {
		return err
	}
	c.Successf("Backed up to %s (%d bytes, %s).", res.Object, res.Bytes, res.Took.Round(time.Millisecond))
	if len(res.Deleted) > 0 {
		c.Infof("Deleted %d expired backups: %s", len(res.Deleted), strings.Join(res.Deleted, ", "))
	}

	return nil
}

// RestoreTest restores the newest backup into a database of its own,
// checks it and drops it.
type RestoreTest struct{}

func (*RestoreTest) Name() string { return "backup:restore-test" }
func (*RestoreTest) Description() string {
	return "Restore the newest backup into a temporary database, check it, drop it, and report"
}

func (*RestoreTest) Run(ctx context.Context, c *console.Console) error {
	res, err := backups.RestoreTest(ctx)
	if err != nil {
		if res.Details != "" {
			c.Errorf("Found: %s", res.Details)
		}
		return err
	}
	c.Successf("Restore test passed: %s restored into %s and dropped, in %s.", res.Object, res.Restored, res.Took.Round(time.Millisecond))
	c.Infof("Found: %s", res.Details)

	return nil
}

// scheduled runs a backup task from the scheduler, which skips it where
// backups aren't set up (a development machine); production can't start
// without them (app:doctor) and /admin warns.
func scheduled(run func(context.Context) (backups.Result, error)) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := run(ctx)
		if errors.Is(err, backups.ErrNotConfigured) {
			slog.DebugContext(ctx, "Backups aren't set up; skipped.")
			return nil
		}
		return err
	}
}
