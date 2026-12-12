package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// RecordMailDelivery notes a provider's webhook call by its ID and reports
// whether it is new: false for a retry or a replay of one already taken.
func (s *Store) RecordMailDelivery(ctx context.Context, provider, id string) (bool, error) {
	n, err := s.exec(ctx, `
		insert into mail_webhook_deliveries (provider, delivery_id, received_at) values ($1, $2, $3)
		on conflict do nothing`, provider, id, s.now(ctx).UTC())

	return n == 1, err
}

// PruneMailDeliveries forgets the webhook calls taken before before.
func (s *Store) PruneMailDeliveries(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from mail_webhook_deliveries where received_at < $1`, before.UTC())
}

// RecordBounce notes a hard bounce or a complaint ("bounce", "complaint")
// for the address with this keyed hash. A bounce outranks a complaint: an
// address that bounced stays bounced.
func (s *Store) RecordBounce(ctx context.Context, emailHMAC []byte, kind, provider string) error {
	if kind != "bounce" && kind != "complaint" {
		return fmt.Errorf("store: unknown bounce kind %q", kind)
	}
	now := s.now(ctx).UTC()
	_, err := s.exec(ctx, `
		insert into email_bounces (email_hmac, kind, provider, first_at, last_at) values ($1, $2, $3, $4, $4)
		on conflict (email_hmac) do update set
			kind = case when email_bounces.kind = 'bounce' then 'bounce' else excluded.kind end,
			provider = excluded.provider, last_at = excluded.last_at, events = email_bounces.events + 1`,
		emailHMAC, kind, provider, now)

	return err
}

// BounceKind is "bounce" or "complaint" for an address a provider reported,
// empty for any other.
func (s *Store) BounceKind(ctx context.Context, emailHMAC []byte) (string, error) {
	var kind string
	err := s.db(ctx).QueryRowContext(ctx, `select kind from email_bounces where email_hmac = $1`, emailHMAC).Scan(&kind)
	if isNoRows(err) {
		return "", nil
	}

	return kind, err
}

// ClearBounce forgets a hard bounce of the address (the person says it
// works again). A complaint stays.
func (s *Store) ClearBounce(ctx context.Context, emailHMAC []byte) (bool, error) {
	n, err := s.exec(ctx, `delete from email_bounces where email_hmac = $1 and kind = 'bounce'`, emailHMAC)

	return n > 0, err
}

// UsersByEmailHMAC lists the accounts whose address has this keyed hash.
func (s *Store) UsersByEmailHMAC(ctx context.Context, emailHMAC []byte) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id from users where email_hmac = $1 order by id`, emailHMAC)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// MailCounts are emails handed to a provider, and the bounces and
// complaints reported, over some days.
type MailCounts struct {
	Sent       int64
	Bounced    int64
	Complained int64
}

// CountMail adds to the counts of the UTC day of now.
func (s *Store) CountMail(ctx context.Context, add MailCounts) error {
	_, err := s.exec(ctx, `
		insert into mail_stats_daily (day, sent, bounced, complained) values ($1, $2, $3, $4)
		on conflict (day) do update set sent = mail_stats_daily.sent + excluded.sent,
			bounced = mail_stats_daily.bounced + excluded.bounced,
			complained = mail_stats_daily.complained + excluded.complained`,
		s.now(ctx).UTC().Format(time.DateOnly), add.Sent, add.Bounced, add.Complained)

	return err
}

// MailCountsSince sums the days from since's UTC day on.
func (s *Store) MailCountsSince(ctx context.Context, since time.Time) (MailCounts, error) {
	var c MailCounts
	var sent, bounced, complained sql.NullInt64
	err := s.db(ctx).QueryRowContext(ctx, `
		select sum(sent), sum(bounced), sum(complained) from mail_stats_daily where day >= $1`,
		since.UTC().Format(time.DateOnly)).Scan(&sent, &bounced, &complained)
	c.Sent, c.Bounced, c.Complained = sent.Int64, bounced.Int64, complained.Int64

	return c, err
}
