package services

import (
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"
	"go.laravel.com/config"

	"app/internal/backup"
	"app/internal/domain"
)

// Backups holds the settings of the database backups (docs/how-to/backups.md).
type Backups struct {
	// Disk is the storage disk the backups go to: "backups" (the bucket
	// BACKUP_BUCKET names), or BACKUP_DISK. Empty when backups aren't set
	// up.
	Disk string
	// Recipients are the age public keys each backup is encrypted to
	// (BACKUP_AGE_RECIPIENTS): the operator's, kept offline, and the
	// restore test's.
	Recipients []age.Recipient
	// IdentityFile is the age key file the restore test decrypts with
	// (BACKUP_AGE_IDENTITY_FILE); without it the test can't run.
	IdentityFile string
	// Tools is a command put before pg_dump and pg_restore
	// (BACKUP_PG_TOOLS), for a machine whose own are older than the
	// server; empty runs them directly.
	Tools []string
	// DatabaseURL is the database to back up (DATABASE_URL).
	DatabaseURL string
	// Keep is how many daily, weekly and monthly backups stay.
	Keep backup.Keep
}

// Configured reports whether backups can run: a disk and a key.
func (b Backups) Configured() bool { return b.Disk != "" && len(b.Recipients) > 0 }

// ConfigureBackups adds the "backups" disk when BACKUP_BUCKET is set: an
// S3-compatible bucket off this machine, with credentials of its own.
func ConfigureBackups(cfg *config.Config, env *config.Env) {
	bucket := env.String("BACKUP_BUCKET", "")
	if bucket == "" {
		return
	}
	cfg.Filesystems.Disks["backups"] = config.S3Disk{
		Bucket:    bucket,
		Region:    env.String("BACKUP_REGION", env.String("AWS_DEFAULT_REGION", "us-east-1")),
		Endpoint:  env.String("BACKUP_ENDPOINT", ""),
		PathStyle: env.Bool("BACKUP_USE_PATH_STYLE_ENDPOINT", false),
		Credentials: config.AWSCredentials{
			AccessKeyID:     env.String("BACKUP_ACCESS_KEY_ID", ""),
			SecretAccessKey: env.String("BACKUP_SECRET_ACCESS_KEY", ""),
		},
	}
}

func newBackups(env *config.Env, disks map[string]config.Disk) Backups {
	b := Backups{
		Disk:         env.String("BACKUP_DISK", ""),
		IdentityFile: env.String("BACKUP_AGE_IDENTITY_FILE", ""),
		Tools:        strings.Fields(env.String("BACKUP_PG_TOOLS", "")),
		DatabaseURL:  env.String("DATABASE_URL", ""),
		Keep:         keep(env),
	}
	if _, ok := disks["backups"]; ok && b.Disk == "" {
		b.Disk = "backups"
	}
	b.Recipients, _ = backup.ParseRecipients(env.String("BACKUP_AGE_RECIPIENTS", ""))

	return b
}

// CheckBackups refuses settings that can't work: a disk that doesn't
// exist, a key that isn't an age public key, a disk without a key or the
// other way round.
func CheckBackups(env *config.Env, cfg *config.Config) error {
	var errs []error
	disk := env.String("BACKUP_DISK", "")
	if disk == "" && env.String("BACKUP_BUCKET", "") != "" {
		disk = "backups"
	}
	if disk != "" {
		if _, ok := cfg.Filesystems.Disks[disk]; !ok {
			errs = append(errs, fmt.Errorf("config: BACKUP_DISK is %q, which isn't a storage disk", disk))
		}
	}
	recipients, err := backup.ParseRecipients(env.String("BACKUP_AGE_RECIPIENTS", ""))
	if err != nil {
		errs = append(errs, fmt.Errorf("config: BACKUP_AGE_RECIPIENTS: %w", err))
	}
	if disk != "" && len(recipients) == 0 && err == nil {
		errs = append(errs, errors.New("config: BACKUP_AGE_RECIPIENTS is empty: backups are never stored unencrypted"))
	}
	if k := keep(env); k.Daily < 1 || k.Weekly < 0 || k.Monthly < 0 {
		errs = append(errs, errors.New("config: BACKUP_KEEP_DAILY must be at least 1, BACKUP_KEEP_WEEKLY and BACKUP_KEEP_MONTHLY at least 0"))
	} else if k.Longest() > domain.RetainBackups {
		errs = append(errs, fmt.Errorf("config: BACKUP_KEEP_MONTHLY=%d keeps backups longer than the privacy policy says (%d days, domain.RetainBackups)",
			k.Monthly, domain.RetainBackups/domain.Day))
	}
	if disk == "" && len(recipients) > 0 {
		errs = append(errs, errors.New("config: BACKUP_AGE_RECIPIENTS is set but no backup bucket (BACKUP_BUCKET) or BACKUP_DISK"))
	}

	return errors.Join(errs...)
}

func keep(env *config.Env) backup.Keep {
	return backup.Keep{
		Daily:   env.Int("BACKUP_KEEP_DAILY", backup.Default.Daily),
		Weekly:  env.Int("BACKUP_KEEP_WEEKLY", backup.Default.Weekly),
		Monthly: env.Int("BACKUP_KEEP_MONTHLY", backup.Default.Monthly),
	}
}
