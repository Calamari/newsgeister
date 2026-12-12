package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"time"

	"app/internal/digest"
)

// DigestSettings are a person's morning digest settings. NextAt and NextDay
// are the next due digest, nil while it is off.
type DigestSettings struct {
	UserID           int64
	Enabled          bool
	Minute           int
	WeekdaysOnly     bool
	Stories          int
	Timezone         string
	NextAt           *time.Time
	NextDay          digest.Day
	SuppressedReason string
	SuppressedAt     *time.Time
}

// DigestSettings returns the person's digest settings; ok is false when
// they never answered the offer nor saved the section.
func (s *Store) DigestSettings(ctx context.Context, userID int64) (settings DigestSettings, ok bool, err error) {
	var next, suppressedAt sql.NullTime
	var day sql.NullString
	var reason sql.NullString
	err = s.db(ctx).QueryRowContext(ctx, `
		select user_id, enabled, minute, weekdays_only, stories, timezone, next_digest_at, next_digest_day::text,
			suppressed_reason, suppressed_at
		from digest_settings where user_id = $1`, userID).
		Scan(&settings.UserID, &settings.Enabled, &settings.Minute, &settings.WeekdaysOnly, &settings.Stories,
			&settings.Timezone, &next, &day, &reason, &suppressedAt)
	if isNoRows(err) {
		return DigestSettings{}, false, nil
	}
	if err != nil {
		return DigestSettings{}, false, err
	}
	settings.NextAt, settings.SuppressedAt, settings.SuppressedReason = nullTime(next), nullTime(suppressedAt), reason.String
	if day.Valid {
		if settings.NextDay, err = digest.ParseDay(day.String); err != nil {
			return DigestSettings{}, false, err
		}
	}

	return settings, true, nil
}

// LockDigest makes changes to one person's digest settings take turns
// until the transaction ends.
func (s *Store) LockDigest(ctx context.Context, userID int64) error {
	return s.Lock(ctx, "digest", userID)
}

// SaveDigestSettings stores the person's digest settings, with the next
// digest as given; turning it on again clears a suppression.
func (s *Store) SaveDigestSettings(ctx context.Context, d DigestSettings) error {
	var day any
	if d.NextAt != nil {
		day = d.NextDay.String()
	}
	_, err := s.exec(ctx, `
		insert into digest_settings (user_id, enabled, minute, weekdays_only, stories, timezone, next_digest_at, next_digest_day,
			suppressed_reason, suppressed_at, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8::date, $9, $10, $11, $11)
		on conflict (user_id) do update set enabled = excluded.enabled, minute = excluded.minute,
			weekdays_only = excluded.weekdays_only, stories = excluded.stories, timezone = excluded.timezone,
			next_digest_at = excluded.next_digest_at, next_digest_day = excluded.next_digest_day,
			suppressed_reason = excluded.suppressed_reason, suppressed_at = excluded.suppressed_at,
			updated_at = excluded.updated_at`,
		d.UserID, d.Enabled, d.Minute, d.WeekdaysOnly, d.Stories, d.Timezone, utcOrNil(d.NextAt), day,
		text(d.SuppressedReason), utcOrNil(d.SuppressedAt), s.now(ctx))

	return err
}

func utcOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}

	return t.UTC()
}

// LastDigestDay is the latest local day the person has a digest for, in
// any state (queued, sent, skipped or failed); zero when there is none.
func (s *Store) LastDigestDay(ctx context.Context, userID int64) (digest.Day, error) {
	var day sql.NullString
	err := s.db(ctx).QueryRowContext(ctx, `select max(local_date)::text from digest_sends where user_id = $1`, userID).Scan(&day)
	if err != nil || !day.Valid {
		return digest.Day{}, err
	}

	return digest.ParseDay(day.String)
}

// DueDigest is a person whose digest is due.
type DueDigest struct {
	UserID       int64
	At           time.Time
	Day          digest.Day
	Minute       int
	WeekdaysOnly bool
	Timezone     string
}

// LockDueDigests returns up to limit people whose next digest is due at
// now, earliest first, and locks their settings until the transaction
// ends. Rows another transaction holds are passed over, so two schedulers
// share the work instead of doing it twice.
func (s *Store) LockDueDigests(ctx context.Context, now time.Time, limit int) ([]DueDigest, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select user_id, next_digest_at, next_digest_day::text, minute, weekdays_only, timezone
		from digest_settings
		where next_digest_at <= $1
		order by next_digest_at
		limit $2
		for update skip locked`, now.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var due []DueDigest
	for rows.Next() {
		var d DueDigest
		var day string
		if err := rows.Scan(&d.UserID, &d.At, &day, &d.Minute, &d.WeekdaysOnly, &d.Timezone); err != nil {
			return nil, err
		}
		if d.Day, err = digest.ParseDay(day); err != nil {
			return nil, err
		}
		d.At = d.At.UTC()
		due = append(due, d)
	}

	return due, rows.Err()
}

// DigestMove is a person's next digest, after the scheduler queued one.
type DigestMove struct {
	UserID int64
	At     time.Time
	Day    digest.Day
}

// MoveDigests sets the next digest of each person.
func (s *Store) MoveDigests(ctx context.Context, moves []DigestMove) error {
	if len(moves) == 0 {
		return nil
	}
	users, ats, days := make([]int64, len(moves)), make([]time.Time, len(moves)), make([]string, len(moves))
	for i, m := range moves {
		users[i], ats[i], days[i] = m.UserID, m.At.UTC(), m.Day.String()
	}
	_, err := s.exec(ctx, `
		update digest_settings d set next_digest_at = m.at, next_digest_day = m.day::date, updated_at = $4
		from unnest($1::bigint[], $2::timestamp[], $3::text[]) as m(user_id, at, day)
		where d.user_id = m.user_id`, users, ats, days, s.now(ctx))

	return err
}

// Digest send states. A digest is queued by the scheduler, sending once a
// job rendered and stored it (the outbox), and sent once the provider took
// it; or skipped, or failed.
const (
	DigestQueued  = "queued"
	DigestSending = "sending"
	DigestSent    = "sent"
	DigestSkipped = "skipped"
	DigestFailed  = "failed"
)

// Reasons a digest was skipped or failed.
const (
	DigestNothingNew = "nothing_new"
	DigestLate       = "late"
	DigestOff        = "off"
	DigestNoAddress  = "no_address"
	DigestMailer     = "mailer"
	// DigestError: the job couldn't build or store the digest before its
	// retries ran out (the database, not the mailer).
	DigestError = "error"
)

// DigestSend is one person's digest of one local day.
type DigestSend struct {
	ID          int64
	UserID      int64
	Day         digest.Day
	DueAt       time.Time
	Status      string
	Reason      string
	Attempts    int
	CoversUntil *time.Time
	SentAt      *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// QueueDigests records the digests as queued (each due's UserID, Day and
// At) at now and returns those that were new: a day that has one already (a
// second scheduler, an earlier run) is left as it is.
func (s *Store) QueueDigests(ctx context.Context, now time.Time, due []DueDigest) ([]DueDigest, error) {
	if len(due) == 0 {
		return nil, nil
	}
	users, days, ats := make([]int64, len(due)), make([]string, len(due)), make([]time.Time, len(due))
	for i, d := range due {
		users[i], days[i], ats[i] = d.UserID, d.Day.String(), d.At.UTC()
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		select q.user_id, q.day::date, q.at, 'queued', $4, $4
		from unnest($1::bigint[], $2::text[], $3::timestamp[]) as q(user_id, day, at)
		on conflict (user_id, local_date) do nothing
		returning user_id, local_date::text`, users, days, ats, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	queued := map[[2]string]bool{}
	for rows.Next() {
		var user int64
		var day string
		if err := rows.Scan(&user, &day); err != nil {
			return nil, err
		}
		queued[[2]string{fmt.Sprint(user), day}] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var fresh []DueDigest
	for _, d := range due {
		if queued[[2]string{fmt.Sprint(d.UserID), d.Day.String()}] {
			fresh = append(fresh, d)
		}
	}

	return fresh, nil
}

const digestSendColumns = `id, user_id, local_date::text, due_at, status, coalesce(reason, ''), attempts, covers_until, sent_at,
	created_at, updated_at`

func scanDigestSend(row interface{ Scan(...any) error }) (DigestSend, error) {
	var d DigestSend
	var day string
	var covers, sent sql.NullTime
	if err := row.Scan(&d.ID, &d.UserID, &day, &d.DueAt, &d.Status, &d.Reason, &d.Attempts, &covers, &sent,
		&d.CreatedAt, &d.UpdatedAt); err != nil {
		return DigestSend{}, err
	}
	var err error
	d.Day, err = digest.ParseDay(day)
	d.DueAt, d.CoversUntil, d.SentAt = d.DueAt.UTC(), nullTime(covers), nullTime(sent)

	return d, err
}

// DigestSendOf returns the person's digest of day; forUpdate locks the row
// until the transaction ends, so a concurrent job waits for this one's
// outcome.
func (s *Store) DigestSendOf(ctx context.Context, userID int64, day digest.Day, forUpdate bool) (DigestSend, bool, error) {
	query := `select ` + digestSendColumns + ` from digest_sends where user_id = $1 and local_date = $2::date`
	if forUpdate {
		query += ` for update`
	}
	d, err := scanDigestSend(s.db(ctx).QueryRowContext(ctx, query, userID, day.String()))
	if isNoRows(err) {
		return DigestSend{}, false, nil
	}

	return d, err == nil, err
}

// LostDigests are digests of the last two days whose job seems lost: a
// queued one no job claimed for lostAfter, or a sending one whose delivery
// stopped (no lease) and was last tried lostAfter ago, or stuckAfter ago
// once it failed (its own job retries it with backoff meanwhile). Their
// updated_at moves to now, so the next look passes them over for as long
// again. Only queued and sending rows are read (digest_sends_open_index).
func (s *Store) LostDigests(ctx context.Context, now time.Time, lostAfter, stuckAfter time.Duration, limit int) ([]DigestSend, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		update digest_sends set updated_at = $1
		where id in (
			select id from digest_sends
			where status in ('queued', 'sending') and due_at > $3
				and (delivering_until is null or delivering_until < $1::timestamp)
				and updated_at < case when status = 'sending' and attempts > 0 then $4::timestamp else $2::timestamp end
			order by due_at limit $5
			for update skip locked
		)
		returning `+digestSendColumns,
		now.UTC(), now.Add(-lostAfter).UTC(), now.Add(-48*time.Hour).UTC(), now.Add(-stuckAfter).UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lost []DigestSend
	for rows.Next() {
		d, err := scanDigestSend(rows)
		if err != nil {
			return nil, err
		}
		lost = append(lost, d)
	}

	return lost, rows.Err()
}

// CloseStaleDigests ends the digests still queued or sending two days
// after they were due (the scheduler was down that long): queued ones as
// skipped late, sending ones as failed.
func (s *Store) CloseStaleDigests(ctx context.Context, now time.Time) (int64, error) {
	return s.exec(ctx, `
		update digest_sends set status = case when status = 'queued' then 'skipped' else 'failed' end,
			reason = case when status = 'queued' then 'late' else 'mailer' end,
			email = null, delivering_until = null, updated_at = $1
		where status in ('queued', 'sending') and due_at <= $2`, now.UTC(), now.Add(-48*time.Hour).UTC())
}

// DigestOutcome is how a digest ended.
type DigestOutcome struct {
	Status          string
	Reason          string
	Stories         int
	Recommendations int
	// CoversUntil is how far the stories it looked at reach (sent, or
	// skipped with nothing new): the next digest starts there.
	CoversUntil *time.Time
	Error       string
}

// FinishDigest records the outcome of the digest, if it is still queued;
// false when another job finished it first.
func (s *Store) FinishDigest(ctx context.Context, id int64, o DigestOutcome) (bool, error) {
	now := s.now(ctx)
	var sentAt any
	if o.Status == DigestSent {
		sentAt = now.UTC()
	}
	n, err := s.exec(ctx, `
		update digest_sends set status = $2, reason = $3, stories = $4, recommendations = $5, covers_until = $6,
			error = coalesce($7, error), sent_at = $8, updated_at = $9
		where id = $1 and status = 'queued'`,
		id, o.Status, text(o.Reason), o.Stories, o.Recommendations, utcOrNil(o.CoversUntil), text(o.Error), sentAt, now.UTC())

	return n == 1, err
}

// ClaimedDigest is a digest a job rendered: the email as stored for its
// delivery, and what it holds.
type ClaimedDigest struct {
	Email           []byte
	Stories         int
	Recommendations int
	CoversUntil     time.Time
	// LeaseUntil is how long the claiming job delivers it before another
	// may.
	LeaseUntil time.Time
}

// ClaimDigest stores the rendered digest of a queued row and marks it
// sending, leased to the claiming job; false when the row isn't queued.
func (s *Store) ClaimDigest(ctx context.Context, id int64, c ClaimedDigest) (bool, error) {
	n, err := s.exec(ctx, `
		update digest_sends set status = 'sending', email = $2, stories = $3, recommendations = $4, covers_until = $5,
			delivering_until = $6, updated_at = $7
		where id = $1 and status = 'queued'`,
		id, c.Email, c.Stories, c.Recommendations, c.CoversUntil.UTC(), c.LeaseUntil.UTC(), s.now(ctx))

	return n == 1, err
}

// LeaseDigestDelivery takes the delivery of a sending digest until until
// and returns its stored email; ok is false when it isn't sending or
// another delivery holds it.
func (s *Store) LeaseDigestDelivery(ctx context.Context, id int64, now, until time.Time) (email []byte, ok bool, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `
		update digest_sends set delivering_until = $3, updated_at = $2
		where id = $1 and status = 'sending' and (delivering_until is null or delivering_until < $2)
		returning email`, id, now.UTC(), until.UTC()).Scan(&email)
	if isNoRows(err) {
		return nil, false, nil
	}

	return email, err == nil, err
}

// DigestDelivered records that the provider took the digest: sent, and
// the stored email is dropped.
func (s *Store) DigestDelivered(ctx context.Context, id int64) error {
	now := s.now(ctx)
	_, err := s.exec(ctx, `
		update digest_sends set status = 'sent', sent_at = $2, email = null, delivering_until = null, updated_at = $2
		where id = $1 and status = 'sending'`, id, now.UTC())

	return err
}

// DigestDeliveryFailed counts a failed delivery of a sending digest, keeps
// the error (the provider's, without addresses) and frees the lease.
func (s *Store) DigestDeliveryFailed(ctx context.Context, id int64, message string) error {
	_, err := s.exec(ctx, `
		update digest_sends set attempts = attempts + 1, error = $2, delivering_until = null, updated_at = $3
		where id = $1 and status = 'sending'`, id, message, s.now(ctx))

	return err
}

// FailDigest records a queued or sending digest as failed for reason, drops
// its stored email and the impressions it recorded: the person never got
// those stories, so the next digest may bring them. false when the row was
// neither.
func (s *Store) FailDigest(ctx context.Context, id int64, reason string) (bool, error) {
	var userID int64
	err := s.db(ctx).QueryRowContext(ctx, `
		update digest_sends set status = 'failed', reason = $2, email = null, delivering_until = null, covers_until = null,
			updated_at = $3
		where id = $1 and status in ('queued', 'sending')
		returning user_id`, id, reason, s.now(ctx)).Scan(&userID)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = s.exec(ctx, `
		delete from events where user_id = $1 and kind = 'impression' and meta ->> 'from' = 'digest' and meta ->> 'digest' = $2`,
		userID, fmt.Sprint(id))

	return err == nil, err
}

// DigestCoveredUntil is where the person's next digest starts: how far the
// stories of their latest sent (or sending) digest, or one skipped with
// nothing new, reached; nil before the first.
func (s *Store) DigestCoveredUntil(ctx context.Context, userID int64) (*time.Time, error) {
	var at sql.NullTime
	err := s.db(ctx).QueryRowContext(ctx, `
		select max(covers_until) from digest_sends
		where user_id = $1 and (status in ('sent', 'sending') or (status = 'skipped' and reason = 'nothing_new'))`, userID).Scan(&at)

	return nullTime(at), err
}

// LeftOutOfDigest are the clusters the person opened or saved, or got in an
// earlier digest, since since: a digest leaves them out.
func (s *Store) LeftOutOfDigest(ctx context.Context, userID int64, since time.Time) (map[int64]bool, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select distinct coalesce(i.cluster_id, i.id)
		from (
			select item_id from events
			where user_id = $1 and at >= $2
				and (kind = 'open' or (kind = 'impression' and meta ->> 'from' = 'digest'))
			union
			select item_id from saves where user_id = $1
		) seen
		join items i on i.id = seen.item_id`, userID, since.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	left := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		left[id] = true
	}

	return left, rows.Err()
}

// NewInbox are the recommendations that reached my inbox since since and
// that I haven't opened, newest first, up to limit, and how many there are
// in all. People hidden by a block are left out.
func (s *Store) NewInbox(ctx context.Context, me int64, since time.Time, limit int) ([]RecommendationRow, int, error) {
	rows, err := s.recommendations(ctx, me, 2, `
		select `+recommendationColumns+`, `+factColumns+`, rr.created_at, rr.read_at is null
		from recommendation_recipients rr
		join recommendations r on r.id = rr.recommendation_id
		join users u on u.id = r.from_user_id
		where rr.user_id = $1 and rr.created_at > $2 and rr.read_at is null and not `+eitherBlocked("$1", "r.from_user_id")+`
		order by rr.created_at desc, rr.recommendation_id desc limit $3`, me, since.UTC(), limit)
	if err != nil {
		return nil, 0, err
	}
	var total int
	err = s.db(ctx).QueryRowContext(ctx, `
		select count(*) from recommendation_recipients rr join recommendations r on r.id = rr.recommendation_id
		where rr.user_id = $1 and rr.created_at > $2 and rr.read_at is null and not `+eitherBlocked("$1", "r.from_user_id"),
		me, since.UTC()).Scan(&total)

	return rows, total, err
}

// DigestAddress is the verified address a person's digest goes to, with
// their handle; ok is false without a verified address.
func (s *Store) DigestAddress(ctx context.Context, userID int64) (email, handle string, ok bool, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `select email, handle::text from users where id = $1 and email_verified_at is not null`, userID).
		Scan(&email, &handle)
	if isNoRows(err) {
		return "", "", false, nil
	}

	return email, handle, err == nil, err
}

// DigestLinkOpen records a hit on a story link of one digest (link: the
// expiry the digest's links share) and, unless the hit is part of a burst,
// the open (meta.from = digest). A burst is burst or more hits on that
// digest's links within window: a mail scanner following every link, not a
// reader. It takes back the opens the burst recorded so far and records
// none. Nothing is recorded for a person who no longer exists. Call it in
// a transaction that holds Lock("digest-link", userID).
func (s *Store) DigestLinkOpen(ctx context.Context, userID, itemID, link int64, now time.Time, window time.Duration, burst int) (bool, error) {
	var exists bool
	if err := s.db(ctx).QueryRowContext(ctx, `select exists (select from users where id = $1)`, userID).Scan(&exists); err != nil || !exists {
		return false, err
	}
	var hits int
	err := s.db(ctx).QueryRowContext(ctx, `
		with hit as (insert into digest_link_hits (user_id, link, at) values ($1, $2, $3))
		select count(*) + 1 from digest_link_hits where user_id = $1 and link = $2 and at > $4`,
		userID, link, now.UTC(), now.Add(-window).UTC()).Scan(&hits)
	if err != nil {
		return false, err
	}
	if hits >= burst {
		_, err := s.exec(ctx, `
			delete from events where user_id = $1 and kind = 'open' and at > $3
				and meta ->> 'from' = 'digest' and meta ->> 'link' = $2`,
			userID, fmt.Sprint(link), now.Add(-window).UTC())
		return false, err
	}

	return true, s.RecordEvents(ctx, []Event{{
		UserID: userID, ItemID: itemID, Kind: EventOpen, At: now, Meta: map[string]any{"from": "digest", "link": fmt.Sprint(link)},
	}})
}

// PruneDigestLinkHits deletes the story links' hits from before before.
func (s *Store) PruneDigestLinkHits(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from digest_link_hits where at < $1`, before.UTC())
}

// PruneDigestSends deletes the records of digests made before before.
func (s *Store) PruneDigestSends(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from digest_sends where created_at < $1`, before.UTC())
}

// DigestSuppressed turns the person's digest off for reason (a hard
// bounce, a complaint) and says so in their Settings. A digest the person
// had turned off stays theirs, so trying the address again doesn't turn
// it on; a complaint stays the reason when a bounce follows it.
func (s *Store) DigestSuppressed(ctx context.Context, userID int64, reason string) error {
	if reason == "" {
		return fmt.Errorf("store: a digest suppression needs a reason")
	}
	now := s.now(ctx)
	_, err := s.exec(ctx, `
		update digest_settings set enabled = false, next_digest_at = null, next_digest_day = null,
			suppressed_reason = case when suppressed_reason = 'complaint' then 'complaint' else $2 end,
			suppressed_at = $3, updated_at = $3
		where user_id = $1 and (enabled or suppressed_reason is not null)`, userID, reason, now.UTC())

	return err
}

// ArticleURL is the address of the item's article, for a link the app
// signed; ok is false without an item or a web address.
func (s *Store) ArticleURL(ctx context.Context, id int64) (string, bool, error) {
	var raw string
	err := s.db(ctx).QueryRowContext(ctx, `select coalesce(canonical_url, url) from items where id = $1`, id).Scan(&raw)
	if isNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false, nil
	}

	return u.String(), true, nil
}
