package commands

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"filippo.io/age"
	"go.laravel.com/console"

	"app/backups"
	"app/services"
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

// RestoreBackup restores a backup for real, into an empty database: what
// the operator runs after losing the server, with their offline key
// (docs/how-to/backups.md, "Restoring for real"). The image has
// everything it needs; the VM needs neither age nor an S3 client.
type RestoreBackup struct {
	keyFile, object, databaseURL string
}

func (*RestoreBackup) Name() string { return "backup:restore" }
func (*RestoreBackup) Description() string {
	return "Restore a backup (the newest by default) into an empty database, decrypting it with --key-file"
}

func (r *RestoreBackup) Flags(flags *flag.FlagSet) {
	flags.StringVar(&r.keyFile, "key-file", "", "The age key file that decrypts the backup (the operator's offline key)")
	flags.StringVar(&r.object, "object", "", "The backup to restore, as the bucket names it (default: the newest)")
	flags.StringVar(&r.databaseURL, "database-url", "", "The empty database to restore into (default: DATABASE_URL)")
}

func (r *RestoreBackup) Run(ctx context.Context, c *console.Console) error {
	if r.keyFile == "" {
		c.Error("--key-file is required: the age key that decrypts the backup.")
		return console.Exit(2)
	}
	target := cmp.Or(r.databaseURL, services.From(ctx).Backups.DatabaseURL)
	res, err := backups.Restore(ctx, r.object, r.keyFile, target)
	if err != nil {
		if res.Details != "" {
			c.Errorf("Found: %s", res.Details)
		}
		return err
	}
	c.Successf("Restored %s (%d bytes) in %s.", res.Object, res.Bytes, res.Took.Round(time.Second))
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

// BackupKeygen makes an age key for the backups, so neither the VM nor
// the operator's machine needs age itself: the secret key file goes to
// stdout (or --output), its public key into the file's comment and to
// stderr.
type BackupKeygen struct {
	output  string
	classic bool
}

func (*BackupKeygen) Name() string { return "backup:keygen" }
func (*BackupKeygen) Description() string {
	return "Make an age key for the backups: the key file to stdout (or --output), its public key to stderr"
}

func (k *BackupKeygen) Flags(flags *flag.FlagSet) {
	flags.StringVar(&k.output, "output", "", "Write the key file here (mode 600) instead of stdout")
	flags.BoolVar(&k.classic, "classic", false, "A classic X25519 key (age1…) instead of a post-quantum hybrid one (age1pq1…)")
}

func (k *BackupKeygen) Run(ctx context.Context, c *console.Console) error {
	var secret, public string
	if k.classic {
		id, err := age.GenerateX25519Identity()
		if err != nil {
			return err
		}
		secret, public = id.String(), id.Recipient().String()
	} else {
		id, err := age.GenerateHybridIdentity()
		if err != nil {
			return err
		}
		secret, public = id.String(), id.Recipient().String()
	}
	file := fmt.Sprintf("# created: %s\n# public key: %s\n%s\n", time.Now().UTC().Format(time.RFC3339), public, secret)
	if k.output == "" {
		if _, err := os.Stdout.WriteString(file); err != nil {
			return err
		}
	} else if err := os.WriteFile(k.output, []byte(file), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Public key: %s\n", public)

	return nil
}
