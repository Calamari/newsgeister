package feature_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/queuetest"

	"app/accounts"
	"app/internal/domain"
	"app/models"
	"app/notices"
	"app/privacy"
	"app/tests"
)

const deletionPassword = "correct horse battery"

func withPassword(t *testing.T, client *laraveltest.Client) func(*models.User) {
	t.Helper()
	hashed, err := hash.Make(client.Context(), deletionPassword)
	if err != nil {
		t.Fatal(err)
	}

	return func(u *models.User) { u.Password = &hashed }
}

// textColumns are the text, JSON and array columns of every table but the
// framework's own (sessions are checked by user_id; the cache holds only
// keyed hashes) and event partitions.
func textColumns(t *testing.T, ctx context.Context) [][2]string {
	t.Helper()
	rows, err := db.From(ctx).QueryContext(ctx, `
		select c.table_name, c.column_name from information_schema.columns c
		join information_schema.tables tb on tb.table_schema = c.table_schema and tb.table_name = c.table_name
		where c.table_schema = 'public' and tb.table_type = 'BASE TABLE'
			and (c.data_type in ('text', 'character varying', 'json', 'jsonb', 'ARRAY') or c.udt_name = 'citext')
			and c.table_name not in ('migrations', 'cache', 'cache_locks', 'jobs', 'job_batches', 'schedule_runs')
			and not c.table_name ~ '_\d{4}_\d{2}$'
		order by 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		out = append(out, [2]string{table, column})
	}

	return out
}

// userColumns are the columns that name a person: every foreign key to
// users, and the sessions table's user_id (no foreign key).
func userColumns(t *testing.T, ctx context.Context) [][2]string {
	t.Helper()
	rows, err := db.From(ctx).QueryContext(ctx, `
		select distinct c.conrelid::regclass::text, a.attname from pg_constraint c
		join pg_attribute a on a.attrelid = c.conrelid and a.attnum = any (c.conkey)
		where c.contype = 'f' and c.confrelid = 'users'::regclass and not c.conrelid::regclass::text ~ '_\d{4}_\d{2}$'
		union select 'sessions', 'user_id' order by 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		out = append(out, [2]string{table, column})
	}

	return out
}

// §3: deleting an account deletes or anonymises every row of the person,
// keeps what the law asks for without them, blocks the handle and
// confirms to the old address.
func TestDeletingAnAccountLeavesNothingOfThePerson(t *testing.T) {
	w := newExportWorld(t)
	client, ctx := w.client, w.client.Context()
	ana := person(t, client, "anna_del", withPassword(t, client))
	befriend(t, client, ana, w.bob)
	story := w.storyID
	follow(t, client, ana.ID, sourceOf(t, client, story), "filter")
	anaRec := recommend(t, client.ActingAs(&ana), recommendBody{ItemID: story, Friends: []string{"bob"}, Note: "ANNA-NOTE"})
	client.ActingAs(&ana).PostJSON(fmt.Sprintf("/recommendations/%d/comments", w.bobRecID), map[string]any{"body": "x"})
	exec(t, ctx, `insert into votes (user_id, item_id, value, created_at, updated_at) values ($1, $2, 1, now(), now())`, ana.ID, story)
	exec(t, ctx, `insert into saves (user_id, item_id, created_at) values ($1, $2, now())`, ana.ID, story)
	exec(t, ctx, `insert into events (user_id, item_id, kind, at) values ($1, $2, 'open', now())`, ana.ID, story)
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'r', '{}', true, now(), now())`, ana.ID)
	exec(t, ctx, `insert into agent_conversations (user_id, item_id, state, created_at, updated_at) values ($1, $2, 'idle', now(), now())`, ana.ID, story)
	exec(t, ctx, `insert into invites (token_hash, inviter_id, email_hmac, expires_at, created_at) values ('\x02', $1, '\xbeef', now() + interval '1 day', now())`, ana.ID)
	exec(t, ctx, `insert into invite_sends (inviter_id, email_hmac, created_at) values ($1, '\xbeef', now())`, ana.ID)
	exec(t, ctx, `insert into digest_settings (user_id, enabled, minute, weekdays_only, stories, timezone, created_at, updated_at)
		values ($1, true, 420, false, 5, 'Europe/Berlin', now(), now())`, ana.ID)
	exec(t, ctx, `insert into sessions (id, user_id, ip_address, user_agent, payload, last_activity) values ('s-anna', $1, '1.2.3.4', 'x', '', now())`, ana.ID)
	exec(t, ctx, `insert into handle_reservations (handle, user_id, reserved_until) values ('anna_old', $1, now() + interval '10 days')`, ana.ID)
	// She reported bob's note; cleo reported hers.
	exec(t, ctx, `insert into reports (reporter_id, recommendation_id, target, snapshot, author_id, reason, status, created_at, reporter_name, reporter_email)
		values ($1, $2, 'note', 'BOB-PRIVATE-NOTE', $3, 'spam', 'open', now(), 'Anna Example', 'anna@example.org')`, ana.ID, w.bobRecID, w.bob.ID)
	exec(t, ctx, `insert into reports (reporter_id, recommendation_id, target, snapshot, author_id, reason, status, created_at)
		values ($1, $2, 'note', 'ANNA-NOTE', $3, 'spam', 'open', now())`, w.cleo.ID, anaRec.ID, ana.ID)
	// A receipt from a paid month, billing off.
	exec(t, ctx, `insert into billing_customers (user_id, provider, provider_customer_id, created_at) values ($1, 'mollie', 'cst_anna', now())`, ana.ID)
	exec(t, ctx, `insert into billing_payments (user_id, provider, provider_payment_id, provider_customer_id, sequence_type, status,
		amount_cents, currency, provider_created_at, paid_at, created_at, updated_at)
		values ($1, 'mollie', 'tr_anna', 'cst_anna', 'first', 'paid', 400, 'EUR', '2026-03-01', '2026-03-01', now(), now())`, ana.ID)
	exec(t, ctx, `insert into billing_receipts (number, user_id, provider, provider_payment_id, email, amount_cents, currency,
		net_cents, tax_cents, vat_rate_basis_points, vat_country, vat_evidence, interval, period_start, period_end, paid_at, created_at)
		values (9001, $1, 'mollie', 'tr_anna', 'anna_del@example.com', 400, 'EUR', 400, 0, 0, 'DE', 'card', 'month',
			'2026-03-01', '2026-04-01', '2026-03-01', '2026-03-01')`, ana.ID)
	// She labelled an eval entry once, as an admin (the handle is kept as text).
	exec(t, ctx, `insert into eval_entries (item_id, title, content_snapshot, expected, rubric_version, split, origin, labelled_by,
		created_at, updated_at) values ($1, 't', 'c', '{}', '1', 'dev', 'manual', 'Anna_Del', now(), now())`, story)
	// She asked for an export.
	emails := mailtest.New(client)
	client.ActingAs(&ana).From("/settings").Post("/settings/exports", nil).AssertRedirect("/settings")

	signIn(t, client, "anna_del@example.com")
	client.From("/settings").Post("/settings/deletion", url.Values{"handle": {"@Anna_Del"}, "password": {deletionPassword}}).
		AssertRedirect("/")

	for _, col := range userColumns(t, ctx) {
		var n int
		if err := db.From(ctx).QueryRowContext(ctx, fmt.Sprintf(`select count(*) from %s where %s = $1`, col[0], col[1]), ana.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			t.Errorf("%s.%s still names the deleted person (%d rows)", col[0], col[1], n)
		}
	}
	// No text column names her: not her handle, not her address (her
	// handle stays reserved for no one, by design).
	for _, col := range textColumns(t, ctx) {
		if col == [2]string{"handle_reservations", "handle"} {
			continue
		}
		var n int
		if err := db.From(ctx).QueryRowContext(ctx, fmt.Sprintf(`select count(*) from %s where %s::text ilike any($1)`, col[0], col[1]),
			[]string{"%anna_del%", "%anna_del@example.com%"}).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			t.Errorf("%s.%s still names the deleted person by handle or address (%d rows)", col[0], col[1], n)
		}
	}
	var snapshot string
	if err := db.From(ctx).QueryRowContext(ctx, `select snapshot from reports where author_id is null and reporter_id = $1`, w.cleo.ID).Scan(&snapshot); err != nil || snapshot != "ANNA-NOTE" {
		t.Errorf("the report about her content: %q, %v", snapshot, err)
	}
	var reporterName *string
	if err := db.From(ctx).QueryRowContext(ctx, `select reporter_name from reports where reporter_id is null and snapshot = 'BOB-PRIVATE-NOTE' and author_id = $1`, w.bob.ID).Scan(&reporterName); err != nil || reporterName != nil {
		t.Errorf("the report she filed: name %v, %v", reporterName, err)
	}
	var until time.Time
	if err := db.From(ctx).QueryRowContext(ctx, `select t.receipts_retained_until from billing_receipts r
		join account_tombstones t on t.id = r.tombstone_id where r.number = 9001 and r.user_id is null`).Scan(&until); err != nil {
		t.Fatalf("the receipt isn't kept with a tombstone: %v", err)
	}
	if want := domain.ReceiptRetainedUntil(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)); !until.Equal(want) {
		t.Errorf("receipts kept until %s, want %s", until, want)
	}
	var customerTombstone *int64
	_ = db.From(ctx).QueryRowContext(ctx, `select tombstone_id from billing_customers where provider_customer_id = 'cst_anna'`).Scan(&customerTombstone)
	if customerTombstone == nil {
		t.Error("the closed customer isn't linked to the tombstone")
	}
	for _, handle := range []string{"anna_del", "anna_old"} {
		if err := accounts.CheckHandle(ctx, handle, 0); !errors.Is(err, accounts.ErrHandleTaken) {
			t.Errorf("handle %s can be taken: %v", handle, err)
		}
	}
	client.Travel(domain.RetainDeletedHandles + domain.Day)
	client.Command("privacy:prune").AssertSuccessful()
	if err := accounts.CheckHandle(client.Context(), "anna_del", 0); err != nil {
		t.Errorf("after %s the handle is still blocked: %v", domain.RetainDeletedHandles, err)
	}

	var confirmed bool
	for _, e := range emails.Sent[privacy.Farewell]() {
		if e.HasTo("anna_del@example.com") && strings.Contains(e.Mailable.Subject, "deleted") {
			confirmed = true
		}
	}
	if !confirmed {
		t.Error("no confirmation to the old address")
	}
	// Signed out: the session is gone.
	client.Get("/stream").AssertRedirect("/login")
}

func TestDeletingNeedsTheHandleAndThePassword(t *testing.T) {
	client := tests.New(t)
	ana := person(t, client, "ana", withPassword(t, client))
	as := client.ActingAs(&ana).From("/settings")
	as.Post("/settings/deletion", url.Values{"handle": {"bob"}, "password": {deletionPassword}}).AssertInvalid("handle")
	as.Post("/settings/deletion", url.Values{"handle": {"ana"}, "password": {"wrong"}}).AssertInvalid("password")
	client.AssertDatabaseHas("users", db.Values{"id": ana.ID, "deletion_requested_at": nil})
}

// §3: an account without a password confirms by email.
func TestAnAccountWithoutAPasswordConfirmsDeletionByEmail(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := person(t, client, "ana", func(u *models.User) { u.Password = nil })
	other := person(t, client, "bob")
	client.ActingAs(&ana).From("/settings").Post("/settings/deletion", url.Values{"handle": {"ana"}}).AssertRedirect("/settings")
	client.AssertDatabaseHas("users", db.Values{"id": ana.ID})
	queued := emails.Queued[notices.Email]()
	if len(queued) != 1 {
		t.Fatalf("want one confirmation email, got %d", len(queued))
	}
	link := queued[0].Mailable.URL

	client.ActingAs(&other).Get(link).AssertNotFound()
	client.ActingAs(&ana).Get(link).AssertOK().AssertInertia("Settings/ConfirmDeletion")
	client.ActingAs(&ana).Post(link, nil).AssertRedirect("/")
	client.AssertDatabaseMissing("users", db.Values{"id": ana.ID})

	// An hour later the link is dead.
	client.ActingAs(&other).From("/settings").Post("/settings/deletion", url.Values{"handle": {"bob"}, "password": {"x"}}).AssertInvalid("password")
}

func TestTheConfirmationLinkExpires(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := person(t, client, "ana", func(u *models.User) { u.Password = nil })
	client.ActingAs(&ana).From("/settings").Post("/settings/deletion", url.Values{"handle": {"ana"}}).AssertRedirect("/settings")
	link := emails.Queued[notices.Email]()[0].Mailable.URL
	client.Travel(61 * time.Minute)
	client.ActingAs(&ana).Post(link, nil).AssertForbidden()
	client.AssertDatabaseHas("users", db.Values{"id": ana.ID})
}

// §3: while billing is off, Mollie can't be reached: a subscription that
// still looks live is ended in the database only (an admin checks it at
// Mollie, as the log says), and the deletion goes through.
func TestDeletionEndsALiveSubscriptionLocallyWhileBillingIsOff(t *testing.T) {
	client := tests.New(t)
	jobs := queuetest.New(client, queuetest.Only(privacy.DeleteAccount{}))
	ana := person(t, client, "ana", withPassword(t, client))
	ctx := client.Context()
	exec(t, ctx, `insert into billing_customers (user_id, provider, provider_customer_id, created_at) values ($1, 'mollie', 'cst_live', now())`, ana.ID)
	exec(t, ctx, `insert into billing_subscriptions (user_id, provider, provider_subscription_id, provider_customer_id, status,
		interval, amount_cents, currency, provider_created_at, created_at, updated_at)
		values ($1, 'mollie', 'sub_live', 'cst_live', 'active', 'month', 400, 'EUR', now(), now(), now())`, ana.ID)
	signIn(t, client, "ana@example.com")
	client.From("/settings").Post("/settings/deletion", url.Values{"handle": {"ana"}, "password": {deletionPassword}}).AssertRedirect("/")
	pushed := jobs.Pushed[privacy.DeleteAccount]()
	if len(pushed) != 1 {
		t.Fatalf("want one deletion job, got %d", len(pushed))
	}
	client.Attempt(pushed[0].Job).AssertSucceeded()
	client.AssertDatabaseMissing("users", db.Values{"id": ana.ID})
	client.AssertDatabaseHas("billing_subscriptions", db.Values{"provider_subscription_id": "sub_live", "status": "canceled",
		"ended_by": "app", "user_id": nil})
	client.AssertDatabaseHas("billing_customers", db.Values{"provider_customer_id": "cst_live", "user_id": nil})
}

func signIn(t *testing.T, client *laraveltest.Client, email string) {
	t.Helper()
	client.Post("/login", url.Values{"email": {email}, "password": {deletionPassword}})
}

// §3: every foreign key that deleting an account, a source or an item
// reaches (to that table, and to each table a cascade from it deletes from)
// has an index that its cascade can use, so deleting never scans a table.
func TestEveryCascadeOfADeletionUsesAnIndex(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	keys := cascadeKeys(t, ctx)
	if len(keys) < 30 {
		t.Fatalf("only %d foreign keys found", len(keys))
	}
	for _, fk := range keys {
		plan := genericPlan(t, ctx, fmt.Sprintf("select 1 from %s where %s = $1", fk[0], fk[1]))
		if strings.Contains(plan, "Seq Scan") {
			t.Errorf("%s.%s: deleting scans the table: %s", fk[0], fk[1], plan)
		}
	}
}

// cascadeKeys lists the foreign keys that deleting a user, a source or an
// item reaches: those to these tables, and those to every table a cascade
// from them deletes from.
func cascadeKeys(t *testing.T, ctx context.Context) [][2]string {
	t.Helper()
	rows, err := db.From(ctx).QueryContext(ctx, `
		with recursive reach(rel) as (
			select unnest(array['users', 'sources', 'items']::regclass[])
			union
			select c.conrelid from pg_constraint c join reach r on c.confrelid = r.rel
			where c.contype = 'f' and c.confdeltype = 'c' and c.conparentid = 0
		)
		select distinct c.conrelid::regclass::text, a.attname from pg_constraint c
		join pg_attribute a on a.attrelid = c.conrelid and a.attnum = c.conkey[1]
		where c.contype = 'f' and c.conparentid = 0 and c.confdeltype in ('c', 'n', 'd')
			and c.confrelid in (select rel from reach)
		order by 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		out = append(out, [2]string{table, column})
	}

	return out
}

// genericPlan is the plan of query with its $1 unknown, as a cascade
// trigger's saved plan can be, with table scans discouraged: a small table
// is scanned even with an index, so a scan here means no index can serve.
func genericPlan(t *testing.T, ctx context.Context, query string) string {
	t.Helper()
	var lines []string
	err := db.Transaction(ctx, func(ctx context.Context) error {
		for _, statement := range []string{"set local plan_cache_mode = force_generic_plan", "set local enable_seqscan = off",
			"prepare cascade_probe(bigint) as " + query} {
			if _, err := db.Exec(ctx, statement); err != nil {
				return err
			}
		}
		rows, err := db.From(ctx).QueryContext(ctx, "explain execute cascade_probe(0)")
		if err != nil {
			return err
		}
		for rows.Next() {
			var line string
			_ = rows.Scan(&line)
			lines = append(lines, strings.TrimSpace(line))
		}
		rows.Close()
		for _, statement := range []string{"deallocate cascade_probe", "reset enable_seqscan", "reset plan_cache_mode"} {
			if _, err := db.Exec(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return strings.Join(lines, " | ")
}
