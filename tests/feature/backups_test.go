package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	osexec "os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/jackc/pgx/v5"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"

	"app/admin"
	"app/backups"
	"app/internal/backup"
	"app/services"
	"app/tests"
)

// pgTools is BACKUP_PG_TOOLS for the round trip: the process's own (as
// CI sets it, scripts/pg-tools.sh), or none when this machine's pg_dump
// is as new as the server (17).
func pgTools(t *testing.T) string {
	t.Helper()
	if tools := os.Getenv("BACKUP_PG_TOOLS"); tools != "" {
		if fields := strings.Fields(tools); !filepath.IsAbs(fields[0]) && strings.Contains(fields[0], "/") {
			fields[0] = filepath.Join(config.Root(), fields[0])
			tools = strings.Join(fields, " ")
		}
		return tools
	}
	out, err := osexec.Command("pg_dump", "--version").Output()
	if m := regexp.MustCompile(`(\d+)\.`).FindSubmatch(out); err == nil && m != nil {
		if major, _ := strconv.Atoi(string(m[1])); major >= 17 {
			return ""
		}
	}
	t.Skip("needs pg_dump 17 or BACKUP_PG_TOOLS=scripts/pg-tools.sh")

	return ""
}

// backupKey makes a throwaway age key for the test: its file and its
// public key.
func backupKey(t *testing.T) (string, string) {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "restore-test.key")
	if err := os.WriteFile(file, []byte(id.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	return file, id.Recipient().String()
}

// A backup is dumped, encrypted and stored; the restore test reads it
// back into a database of its own, checks it and drops it; expired
// backups are deleted.
func TestABackupRoundTripsThroughTheRestoreTest(t *testing.T) {
	tools := pgTools(t)
	keyFile, recipient := backupKey(t)
	client := tests.NewCommitting(t, laraveltest.Env(map[string]string{
		"BACKUP_DISK": "local", "BACKUP_AGE_RECIPIENTS": recipient,
		"BACKUP_AGE_IDENTITY_FILE": keyFile, "BACKUP_PG_TOOLS": tools,
	}))
	ctx := client.Context()
	// This database outlives the test: the person is new each run, and goes.
	user := person(t, client, fmt.Sprintf("backup_%d", stamp()))
	t.Cleanup(func() {
		if _, err := db.Exec(context.WithoutCancel(ctx), "delete from users where id = $1", user.ID); err != nil {
			t.Error(err)
		}
	})
	disk := storage.Use("local")
	source := streamSource(t, client, fmt.Sprintf("Backup %d", stamp()))

	// A database without items fails the restore test.
	first, err := backups.Run(ctx)
	if err != nil {
		t.Fatalf("backup:run: %v", err)
	}
	if failed, err := backups.RestoreTest(ctx); err == nil || !strings.Contains(err.Error(), "has no items") {
		t.Errorf("a restore without items: %v (%s)", err, failed.Details)
	}
	if err := disk.Delete(ctx, first.Object); err != nil {
		t.Fatal(err)
	}
	addStory(t, client, fixtureStory{Source: source, Title: "A story to back up"})

	// A restore test database left by a run that died more than a day ago
	// goes; a newer one stays.
	base := strings.TrimPrefix(must(url.Parse(services.From(ctx).Backups.DatabaseURL)).Path, "/")
	stale, recent := base+"_restore_test_20200101t000000", base+"_restore_test_"+time.Now().Add(-2*time.Hour).UTC().Format("20060102t150405")
	for _, name := range []string{stale, recent} {
		exec(t, ctx, `create database `+pgx.Identifier{name}.Sanitize())
	}
	t.Cleanup(func() {
		for _, name := range []string{stale, recent} {
			_, _ = db.Exec(context.WithoutCancel(ctx), `drop database if exists `+pgx.Identifier{name}.Sanitize()+` with (force)`)
		}
	})

	// Backups of the last 60 days, one a day: the rotation keeps 7 daily,
	// 4 weekly and up to 6 monthly of them.
	now := client.Now()
	for d := 1; d <= 60; d++ {
		if err := disk.Put(ctx, backup.Name(now.Add(-time.Duration(d)*24*time.Hour)), []byte("old")); err != nil {
			t.Fatal(err)
		}
	}

	res, err := backups.Run(ctx)
	if err != nil {
		t.Fatalf("backup:run: %v", err)
	}
	if !strings.HasPrefix(res.Object, "postgres/") || !strings.HasSuffix(res.Object, ".dump.age") || res.Bytes < 1000 {
		t.Errorf("the backup: %+v", res)
	}
	stored, err := disk.Get(ctx, res.Object)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(stored, []byte("age-encryption.org/v1")) || bytes.Contains(stored, []byte("CREATE TABLE")) {
		t.Error("the stored backup isn't age-encrypted")
	}
	var left int
	for range disk.AllFiles(ctx, backup.Prefix) {
		left++
	}
	if left < 10 || left > 14 || len(res.Deleted) != 61-left {
		t.Errorf("after the rotation %d backups are left, %d deleted", left, len(res.Deleted))
	}

	restored, err := backups.RestoreTest(ctx)
	if err != nil {
		t.Fatalf("backup:restore-test: %v (%s)", err, restored.Details)
	}
	if restored.Object != res.Object || !strings.Contains(restored.Details, "users ") || !strings.Contains(restored.Details, "migrations ") {
		t.Errorf("the restore test: %+v", restored)
	}
	exists, err := db.SelectOne[bool](ctx, `select exists (select from pg_database where datname = $1)`, restored.Restored)
	if err != nil || exists {
		t.Errorf("the restore test's database %s is still there (%v)", restored.Restored, err)
	}
	for name, want := range map[string]bool{stale: false, recent: true} {
		if exists, err := db.SelectOne[bool](ctx, `select exists (select from pg_database where datname = $1)`, name); err != nil || exists != want {
			t.Errorf("the restore test database %s exists: %v, want %v (%v)", name, exists, want, err)
		}
	}
	state, err := backups.State(ctx)
	if err != nil || state.GoodBackup == nil || state.GoodRestore == nil {
		t.Errorf("the backup state: %+v, %v", state, err)
	}

	// The real restore (backup:restore) goes into an empty database only.
	if _, err := backups.Restore(ctx, "", keyFile, services.From(ctx).Backups.DatabaseURL); err == nil ||
		!strings.Contains(err.Error(), "restore into an empty one") {
		t.Errorf("a restore into the live database: %v", err)
	}
	empty := base + "_restore_cmd_test"
	exec(t, ctx, `drop database if exists `+pgx.Identifier{empty}.Sanitize()+` with (force)`)
	exec(t, ctx, `create database `+pgx.Identifier{empty}.Sanitize())
	defer exec(t, context.WithoutCancel(ctx), `drop database if exists `+pgx.Identifier{empty}.Sanitize()+` with (force)`)
	target := must(url.Parse(services.From(ctx).Backups.DatabaseURL))
	target.Path = "/" + empty
	if got, err := backups.Restore(ctx, "", keyFile, target.String()); err != nil || got.Object != res.Object ||
		!strings.Contains(got.Details, "items 1") {
		t.Errorf("backup:restore: %+v, %v", got, err)
	}
	if _, err := db.Exec(ctx, `delete from backup_runs`); err != nil {
		t.Fatal(err)
	}
}

// A failed backup is recorded, and the overview (and so monitor:check)
// warns about it.
func TestAFailedBackupWarns(t *testing.T) {
	_, recipient := backupKey(t)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BACKUP_DISK": "local", "BACKUP_AGE_RECIPIENTS": recipient, "BACKUP_PG_TOOLS": "false",
	}))
	if _, err := backups.Run(client.Context()); err == nil {
		t.Fatal("a backup whose pg_dump fails succeeded")
	}
	client.AssertDatabaseHas("backup_runs", db.Values{"kind": "backup", "ok": false})
	state, err := admin.Load(client.Context(), client.Now())
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, w := range state.Warnings() {
		if w.Key == "backup" && strings.Contains(w.Text, "The last backup failed") {
			found = true
		}
	}
	if !found {
		t.Errorf("no backup warning: %+v", state.Warnings())
	}
	// Nothing half-written is left.
	for name := range storage.Use("local").AllFiles(client.Context(), backup.Prefix) {
		t.Errorf("a failed backup left %s", name)
	}
}

func TestBackupsWithoutSettingsDoNothing(t *testing.T) {
	client := tests.New(t)
	if _, err := backups.Run(client.Context()); err != backups.ErrNotConfigured {
		t.Errorf("backup:run without settings: %v", err)
	}

	// The scheduled tasks skip quietly. Several tasks are due at once, so
	// this runs outside the test transaction.
	scheduler := tests.NewCommitting(t)
	if _, err := db.Exec(scheduler.Context(), "delete from schedule_runs"); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{
		time.Date(2026, 12, 13, 2, 47, 0, 0, time.UTC), // backup:run
		time.Date(2026, 12, 13, 4, 41, 0, 0, time.UTC), // Sunday: backup:restore-test
	} {
		scheduler.TravelTo(at)
		scheduler.Command("schedule:run").AssertSuccessful()
	}
	for _, task := range []string{"backup:run", "backup:restore-test"} {
		scheduler.AssertDatabaseHas("schedule_runs", db.Values{"task": task, "succeeded": true})
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}

// When the upload fails, pg_dump is stopped with it: a dump left blocked
// on its output would keep its snapshot, connection and locks for as long
// as the scheduler runs (its tasks' contexts are never canceled).
func TestAFailedUploadStopsPgDump(t *testing.T) {
	if _, err := osexec.LookPath("pgrep"); err != nil {
		t.Skip("needs pgrep")
	}
	dir := t.TempDir()
	size := fmt.Sprint(64<<20 + stamp()%1000)
	script := filepath.Join(dir, "fake-pg-dump.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec head -c "+size+" /dev/zero\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// An S3 that starts a multipart upload and refuses its parts.
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		switch {
		case r.Method == http.MethodPost && r.URL.Query().Has("uploads"):
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>u1</UploadId></InitiateMultipartUploadResult>`))
		case r.Method == http.MethodPut && r.URL.Query().Has("partNumber"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code><Message>no</Message></Error>`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer s3.Close()
	_, recipient := backupKey(t)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BACKUP_BUCKET": "b", "BACKUP_ENDPOINT": s3.URL, "BACKUP_USE_PATH_STYLE_ENDPOINT": "true",
		"BACKUP_ACCESS_KEY_ID": "x", "BACKUP_SECRET_ACCESS_KEY": "y",
		"BACKUP_AGE_RECIPIENTS": recipient, "BACKUP_PG_TOOLS": script,
	}))
	done := make(chan error, 1)
	go func() { _, err := backups.Run(context.WithoutCancel(client.Context())); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the backup succeeded")
		}
	case <-time.After(60 * time.Second):
		t.Fatal("backup:run hung")
	}
	running := func() string {
		out, _ := osexec.Command("pgrep", "-af", "head -c "+size).Output()
		return string(bytes.TrimSpace(out))
	}
	deadline := time.Now().Add(time.Second)
	for running() != "" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if out := running(); out != "" {
		t.Errorf("a second after backup:run returned, the dump is still running: %s", out)
		_ = osexec.Command("pkill", "-f", "head -c "+size).Run()
	}
	client.AssertDatabaseHas("backup_runs", db.Values{"kind": "backup", "ok": false})
}

// The restore test checks the database server's disk has room for a copy
// first; without it, it fails (the overview warns and the admins get an
// email) and restores nothing.
func TestTheRestoreTestNeedsRoomOnTheDisk(t *testing.T) {
	keyFile, recipient := backupKey(t)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BACKUP_DISK": "local", "BACKUP_AGE_RECIPIENTS": recipient, "BACKUP_AGE_IDENTITY_FILE": keyFile,
		"BACKUP_PG_TOOLS": "false", "BACKUP_RESTORE_DATA_DIR": t.TempDir(),
	}))
	ctx := client.Context()
	free := backups.FreeSpace
	backups.FreeSpace = func(string) (uint64, error) { return 2 << 30, nil }
	t.Cleanup(func() { backups.FreeSpace = free })
	taken := client.Now().Add(-time.Hour)
	if err := storage.Use("local").Put(ctx, backup.Name(taken), []byte("age-encryption.org/v1 …")); err != nil {
		t.Fatal(err)
	}
	exec(t, ctx, `insert into backup_runs (kind, started_at, finished_at, ok, object, bytes) values ('backup', $1, $1, true, $2, $3)`,
		taken.UTC(), backup.Name(taken), int64(1<<30))

	_, err := backups.RestoreTest(ctx)
	if !errors.Is(err, backups.ErrNoRoom) {
		t.Fatalf("a restore test without room: %v", err)
	}
	client.AssertDatabaseHas("backup_runs", db.Values{"kind": "restore-test", "ok": false})
	state, err := admin.Load(ctx, client.Now())
	if err != nil {
		t.Fatal(err)
	}
	var warned bool
	for _, w := range state.Warnings() {
		warned = warned || (w.Key == "restore-test" && strings.Contains(w.Text, "not enough free disk"))
	}
	if !warned {
		t.Errorf("no restore test warning: %+v", state.Warnings())
	}

	// With room, it goes on to restore (and here fails at pg_restore).
	backups.FreeSpace = func(string) (uint64, error) { return 4 << 30, nil }
	if _, err := backups.RestoreTest(ctx); err == nil || errors.Is(err, backups.ErrNoRoom) {
		t.Errorf("with room: %v", err)
	}
}
