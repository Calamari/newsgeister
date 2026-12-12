// Package backups takes the nightly database backup and runs the weekly
// restore test (docs/how-to/backups.md).
//
// A backup is pg_dump's custom format, encrypted with age to the keys in
// BACKUP_AGE_RECIPIENTS as it streams out, and written to the backups
// disk (an S3-compatible bucket off this machine) without touching the
// local disk. Then the backups Keep no longer holds are deleted.
//
// The restore test fetches the newest backup, decrypts it with the
// restore test's key, restores it into a database of its own on the same
// server, checks it (the migrations, row counts, the newest item) and
// drops it. Each run is recorded in backup_runs, which /admin and
// monitor:check read.
package backups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/storage"

	"app/database/migrations"
	"app/internal/backup"
	"app/internal/redact"
	"app/services"
)

// ErrNotConfigured is a backup or restore test without the settings it
// needs.
var ErrNotConfigured = errors.New("backups: not set up (BACKUP_BUCKET or BACKUP_DISK, and BACKUP_AGE_RECIPIENTS)")

// Result is what one run did.
type Result struct {
	Object string
	Bytes  int64
	// Details are the restore test's findings, one line.
	Details  string
	Took     time.Duration
	Deleted  []string
	Restored string
}

// Run takes a backup now, then deletes the expired ones.
func Run(ctx context.Context) (Result, error) {
	cfg := services.From(ctx).Backups
	if !cfg.Configured() {
		return Result{}, ErrNotConfigured
	}
	start := date.Now(ctx)
	id, err := begin(ctx, "backup", start)
	if err != nil {
		return Result{}, err
	}
	res, err := dump(ctx, cfg, start)
	res.Took = time.Since(start)
	finish(ctx, id, res, err)
	if err != nil {
		return res, err
	}
	res.Deleted, err = prune(ctx, cfg)
	if err != nil {
		// The backup is there; the next night prunes.
		slog.WarnContext(ctx, "Deleting expired backups failed.", "error", err)
	}
	slog.InfoContext(ctx, "Backup taken.", "object", res.Object, "bytes", res.Bytes, "took", res.Took.Round(time.Millisecond),
		"deleted", len(res.Deleted))

	return res, nil
}

func dump(ctx context.Context, cfg services.Backups, at time.Time) (Result, error) {
	res := Result{Object: backup.Name(at)}
	cmd, err := tool(ctx, cfg, "pg_dump", "--format=custom", "--no-password")
	if err != nil {
		return res, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return res, fmt.Errorf("backups: starting pg_dump: %w", err)
	}

	pr, pw := io.Pipe()
	counted := &counter{w: pw}
	go func() {
		sealed, err := backup.Encrypt(counted, cfg.Recipients...)
		if err == nil {
			_, err = io.Copy(sealed, stdout)
			if cerr := sealed.Close(); err == nil {
				err = cerr
			}
		}
		if werr := cmd.Wait(); err == nil && werr != nil {
			err = fmt.Errorf("backups: pg_dump: %w: %s", werr, stderr.String())
		}
		pw.CloseWithError(err)
	}()
	err = storage.Use(cfg.Disk).WriteStream(ctx, res.Object, pr)
	_ = pr.CloseWithError(err)
	res.Bytes = counted.n
	if err != nil {
		// A half-written object must not pass for a backup.
		_ = storage.Use(cfg.Disk).Delete(context.WithoutCancel(ctx), res.Object)
		return res, err
	}

	return res, nil
}

func prune(ctx context.Context, cfg services.Backups) ([]string, error) {
	names, err := list(ctx, cfg)
	if err != nil {
		return nil, err
	}
	expired := cfg.Keep.Expired(names)
	for _, name := range expired {
		if err := storage.Use(cfg.Disk).Delete(ctx, name); err != nil {
			return nil, err
		}
	}

	return expired, nil
}

// list names every object under the backups' folder.
func list(ctx context.Context, cfg services.Backups) ([]string, error) {
	var names []string
	for name, err := range storage.Use(cfg.Disk).AllFiles(ctx, backup.Prefix) {
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	return names, nil
}

// Latest is the newest backup's object name and time; ok is false when
// there is none.
func Latest(ctx context.Context) (name string, at time.Time, ok bool, err error) {
	names, err := list(ctx, services.From(ctx).Backups)
	if err != nil {
		return "", time.Time{}, false, err
	}
	for _, n := range names {
		if t, isBackup := backup.Parse(n); isBackup && t.After(at) {
			name, at, ok = n, t, true
		}
	}

	return name, at, ok, nil
}

// RestoreTest restores the newest backup into a database of its own,
// checks it and drops it.
func RestoreTest(ctx context.Context) (Result, error) {
	cfg := services.From(ctx).Backups
	if !cfg.Configured() {
		return Result{}, ErrNotConfigured
	}
	if cfg.IdentityFile == "" {
		return Result{}, errors.New("backups: BACKUP_AGE_IDENTITY_FILE is empty: the restore test needs its key to decrypt")
	}
	start := date.Now(ctx)
	id, err := begin(ctx, "restore-test", start)
	if err != nil {
		return Result{}, err
	}
	res, err := restoreTest(ctx, cfg, start)
	res.Took = time.Since(start)
	finish(ctx, id, res, err)
	if err == nil {
		slog.InfoContext(ctx, "Restore test passed.", "object", res.Object, "details", res.Details, "took", res.Took.Round(time.Millisecond))
	}

	return res, err
}

func restoreTest(ctx context.Context, cfg services.Backups, start time.Time) (Result, error) {
	var res Result
	name, takenAt, ok, err := Latest(ctx)
	if err != nil {
		return res, err
	}
	if !ok {
		return res, errors.New("backups: there is no backup to restore")
	}
	res.Object = name
	keyFile, err := os.Open(cfg.IdentityFile)
	if err != nil {
		return res, fmt.Errorf("backups: the restore test's key: %w", err)
	}
	defer keyFile.Close()
	file, err := storage.Use(cfg.Disk).ReadStream(ctx, name)
	if err != nil {
		return res, err
	}
	defer file.Close()
	counted := &countingReader{r: file}
	plain, err := backup.Decrypt(counted, keyFile)
	if err != nil {
		return res, err
	}

	target, err := url.Parse(cfg.DatabaseURL)
	if err != nil || target.Path == "" {
		return res, errors.New("backups: DATABASE_URL isn't a postgres URL")
	}
	temp := strings.TrimPrefix(target.Path, "/") + "_restore_test_" + start.UTC().Format("20060102t150405")
	res.Restored = temp
	if _, err := db.Exec(ctx, `create database `+pgx.Identifier{temp}.Sanitize()); err != nil {
		return res, fmt.Errorf("backups: creating the restore test's database: %w", err)
	}
	defer func() {
		ctx := context.WithoutCancel(ctx)
		if _, err := db.Exec(ctx, `drop database if exists `+pgx.Identifier{temp}.Sanitize()+` with (force)`); err != nil {
			slog.ErrorContext(ctx, "Dropping the restore test's database failed; drop it by hand.", "database", temp, "error", err)
		}
	}()

	tempURL := *target
	tempURL.Path = "/" + temp
	cmd, err := toolOn(ctx, cfg, tempURL.String(), "pg_restore", "--no-owner", "--no-acl", "--exit-on-error", "--no-password",
		"--dbname="+temp)
	if err != nil {
		return res, err
	}
	cmd.Stdin = plain
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return res, fmt.Errorf("backups: pg_restore: %w: %s", err, stderr.String())
	}
	res.Bytes = counted.n

	details, err := check(ctx, tempURL.String(), takenAt)
	res.Details = details

	return res, err
}

// check looks into the restored database: every migration it ran is one
// this binary knows, the core tables have their rows, and the newest
// story isn't much older than the backup (a fetcher that had stopped).
func check(ctx context.Context, databaseURL string, takenAt time.Time) (string, error) {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return "", err
	}
	defer conn.Close(context.WithoutCancel(ctx))

	var ran []string
	rows, err := conn.Query(ctx, `select migration from migrations order by migration`)
	if err != nil {
		return "", fmt.Errorf("backups: the restored database has no migrations table: %w", err)
	}
	ran, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	known := map[string]bool{}
	for _, m := range migrations.All {
		known[m.Name] = true
	}
	var unknown int
	for _, name := range ran {
		if !known[name] {
			unknown++
		}
	}
	counts := map[string]int64{}
	for _, table := range []string{"users", "sources", "items", "subscriptions", "votes"} {
		var n int64
		if err := conn.QueryRow(ctx, `select count(*) from `+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
			return "", fmt.Errorf("backups: counting %s in the restored database: %w", table, err)
		}
		counts[table] = n
	}
	var newest *time.Time
	if err := conn.QueryRow(ctx, `select max(created_at) from items`).Scan(&newest); err != nil {
		return "", err
	}

	details := fmt.Sprintf("migrations %d of %d, users %d, sources %d, items %d, subscriptions %d, votes %d",
		len(ran), len(migrations.All), counts["users"], counts["sources"], counts["items"], counts["subscriptions"], counts["votes"])
	if newest != nil {
		details += fmt.Sprintf(", newest item %s before the backup", takenAt.Sub(newest.UTC()).Round(time.Minute))
	}
	switch {
	case len(ran) == 0:
		return details, errors.New("backups: the restored database has no migrations")
	case unknown > 0:
		return details, fmt.Errorf("backups: the restored database ran %d migrations this version doesn't know", unknown)
	case counts["items"] > 0 && newest != nil && takenAt.Sub(newest.UTC()) > StaleItems:
		return details, fmt.Errorf("backups: the newest item is more than %s older than the backup", StaleItems)
	}

	return details, nil
}

// StaleItems is how much older than its backup the newest item may be.
// Feeds publish every day; a week without a new item means the fetcher
// had stopped, which a backup can't fix but someone should know.
const StaleItems = 7 * 24 * time.Hour

// tool is a client tool's command for the app's database.
func tool(ctx context.Context, cfg services.Backups, name string, args ...string) (*exec.Cmd, error) {
	return toolOn(ctx, cfg, cfg.DatabaseURL, name, args...)
}

// toolOn is a client tool's command for the database at databaseURL. The
// connection goes in PG* variables, so the password never shows in the
// process list.
func toolOn(ctx context.Context, cfg services.Backups, databaseURL, name string, args ...string) (*exec.Cmd, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, errors.New("backups: DATABASE_URL isn't a postgres URL")
	}
	argv := append(append(append([]string{}, cfg.Tools...), name), args...)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	env := os.Environ()
	set := func(k, v string) {
		if v != "" {
			env = append(env, k+"="+v)
		}
	}
	password, _ := u.User.Password()
	set("PGHOST", u.Hostname())
	set("PGPORT", u.Port())
	set("PGUSER", u.User.Username())
	set("PGPASSWORD", password)
	set("PGDATABASE", strings.TrimPrefix(u.Path, "/"))
	set("PGSSLMODE", u.Query().Get("sslmode"))
	cmd.Env = env

	return cmd, nil
}

func begin(ctx context.Context, kind string, at time.Time) (int64, error) {
	return db.SelectOne[int64](ctx, `insert into backup_runs (kind, started_at) values ($1, $2) returning id`, kind, at.UTC())
}

func finish(ctx context.Context, id int64, res Result, failed error) {
	ctx = context.WithoutCancel(ctx)
	var message *string
	if failed != nil {
		m := redact.Text(firstLine(failed.Error()))
		message = &m
	}
	if _, err := db.Exec(ctx, `
		update backup_runs set finished_at = $2, ok = $3, object = $4, bytes = $5, details = $6, error = $7 where id = $1`,
		id, date.Now(ctx).UTC(), failed == nil, res.Object, res.Bytes, res.Details, message); err != nil {
		slog.ErrorContext(ctx, "Recording a backup run failed.", "error", err)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if len(line) > 500 {
		line = line[:500] + "…"
	}

	return line
}

// tail keeps the last few kilobytes a tool wrote to stderr.
type tail struct{ buf bytes.Buffer }

func (t *tail) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if t.buf.Len() > 4096 {
		rest := t.buf.Bytes()[t.buf.Len()-4096:]
		t.buf = *bytes.NewBuffer(append([]byte(nil), rest...))
	}

	return len(p), nil
}

func (t *tail) String() string { return strings.TrimSpace(t.buf.String()) }

type counter struct {
	w io.Writer
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)

	return n, err
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)

	return n, err
}

// Record is one recorded backup or restore test.
type Record struct {
	StartedAt time.Time `db:"started_at"`
	OK        *bool     `db:"ok"`
	Error     *string   `db:"error"`
}

// Status is what /admin and monitor:check need to know about backups.
type Status struct {
	Configured bool
	// CanRestore is whether the restore test has its key.
	CanRestore bool
	// LastBackup and LastRestore are the newest finished runs, nil when
	// none has finished.
	LastBackup, LastRestore *Record
	// GoodBackup and GoodRestore are when the newest successful ones
	// started, nil when none has succeeded.
	GoodBackup, GoodRestore *time.Time
	// FirstBackup is when the oldest successful backup on record started.
	FirstBackup *time.Time
}

// State reads the backups' status.
func State(ctx context.Context) (Status, error) {
	cfg := services.From(ctx).Backups
	s := Status{Configured: cfg.Configured(), CanRestore: cfg.IdentityFile != ""}
	for _, kind := range []string{"backup", "restore-test"} {
		last, err := db.Select[Record](ctx, `
			select started_at, ok, error from backup_runs where kind = $1 and finished_at is not null
			order by started_at desc limit 1`, kind)
		if err != nil {
			return s, err
		}
		good, err := db.Select[time.Time](ctx, `
			select started_at from backup_runs where kind = $1 and ok order by started_at desc limit 1`, kind)
		if err != nil {
			return s, err
		}
		var lastRun *Record
		var goodAt *time.Time
		if len(last) > 0 {
			lastRun = &last[0]
		}
		if len(good) > 0 {
			g := good[0].UTC()
			goodAt = &g
		}
		if kind == "backup" {
			s.LastBackup, s.GoodBackup = lastRun, goodAt
		} else {
			s.LastRestore, s.GoodRestore = lastRun, goodAt
		}
	}

	first, err := db.Select[time.Time](ctx, `select started_at from backup_runs where kind = 'backup' and ok order by started_at limit 1`)
	if err != nil {
		return s, err
	}
	if len(first) > 0 {
		f := first[0].UTC()
		s.FirstBackup = &f
	}

	return s, nil
}
