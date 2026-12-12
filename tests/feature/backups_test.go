package feature_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"

	"app/admin"
	"app/backups"
	"app/internal/backup"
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
	state, err := backups.State(ctx)
	if err != nil || state.GoodBackup == nil || state.GoodRestore == nil {
		t.Errorf("the backup state: %+v, %v", state, err)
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
