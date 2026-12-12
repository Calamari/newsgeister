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
	"bufio"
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
	"syscall"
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

// Run takes a backup now, then deletes the expired ones. It gives up
// after the configured timeout (BACKUP_TIMEOUT), and pg_dump with it.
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
	runCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	res, err := dump(runCtx, cfg, start)
	res.Took = time.Since(start)
	finish(ctx, id, res, err)
	if err != nil {
		return res, err
	}
	res.Deleted, err = prune(ctx, cfg, start)
	if err != nil {
		// The backup is there; the next night prunes.
		slog.WarnContext(ctx, "Deleting expired backups failed.", "error", err)
	}
	slog.InfoContext(ctx, "Backup taken.", "object", res.Object, "bytes", res.Bytes, "took", res.Took.Round(time.Millisecond),
		"deleted", len(res.Deleted))

	return res, nil
}

// dump streams pg_dump through age into the backup's objects. Whatever
// fails (the upload, the encryption, the dump, the timeout), pg_dump is
// stopped and waited for before dump returns: a dump left blocked on its
// output would hold its snapshot, connection and locks for good.
func dump(ctx context.Context, cfg services.Backups, at time.Time) (Result, error) {
	res := Result{Object: backup.Name(at)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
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
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return res, fmt.Errorf("backups: starting pg_dump: %w", err)
	}

	pr, pw := io.Pipe()
	counted := &counter{w: pw}
	done := make(chan struct{})
	go func() {
		defer close(done)
		sealed, err := backup.Encrypt(counted, cfg.Recipients...)
		if err == nil {
			_, err = io.Copy(sealed, stdout)
			if cerr := sealed.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			// The upload or the encryption failed: stop pg_dump rather
			// than leave it waiting for a reader.
			cancel()
			_, _ = io.Copy(io.Discard, stdout)
		}
		if werr := cmd.Wait(); err == nil && werr != nil {
			err = fmt.Errorf("backups: pg_dump: %w: %s", werr, stderr.String())
		}
		pw.CloseWithError(err)
	}()
	written, err := writePieces(ctx, cfg.Disk, res.Object, pr)
	if err != nil {
		cancel()
	}
	_ = pr.CloseWithError(err)
	<-done
	res.Bytes = counted.n
	if err != nil {
		// A half-written backup must not pass for one.
		for _, name := range written {
			_ = storage.Use(cfg.Disk).Delete(context.WithoutCancel(ctx), name)
		}
		return res, err
	}

	return res, nil
}

// writePieces writes r to name, and what doesn't fit in one object
// (backup.PieceSize) to name.2, name.3, …. It returns the objects it
// started.
func writePieces(ctx context.Context, disk, name string, r io.Reader) ([]string, error) {
	in := bufio.NewReaderSize(r, 64<<10)
	var written []string
	for n := 1; ; n++ {
		object := backup.Piece(name, n)
		written = append(written, object)
		if err := storage.Use(disk).WriteStream(ctx, object, io.LimitReader(in, backup.PieceSize)); err != nil {
			return written, err
		}
		if _, err := in.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				return written, nil
			}
			return written, err
		}
	}
}

// open reads the backup name back, its pieces in order.
func open(ctx context.Context, cfg services.Backups, name string) (io.ReadCloser, error) {
	names, err := list(ctx, cfg)
	if err != nil {
		return nil, err
	}
	var files []io.ReadCloser
	var readers []io.Reader
	for _, object := range append([]string{name}, backup.Pieces(name, names)...) {
		f, err := storage.Use(cfg.Disk).ReadStream(ctx, object)
		if err != nil {
			for _, f := range files {
				f.Close()
			}
			return nil, err
		}
		files = append(files, f)
		readers = append(readers, f)
	}

	return multiCloser{Reader: io.MultiReader(readers...), files: files}, nil
}

type multiCloser struct {
	io.Reader
	files []io.ReadCloser
}

func (m multiCloser) Close() error {
	var errs []error
	for _, f := range m.files {
		errs = append(errs, f.Close())
	}

	return errors.Join(errs...)
}

func prune(ctx context.Context, cfg services.Backups, now time.Time) ([]string, error) {
	names, err := list(ctx, cfg)
	if err != nil {
		return nil, err
	}
	expired := cfg.Keep.Expired(names, now)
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
	runCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	res, err := restoreTest(runCtx, cfg, start)
	res.Took = time.Since(start)
	finish(ctx, id, res, err)
	if err == nil {
		slog.InfoContext(ctx, "Restore test passed.", "object", res.Object, "details", res.Details, "took", res.Took.Round(time.Millisecond))
	}

	return res, err
}

// ErrNoRoom is a restore test skipped because the database server's disk
// hasn't room for another copy of the database.
var ErrNoRoom = errors.New("backups: not enough free disk for the restore test")

// RoomFactor is how many times the newest backup's size the restore test
// wants free on the database server's disk: the restored tables and
// indexes take two to three times the compressed dump.
const RoomFactor = 3

// FreeSpace reports the free bytes of the file system holding path; a
// variable so tests can pretend.
var FreeSpace = func(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}

	return st.Bavail * uint64(st.Bsize), nil
}

func restoreTest(ctx context.Context, cfg services.Backups, start time.Time) (Result, error) {
	var res Result
	target, err := url.Parse(cfg.DatabaseURL)
	if err != nil || target.Path == "" {
		return res, errors.New("backups: DATABASE_URL isn't a postgres URL")
	}
	base := strings.TrimPrefix(target.Path, "/")
	dropStale(ctx, base, start)

	name, takenAt, ok, err := Latest(ctx)
	if err != nil {
		return res, err
	}
	if !ok {
		return res, errors.New("backups: there is no backup to restore")
	}
	res.Object = name
	if err := checkRoom(ctx, cfg); err != nil {
		return res, err
	}

	temp := base + restoreInfix + start.UTC().Format(restoreStamp)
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
	keyFile, err := os.Open(cfg.IdentityFile)
	if err != nil {
		return res, fmt.Errorf("backups: the restore test's key: %w", err)
	}
	defer keyFile.Close()
	res.Bytes, err = restore(ctx, cfg, name, keyFile, tempURL.String())
	if err != nil {
		return res, err
	}

	details, err := check(ctx, tempURL.String(), takenAt, cfg.ItemsMaxAge)
	res.Details = details

	return res, err
}

// restore streams the backup name, decrypted with the key file, into
// pg_restore for the database at databaseURL. It returns the backup's
// size.
func restore(ctx context.Context, cfg services.Backups, name string, keyFile io.Reader, databaseURL string) (int64, error) {
	file, err := open(ctx, cfg, name)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	counted := &countingReader{r: file}
	plain, err := backup.Decrypt(counted, keyFile)
	if err != nil {
		return 0, err
	}
	target, _ := url.Parse(databaseURL)
	cmd, err := toolOn(ctx, cfg, databaseURL, "pg_restore", "--no-owner", "--no-acl", "--exit-on-error", "--no-password",
		"--dbname="+strings.TrimPrefix(target.Path, "/"))
	if err != nil {
		return 0, err
	}
	cmd.Stdin = plain
	cmd.WaitDelay = 5 * time.Second
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return counted.n, fmt.Errorf("backups: pg_restore: %w: %s", err, stderr.String())
	}

	return counted.n, nil
}

// checkRoom refuses a restore test when the database server's disk has
// less free than RoomFactor times the newest good backup.
func checkRoom(ctx context.Context, cfg services.Backups) error {
	if cfg.DataDir == "" {
		return nil
	}
	sizes, err := db.Select[int64](ctx, `select bytes from backup_runs where kind = 'backup' and ok and bytes is not null order by started_at desc limit 1`)
	if err != nil || len(sizes) == 0 {
		return err
	}
	free, err := FreeSpace(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("backups: reading the free disk of BACKUP_RESTORE_DATA_DIR: %w", err)
	}
	if need := uint64(sizes[0]) * RoomFactor; free < need {
		slog.WarnContext(ctx, "The restore test was skipped: the database's disk is too full.", "free_bytes", free, "needed_bytes", need)
		return fmt.Errorf("%w: %d MB free, %d MB needed (%d times the newest backup)", ErrNoRoom, free>>20, need>>20, RoomFactor)
	}

	return nil
}

// The restore test's databases are named <database>_restore_test_<time>.
const (
	restoreInfix = "_restore_test_"
	restoreStamp = "20060102t150405"
)

// dropStale drops restore test databases left from a run more than a day
// ago (one the process died in): each holds a whole copy of the database.
func dropStale(ctx context.Context, base string, now time.Time) {
	names, err := db.Select[string](ctx, `select datname from pg_database where starts_with(datname, $1)`, base+restoreInfix)
	if err != nil {
		slog.WarnContext(ctx, "Listing old restore test databases failed.", "error", err)
		return
	}
	for _, name := range names {
		at, err := time.Parse(restoreStamp, strings.TrimPrefix(name, base+restoreInfix))
		if err != nil || now.Sub(at) < 24*time.Hour {
			continue
		}
		if _, err := db.Exec(ctx, `drop database if exists `+pgx.Identifier{name}.Sanitize()+` with (force)`); err != nil {
			slog.ErrorContext(ctx, "Dropping an old restore test database failed; drop it by hand.", "database", name, "error", err)
			continue
		}
		slog.WarnContext(ctx, "An old restore test database was dropped.", "database", name)
	}
}

// Restore restores the backup name (the newest when empty), decrypted
// with the key file, into the database at databaseURL, which must be
// empty: the real restore after losing the server (docs/how-to/backups.md).
func Restore(ctx context.Context, name, keyPath, databaseURL string) (Result, error) {
	cfg := services.From(ctx).Backups
	if cfg.Disk == "" {
		return Result{}, ErrNotConfigured
	}
	res := Result{Object: name}
	if name == "" {
		latest, _, ok, err := Latest(ctx)
		if err != nil {
			return res, err
		}
		if !ok {
			return res, errors.New("backups: there is no backup to restore")
		}
		res.Object = latest
	}
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return res, fmt.Errorf("backups: the database to restore into: %w", err)
	}
	tables, err := func() (int, error) {
		defer conn.Close(context.WithoutCancel(ctx))
		var n int
		err := conn.QueryRow(ctx, `select count(*) from pg_tables where schemaname = 'public'`).Scan(&n)
		return n, err
	}()
	if err != nil {
		return res, err
	}
	if tables > 0 {
		return res, fmt.Errorf("backups: the database to restore into has %d tables; restore into an empty one", tables)
	}
	keyFile, err := os.Open(keyPath)
	if err != nil {
		return res, fmt.Errorf("backups: the key file: %w", err)
	}
	defer keyFile.Close()
	start := time.Now()
	res.Bytes, err = restore(ctx, cfg, res.Object, keyFile, databaseURL)
	res.Took = time.Since(start)
	if err != nil {
		return res, err
	}
	res.Details, err = check(ctx, databaseURL, time.Time{}, 0)

	return res, err
}

// check looks into the restored database: every migration it ran is one
// this binary knows, the core tables have rows, and the newest item is no
// more than maxAge older than the backup (taken at takenAt; zero skips
// that).
func check(ctx context.Context, databaseURL string, takenAt time.Time, maxAge time.Duration) (string, error) {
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
	if newest != nil && !takenAt.IsZero() {
		details += fmt.Sprintf(", newest item %s before the backup", takenAt.Sub(newest.UTC()).Round(time.Minute))
	}
	var empty []string
	for _, table := range []string{"users", "sources", "items"} {
		if counts[table] == 0 {
			empty = append(empty, table)
		}
	}
	switch {
	case len(ran) == 0:
		return details, errors.New("backups: the restored database has no migrations")
	case unknown > 0:
		return details, fmt.Errorf("backups: the restored database ran %d migrations this version doesn't know", unknown)
	case len(empty) > 0:
		return details, fmt.Errorf("backups: the restored database has no %s", strings.Join(empty, ", no "))
	case maxAge > 0 && !takenAt.IsZero() && takenAt.Sub(newest.UTC()) > maxAge:
		return details, fmt.Errorf("backups: the newest item is more than %s older than the backup", maxAge)
	}

	return details, nil
}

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
