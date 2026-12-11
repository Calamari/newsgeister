package store

import (
	"context"
	"time"
)

// Invite is an invite by email or a copied link. The token is kept only as
// a hash and the address only as an HMAC (empty for a copied link).
type Invite struct {
	ID               int64
	InviterID        int64
	EmailHMAC        []byte
	RecommendationID *int64
	ExpiresAt        time.Time
	AcceptedBy       *int64
	CreatedAt        time.Time
}

const inviteColumns = `id, inviter_id, email_hmac, recommendation_id, expires_at, accepted_by, created_at`

func scanInvite(row rowScanner) (Invite, error) {
	var i Invite
	err := row.Scan(&i.ID, &i.InviterID, &i.EmailHMAC, &i.RecommendationID, &i.ExpiresAt, &i.AcceptedBy, &i.CreatedAt)
	i.ExpiresAt, i.CreatedAt = i.ExpiresAt.UTC(), i.CreatedAt.UTC()

	return i, err
}

// CreateInvite stores an invite and returns its id.
func (s *Store) CreateInvite(ctx context.Context, tokenHash []byte, inviterID int64, emailHMAC []byte, recommendationID *int64, expiresAt time.Time) (int64, error) {
	var id int64
	var email any
	if len(emailHMAC) > 0 {
		email = emailHMAC
	}
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into invites (token_hash, inviter_id, email_hmac, recommendation_id, expires_at, created_at)
		values ($1, $2, $3, $4, $5, $6) returning id`,
		tokenHash, inviterID, email, recommendationID, expiresAt, s.now(ctx)).Scan(&id)

	return id, err
}

// OpenInvite returns the invite with the token hash that is neither used nor
// expired.
func (s *Store) OpenInvite(ctx context.Context, tokenHash []byte) (Invite, bool, error) {
	i, err := scanInvite(s.db(ctx).QueryRowContext(ctx, `
		select `+inviteColumns+` from invites where token_hash = $1 and accepted_at is null and expires_at > $2`,
		tokenHash, s.now(ctx)))
	if isNoRows(err) {
		return i, false, nil
	}

	return i, err == nil, err
}

// OpenInvitesForEmail are the unused, unexpired invites sent to the address
// with this HMAC.
func (s *Store) OpenInvitesForEmail(ctx context.Context, emailHMAC []byte) ([]Invite, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select `+inviteColumns+` from invites
		where email_hmac = $1 and accepted_at is null and expires_at > $2 order by created_at, id`, emailHMAC, s.now(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var invites []Invite
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		invites = append(invites, i)
	}

	return invites, rows.Err()
}

// AcceptInvite marks the invite used by the person and moves its place among
// a recommendation's recipients to them. It reports false when someone used
// it first or it expired: the update is the claim, so of two people using
// one invite at once only one gets true.
func (s *Store) AcceptInvite(ctx context.Context, inviteID, userID int64) (bool, error) {
	now := s.now(ctx)
	n, err := s.exec(ctx, `
		update invites set accepted_by = $2, accepted_at = $3
		where id = $1 and accepted_at is null and expires_at > $3`, inviteID, userID, now)
	if err != nil || n == 0 {
		return false, err
	}
	// A recommendation already in their inbox (sent to them in the app too)
	// keeps that row; the invite's goes.
	if _, err := s.exec(ctx, `
		delete from recommendation_recipients rr where rr.invite_id = $1 and exists (
			select from recommendation_recipients mine where mine.recommendation_id = rr.recommendation_id and mine.user_id = $2)`,
		inviteID, userID); err != nil {
		return false, err
	}
	_, err = s.exec(ctx, `
		update recommendation_recipients set user_id = $2, invite_id = null, created_at = $3 where invite_id = $1`,
		inviteID, userID, now)

	return err == nil, err
}

// OpenInviteLinks are the person's copied links that are neither used nor
// expired, newest first.
func (s *Store) OpenInviteLinks(ctx context.Context, inviterID int64) ([]Invite, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select `+inviteColumns+` from invites
		where inviter_id = $1 and email_hmac is null and accepted_at is null and expires_at > $2
		order by created_at desc, id desc`, inviterID, s.now(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	invites := []Invite{}
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		invites = append(invites, i)
	}

	return invites, rows.Err()
}

// RevokeInviteLink deletes one of the person's unused copied links.
func (s *Store) RevokeInviteLink(ctx context.Context, inviterID, id int64) (bool, error) {
	n, err := s.exec(ctx, `
		delete from invites where id = $1 and inviter_id = $2 and email_hmac is null and accepted_at is null`, id, inviterID)

	return n > 0, err
}

// MayInviteEmail reports whether one more invite email to the address may go
// out from this sender: never to the same address twice from one sender,
// and at most perAddress from anyone since.
func (s *Store) MayInviteEmail(ctx context.Context, inviterID int64, emailHMAC []byte, since time.Time, perAddress int) (bool, error) {
	var ok bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select not exists (select from invite_sends where inviter_id = $1 and email_hmac = $2)
			and (select count(*) from invite_sends where email_hmac = $2 and created_at >= $3) < $4`,
		inviterID, emailHMAC, since, perAddress).Scan(&ok)

	return ok, err
}

// RecordInviteEmail notes that an invite email went to the address from this
// sender.
func (s *Store) RecordInviteEmail(ctx context.Context, inviterID int64, emailHMAC []byte) error {
	_, err := s.exec(ctx, `
		insert into invite_sends (inviter_id, email_hmac, created_at) values ($1, $2, $3) on conflict do nothing`,
		inviterID, emailHMAC, s.now(ctx))

	return err
}

// Suppressed reports whether the address opted out of our email.
func (s *Store) Suppressed(ctx context.Context, emailHMAC []byte) (bool, error) {
	var ok bool
	err := s.db(ctx).QueryRowContext(ctx, `select exists (select from email_suppressions where email_hmac = $1)`, emailHMAC).Scan(&ok)

	return ok, err
}

// Suppress puts the address on the opt-out list.
func (s *Store) Suppress(ctx context.Context, emailHMAC []byte) error {
	_, err := s.exec(ctx, `
		insert into email_suppressions (email_hmac, created_at) values ($1, $2) on conflict do nothing`, emailHMAC, s.now(ctx))

	return err
}

// VerifiedUserByEmailHMAC returns the account whose verified address has
// this HMAC.
func (s *Store) VerifiedUserByEmailHMAC(ctx context.Context, emailHMAC []byte) (int64, bool, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		select id from users where email_hmac = $1 and email_verified_at is not null`, emailHMAC).Scan(&id)
	if isNoRows(err) {
		return 0, false, nil
	}

	return id, err == nil, err
}

// SetEmailHMAC stores the HMAC of the person's address.
func (s *Store) SetEmailHMAC(ctx context.Context, userID int64, emailHMAC []byte) error {
	_, err := s.exec(ctx, `update users set email_hmac = $2 where id = $1`, userID, emailHMAC)

	return err
}

// UsersWithoutEmailHMAC are up to limit accounts whose address has no HMAC
// yet (made before phase 5), with their addresses.
func (s *Store) UsersWithoutEmailHMAC(ctx context.Context, limit int) (map[int64]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id, email from users where email_hmac is null order by id limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := map[int64]string{}
	for rows.Next() {
		var id int64
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			return nil, err
		}
		users[id] = email
	}

	return users, rows.Err()
}

// PruneInvites deletes the invites that expired before now; their places
// among recommendation recipients go with them.
func (s *Store) PruneInvites(ctx context.Context, now time.Time) (int64, error) {
	return s.exec(ctx, `delete from invites where expires_at <= $1`, now)
}
