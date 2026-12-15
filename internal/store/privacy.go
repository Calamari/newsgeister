package store

import (
	"context"
	"database/sql"
	"time"
)

// Data export statuses (data_exports.status).
const (
	ExportPending = "pending"
	ExportReady   = "ready"
	ExportFailed  = "failed"
)

// Export is one "Download my data" request and its ZIP.
type Export struct {
	ID        int64
	UserID    int64
	Status    string
	Path      string
	Size      int64
	CreatedAt time.Time
	ReadyAt   *time.Time
	ExpiresAt *time.Time
}

const exportColumns = `id, user_id, status, coalesce(path, ''), coalesce(size, 0), created_at, ready_at, expires_at`

func scanExport(row interface{ Scan(...any) error }) (Export, error) {
	var e Export
	var ready, expires sql.NullTime
	err := row.Scan(&e.ID, &e.UserID, &e.Status, &e.Path, &e.Size, &e.CreatedAt, &ready, &expires)
	e.CreatedAt = e.CreatedAt.UTC()
	e.ReadyAt, e.ExpiresAt = nullTime(ready), nullTime(expires)

	return e, err
}

// LatestExport returns the person's newest export that didn't fail.
func (s *Store) LatestExport(ctx context.Context, userID int64) (Export, bool, error) {
	e, err := scanExport(s.db(ctx).QueryRowContext(ctx, `select `+exportColumns+` from data_exports
		where user_id = $1 and status <> 'failed' order by created_at desc, id desc limit 1`, userID))
	if isNoRows(err) {
		return Export{}, false, nil
	}

	return e, err == nil, err
}

// Export returns an export by its ID.
func (s *Store) Export(ctx context.Context, id int64) (Export, bool, error) {
	e, err := scanExport(s.db(ctx).QueryRowContext(ctx, `select `+exportColumns+` from data_exports where id = $1`, id))
	if isNoRows(err) {
		return Export{}, false, nil
	}

	return e, err == nil, err
}

// CreateExport records a pending export for the person.
func (s *Store) CreateExport(ctx context.Context, userID int64) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `insert into data_exports (user_id, status, created_at) values ($1, 'pending', $2)
		returning id`, userID, s.now(ctx).UTC()).Scan(&id)

	return id, err
}

// ExportReady records the export's ZIP and until when it is kept. It
// reports false when the export is gone (the account was deleted while
// the ZIP was written): the caller deletes the file and tells no one.
func (s *Store) ExportReady(ctx context.Context, id int64, path string, size int64, expires time.Time) (bool, error) {
	n, err := s.exec(ctx, `update data_exports set status = 'ready', path = $2, size = $3, ready_at = $4, expires_at = $5,
		error = null where id = $1 and status = 'pending'`, id, path, size, s.now(ctx).UTC(), expires.UTC())

	return n == 1, err
}

// LockPerson takes the lock that the data export and the account deletion
// share, until the caller's transaction ends: an export records its file
// either before the deletion lists the files, or finds the person gone.
func (s *Store) LockPerson(ctx context.Context, userID int64) error {
	return s.Lock(ctx, "privacy", userID)
}

// UsersExist returns which of the IDs are users.
func (s *Store) UsersExist(ctx context.Context, ids []int64) (map[int64]bool, error) {
	if len(ids) == 0 {
		return map[int64]bool{}, nil
	}
	rows, err := s.db(ctx).QueryContext(ctx, `select id from users where id = any($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}

	return out, rows.Err()
}

// ExportFailed records that building the export failed; the person may ask
// again at once.
func (s *Store) ExportFailed(ctx context.Context, id int64, reason string) error {
	_, err := s.exec(ctx, `update data_exports set status = 'failed', path = null, error = $2 where id = $1`, id, reason)

	return err
}

// ExpiredExports returns up to limit exports whose file is due for
// deletion (expired before now), and failed ones older than before.
func (s *Store) ExpiredExports(ctx context.Context, now, failedBefore time.Time, limit int) ([]Export, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select `+exportColumns+` from data_exports
		where expires_at < $1 or (status = 'failed' and created_at < $2) or (status = 'pending' and created_at < $2)
		order by id limit $3`, now.UTC(), failedBefore.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Export
	for rows.Next() {
		e, err := scanExport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}

	return out, rows.Err()
}

// DeleteExport deletes an export's row (its file is gone).
func (s *Store) DeleteExport(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `delete from data_exports where id = $1`, id)

	return err
}

// RequestDeletion marks the person's account for deletion: they can't
// sign in from now on, and every session of theirs ends.
func (s *Store) RequestDeletion(ctx context.Context, userID int64) error {
	if _, err := s.exec(ctx, `update users set deletion_requested_at = $2, remember_token = null where id = $1`,
		userID, s.now(ctx).UTC()); err != nil {
		return err
	}
	_, err := s.exec(ctx, `delete from sessions where user_id = $1`, userID)

	return err
}

// WaitingDeletion is an account whose deletion was asked for and hasn't
// happened yet.
type WaitingDeletion struct {
	UserID   int64
	Email    string
	Language string
}

// WaitingDeletions returns up to limit accounts whose deletion was asked
// for before before and that still exist: the deletion job failed for
// good, or was lost.
func (s *Store) WaitingDeletions(ctx context.Context, before time.Time, limit int) ([]WaitingDeletion, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id, email, coalesce(settings ->> 'summary_language', '') from users
		where deletion_requested_at < $1 order by deletion_requested_at, id limit $2`, before.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WaitingDeletion
	for rows.Next() {
		var w WaitingDeletion
		if err := rows.Scan(&w.UserID, &w.Email, &w.Language); err != nil {
			return nil, err
		}
		out = append(out, w)
	}

	return out, rows.Err()
}

// ExportPaths returns the files of the person's exports, which deleting
// the account must delete too.
func (s *Store) ExportPaths(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select path from data_exports where user_id = $1 and path is not null`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}

	return out, rows.Err()
}

// Deletion is what DeleteAccount needs besides the person.
type Deletion struct {
	// HandleUntil is until when the handle stays blocked for everyone.
	HandleUntil time.Time
	// ReceiptsUntil is until when receipts issued at a time are kept
	// (domain.ReceiptRetainedUntil).
	ReceiptsUntil func(issued time.Time) time.Time
}

// DeleteAccount deletes the person, in the caller's transaction, after
// billing.CloseAccount took them off their billing rows:
//
//   - their receipts and closed billing customer point to a tombstone,
//     kept until the receipts' retention ends, the receipts without the
//     address they were sent to (a closed customer without receipts goes
//     with PruneClosedBillingCustomers);
//   - a handle kept as text (eval_entries.labelled_by) is cleared;
//   - reports they filed stay without them (reporter_id is set null by
//     the foreign key; a name and address they gave go too), reports about
//     their content stay with the snapshot (author_id set null);
//   - their handle, and handles they gave up, stay reserved for no one;
//   - everything else of theirs goes with the row (on delete cascade:
//     subscriptions, rules, votes, saves, events, stats, comments,
//     recommendations, friends, invites, agent conversations, digest
//     settings and sends, exports, limits) and the sessions table, which
//     has no foreign key.
//
// It returns false when the person is gone already.
func (s *Store) DeleteAccount(ctx context.Context, userID int64, d Deletion) (bool, error) {
	var handle string
	err := s.db(ctx).QueryRowContext(ctx, `select handle from users where id = $1 for update`, userID).Scan(&handle)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := s.now(ctx).UTC()

	var receipts int
	var lastIssued sql.NullTime
	if err := s.db(ctx).QueryRowContext(ctx, `select count(*), max(coalesce(paid_at, created_at)) from billing_receipts
		where user_id = $1`, userID).Scan(&receipts, &lastIssued); err != nil {
		return false, err
	}
	if receipts > 0 {
		until := d.ReceiptsUntil(now)
		if lastIssued.Valid {
			until = d.ReceiptsUntil(lastIssued.Time)
		}
		var tombstone int64
		if err := s.db(ctx).QueryRowContext(ctx, `insert into account_tombstones (deleted_at, receipts_retained_until)
			values ($1, $2) returning id`, now, until.UTC()).Scan(&tombstone); err != nil {
			return false, err
		}
		// The customer billing.CloseAccount just closed: its payments carry
		// the provider customer ID the receipts' payments name.
		if _, err := s.exec(ctx, `update billing_customers set tombstone_id = $2
			where user_id is null and tombstone_id is null and provider_customer_id in (
				select p.provider_customer_id from billing_payments p join billing_receipts r
					on r.provider = p.provider and r.provider_payment_id = p.provider_payment_id
				where r.user_id = $1)`, userID, tombstone); err != nil {
			return false, err
		}
		// Kept without the address: a small business's receipt need not
		// name the buyer's email, and one of at most 250 euros need not
		// name the buyer at all (docs/how-to/legal.md, for the tax adviser).
		if _, err := s.exec(ctx, `update billing_receipts set tombstone_id = $2, user_id = null, email = null where user_id = $1`,
			userID, tombstone); err != nil {
			return false, err
		}
	}

	if _, err := s.exec(ctx, `update reports set reporter_name = null, reporter_email = null where reporter_id = $1`,
		userID); err != nil {
		return false, err
	}
	// Columns that keep a handle as text, not as a foreign key: an admin
	// who labelled eval entries.
	if _, err := s.exec(ctx, `update eval_entries set labelled_by = null where lower(labelled_by) = lower($1)`, handle); err != nil {
		return false, err
	}
	if _, err := s.exec(ctx, `update handle_reservations set user_id = null where user_id = $1`, userID); err != nil {
		return false, err
	}
	if _, err := s.exec(ctx, `insert into handle_reservations (handle, user_id, reserved_until) values ($1, null, $2)
		on conflict (handle) do update set user_id = null, reserved_until = greatest(handle_reservations.reserved_until, excluded.reserved_until)`,
		handle, d.HandleUntil.UTC()); err != nil {
		return false, err
	}
	if _, err := s.exec(ctx, `delete from sessions where user_id = $1`, userID); err != nil {
		return false, err
	}
	if _, err := s.exec(ctx, `delete from users where id = $1`, userID); err != nil {
		return false, err
	}

	return true, nil
}

// PruneSessions deletes the sessions idle since before.
func (s *Store) PruneSessions(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from sessions where last_activity < $1`, before.UTC())
}

// PruneCache deletes expired cache entries and locks (password reset
// tokens live in the cache) when the cache is in the database.
func (s *Store) PruneCache(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	for _, table := range []string{"cache", "cache_locks"} {
		m, err := s.exec(ctx, `delete from `+table+` where expiration < $1`, now.UTC())
		if err != nil {
			return n, err
		}
		n += m
	}

	return n, nil
}

// PruneScheduleRuns deletes the last runs of scheduled tasks that haven't
// run since before (a task that was removed or renamed).
func (s *Store) PruneScheduleRuns(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from schedule_runs where finished_at < $1`, before.UTC())
}

// PruneExpansionRuns deletes expander runs and finished assistant drafts
// from before before.
func (s *Store) PruneExpansionRuns(ctx context.Context, before time.Time) (int64, error) {
	runs, err := s.exec(ctx, `delete from item_expansions where ran_at < $1`, before.UTC())
	if err != nil {
		return 0, err
	}
	drafts, err := s.exec(ctx, `delete from expander_drafts where status <> 'pending' and updated_at < $1`, before.UTC())

	return runs + drafts, err
}

// PruneFailedJobs deletes jobs that failed before before.
func (s *Store) PruneFailedJobs(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from failed_jobs where failed_at < $1`, before.UTC())
}

// PruneHandleReservations deletes reservations that ended.
func (s *Store) PruneHandleReservations(ctx context.Context, now time.Time) (int64, error) {
	return s.exec(ctx, `delete from handle_reservations where reserved_until < $1`, now.UTC())
}

// PruneTombstones deletes what is left of deleted accounts whose receipts
// were kept long enough: the receipts, the closed customer with its
// payments, subscriptions and duplicates, and the tombstone.
func (s *Store) PruneTombstones(ctx context.Context, now time.Time) (int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id from account_tombstones where receipts_retained_until <= $1`, now.UTC())
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		for _, q := range []string{
			`delete from billing_receipts where tombstone_id = $1`,
			`delete from billing_payments where user_id is null and provider_customer_id in
				(select provider_customer_id from billing_customers where tombstone_id = $1)`,
			`delete from billing_subscriptions where user_id is null and provider_customer_id in
				(select provider_customer_id from billing_customers where tombstone_id = $1)`,
			`delete from billing_duplicates where user_id is null and provider_customer_id in
				(select provider_customer_id from billing_customers where tombstone_id = $1)`,
			`delete from billing_customers where tombstone_id = $1`,
			`delete from account_tombstones where id = $1`,
		} {
			if _, err := s.exec(ctx, q, id); err != nil {
				return 0, err
			}
		}
	}

	return int64(len(ids)), nil
}

// PruneClosedBillingCustomers deletes the closed customers of deleted
// accounts that have no receipts (nothing was had for a payment), closed
// before before, with their payments, subscriptions and duplicates: the
// customer is no longer gone through by the hourly check, and no refund
// of theirs is waiting. Those with receipts wait for their tombstone.
func (s *Store) PruneClosedBillingCustomers(ctx context.Context, before time.Time) (int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select c.provider_customer_id from billing_customers c
		where c.closed_at < $1 and c.user_id is null and c.tombstone_id is null
			and not exists (select from billing_duplicates d where d.provider_customer_id = c.provider_customer_id
				and d.refund_error is not null)
			and not exists (select from billing_payments p join billing_receipts r
				on r.provider = p.provider and r.provider_payment_id = p.provider_payment_id
				where p.provider_customer_id = c.provider_customer_id)
		order by c.id limit 1000`, before.UTC())
	if err != nil {
		return 0, err
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		for _, q := range []string{
			`delete from billing_payments where user_id is null and provider_customer_id = $1`,
			`delete from billing_subscriptions where user_id is null and provider_customer_id = $1`,
			`delete from billing_duplicates where user_id is null and provider_customer_id = $1`,
			`delete from billing_customers where provider_customer_id = $1 and closed_at is not null`,
		} {
			if _, err := s.exec(ctx, q, id); err != nil {
				return 0, err
			}
		}
	}

	return int64(len(ids)), nil
}

// PruneReports deletes decided reports whose last decision (on the report
// or on an objection to it) was before before, while no objection waits;
// their history and objections go with them. Reports still open after
// that long keep the report but lose the reporter's name and address.
func (s *Store) PruneReports(ctx context.Context, before time.Time) (int64, error) {
	n, err := s.exec(ctx, `delete from reports rp where rp.status <> 'open'
		and greatest(rp.handled_at, (select max(o.decided_at) from report_objections o where o.report_id = rp.id)) < $1
		and not exists (select from report_objections o where o.report_id = rp.id and o.decided_at is null)`, before.UTC())
	if err != nil {
		return n, err
	}
	m, err := s.exec(ctx, `update reports set reporter_name = null, reporter_email = null
		where status = 'open' and created_at < $1 and (reporter_name is not null or reporter_email is not null)`, before.UTC())

	return n + m, err
}
