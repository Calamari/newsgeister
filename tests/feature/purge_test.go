package feature_test

import (
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/tests"
)

// §4: the daily privacy:prune deletes what is past its retention, and
// keeps what isn't: invites, sessions, finished schedule runs, failed
// jobs, ended handle reservations, decided reports and deleted accounts'
// receipts (each period from internal/domain/retention.go).
func TestTheDailyPurgeDeletesWhatHasExpired(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ana := person(t, client, "ana_purge")

	seed := []string{
		`insert into invites (token_hash, inviter_id, expires_at, created_at) values ('\xa1', {ana}, now() - interval '1 day', now() - interval '31 days')`,
		`insert into invites (token_hash, inviter_id, expires_at, created_at) values ('\xa2', {ana}, now() + interval '1 day', now())`,
		`insert into sessions (id, user_id, payload, last_activity) values ('purge-old', {ana}, '', now() - interval '400 days')`,
		`insert into sessions (id, user_id, payload, last_activity) values ('purge-new', {ana}, '', now())`,
		`insert into schedule_runs (task, expression, finished_at, duration_ms, succeeded) values ('purge:old', '* * * * *', now() - interval '31 days', 1, true)`,
		`insert into schedule_runs (task, expression, finished_at, duration_ms, succeeded) values ('purge:new', '* * * * *', now(), 1, true)`,
		`insert into failed_jobs (job_id, connection, queue, payload, error, failed_at) values ('purge-old', 'database', 'default', '{}', 'x', now() - interval '31 days')`,
		`insert into failed_jobs (job_id, connection, queue, payload, error, failed_at) values ('purge-new', 'database', 'default', '{}', 'x', now())`,
		`insert into handle_reservations (handle, user_id, reserved_until) values ('purge_old', null, now() - interval '1 day')`,
		`insert into handle_reservations (handle, user_id, reserved_until) values ('purge_new', null, now() + interval '1 day')`,
		`insert into reports (reporter_id, target, location, snapshot, reason, status, created_at, handled_at)
			values ({ana}, 'page', 'https://example.com/old', '', 'spam', 'dismissed', now() - interval '400 days', now() - interval '366 days')`,
		`insert into reports (reporter_id, target, location, snapshot, reason, status, created_at, handled_at)
			values ({ana}, 'page', 'https://example.com/new', '', 'spam', 'dismissed', now() - interval '400 days', now() - interval '10 days')`,
		`insert into reports (reporter_id, target, location, snapshot, reason, status, created_at)
			values ({ana}, 'page', 'https://example.com/open', '', 'spam', 'open', now() - interval '400 days')`,
		`insert into account_tombstones (id, deleted_at, receipts_retained_until) values (900001, now() - interval '9 years', now() - interval '1 day')`,
		`insert into account_tombstones (id, deleted_at, receipts_retained_until) values (900002, now(), now() + interval '8 years')`,
	}
	for _, statement := range seed {
		exec(t, ctx, strings.ReplaceAll(statement, "{ana}", strconv.FormatInt(ana.ID, 10)))
	}

	client.Command("privacy:prune").AssertSuccessful()

	for _, c := range []struct {
		query     string
		want      int
		whatStays string
	}{
		{`select count(*) from invites where token_hash in ('\xa1', '\xa2')`, 1, "the open invite"},
		{`select count(*) from sessions where id like 'purge-%'`, 1, "the recent session"},
		{`select count(*) from schedule_runs where task like 'purge:%'`, 1, "the recent schedule run"},
		{`select count(*) from failed_jobs where job_id like 'purge-%'`, 1, "the recent failed job"},
		{`select count(*) from handle_reservations where handle in ('purge_old', 'purge_new')`, 1, "the running reservation"},
		{`select count(*) from reports where location like 'https://example.com/%'`, 2, "the recent decision and the open report"},
		{`select count(*) from account_tombstones where id in (900001, 900002)`, 1, "the tombstone whose receipts are kept"},
	} {
		var n int
		if err := db.From(ctx).QueryRowContext(ctx, c.query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != c.want {
			t.Errorf("%s: %d left, want %d (%s)", c.query, n, c.want, c.whatStays)
		}
	}
	var open int
	_ = db.From(ctx).QueryRowContext(ctx, `select count(*) from reports where location = 'https://example.com/open'`).Scan(&open)
	if open != 1 {
		t.Error("an open report was deleted")
	}
}
