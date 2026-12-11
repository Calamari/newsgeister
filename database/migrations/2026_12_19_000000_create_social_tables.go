package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 5 (social, architecture §8 and §9):
//
//   - connections: directed edges; friends are two accepted edges of kind
//     friend. A request waits as pending on the sender's edge; a declined
//     one, and one from a person the recipient blocked, stays on the
//     sender's edge as declined, so the sender only ever sees "requested".
//     A block is the blocker's edge with status blocked. kind leaves room
//     for a one-way follow later.
//   - recommendations and their recipients: an account (user_id) or, until
//     the invited person signs up, an invite (invite_id). created_at of a
//     recipient row is when it reached that inbox.
//   - comments on recommendations; hidden_at and note_hidden_at mark text an
//     admin removed after a report.
//   - invites: the token only as a SHA-256 hash, the address only as a keyed
//     HMAC (email_hmac, empty for copied links); invite_sends keeps, per
//     sender and address HMAC, that an invite email went out, for the limits
//     (once per sender and address ever, three per address in 30 days).
//   - email_suppressions: opted-out address HMACs. The opt-out link carries
//     the HMAC with a signature of its own, so no token is stored.
//   - users.email_hmac: the HMAC of the account's address, to match invites
//     and recommendations by email to verified accounts.
//   - reports of notes and comments.
//   - events.kind gets recommend, for the sender's own stats.
func createSocialTables(ctx context.Context) error {
	for _, statement := range []string{
		`alter table users add column email_hmac bytea`,
		`create index users_email_hmac_index on users (email_hmac) where email_hmac is not null`,
		`create index users_email_unhashed_index on users (id) where email_hmac is null`,
		`create index users_handle_pattern_index on users ((handle::text) text_pattern_ops)`,

		`create table connections (
			from_user_id bigint not null references users (id) on delete cascade,
			to_user_id bigint not null references users (id) on delete cascade,
			kind text not null default 'friend' check (kind in ('friend', 'follow')),
			status text not null check (status in ('pending', 'accepted', 'declined', 'blocked')),
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null,
			accepted_at timestamp(0) without time zone,
			via_email boolean not null default false,
			primary key (from_user_id, to_user_id, kind),
			check (from_user_id <> to_user_id)
		)`,
		`create index connections_to_status_index on connections (to_user_id, status, created_at)`,
		`create index connections_from_status_index on connections (from_user_id, status, created_at)`,

		`create table recommendations (
			id bigserial primary key,
			from_user_id bigint not null references users (id) on delete cascade,
			item_id bigint not null references items (id) on delete cascade,
			note text,
			note_hidden_at timestamp(0) without time zone,
			public boolean not null,
			created_at timestamp(6) without time zone not null
		)`,
		`create index recommendations_from_created_index on recommendations (from_user_id, created_at desc, id desc)`,
		`create index recommendations_public_index on recommendations (from_user_id, created_at desc, id desc) where public`,
		`create index recommendations_item_index on recommendations (item_id)`,

		`create table invites (
			id bigserial primary key,
			token_hash bytea not null unique,
			inviter_id bigint not null references users (id) on delete cascade,
			email_hmac bytea,
			recommendation_id bigint references recommendations (id) on delete set null,
			expires_at timestamp(0) without time zone not null,
			accepted_by bigint references users (id) on delete set null,
			accepted_at timestamp(0) without time zone,
			created_at timestamp(0) without time zone not null
		)`,
		`create index invites_email_hmac_index on invites (email_hmac) where email_hmac is not null and accepted_at is null`,
		`create index invites_inviter_index on invites (inviter_id, created_at)`,
		`create index invites_expires_index on invites (expires_at)`,

		`create table recommendation_recipients (
			recommendation_id bigint not null references recommendations (id) on delete cascade,
			user_id bigint references users (id) on delete cascade,
			invite_id bigint references invites (id) on delete cascade,
			created_at timestamp(6) without time zone not null,
			read_at timestamp(0) without time zone,
			check ((user_id is null) <> (invite_id is null))
		)`,
		`create unique index recommendation_recipients_user_unique on recommendation_recipients (recommendation_id, user_id)
			where user_id is not null`,
		`create index recommendation_recipients_inbox_index on recommendation_recipients (user_id, created_at desc, recommendation_id desc)
			where user_id is not null`,
		`create index recommendation_recipients_unread_index on recommendation_recipients (user_id)
			where user_id is not null and read_at is null`,
		`create index recommendation_recipients_invite_index on recommendation_recipients (invite_id) where invite_id is not null`,

		`create table comments (
			id bigserial primary key,
			recommendation_id bigint not null references recommendations (id) on delete cascade,
			user_id bigint not null references users (id) on delete cascade,
			body text not null,
			hidden_at timestamp(0) without time zone,
			created_at timestamp(6) without time zone not null
		)`,
		`create index comments_recommendation_index on comments (recommendation_id, created_at, id)`,

		`create table invite_sends (
			inviter_id bigint not null references users (id) on delete cascade,
			email_hmac bytea not null,
			created_at timestamp(0) without time zone not null,
			primary key (inviter_id, email_hmac)
		)`,
		`create index invite_sends_email_index on invite_sends (email_hmac, created_at)`,

		`create table email_suppressions (
			email_hmac bytea primary key,
			created_at timestamp(0) without time zone not null
		)`,

		`create table reports (
			id bigserial primary key,
			reporter_id bigint references users (id) on delete set null,
			recommendation_id bigint not null references recommendations (id) on delete cascade,
			comment_id bigint references comments (id) on delete cascade,
			reason text not null,
			status text not null default 'open' check (status in ('open', 'hidden', 'dismissed')),
			handled_by bigint references users (id) on delete set null,
			handled_at timestamp(0) without time zone,
			created_at timestamp(0) without time zone not null
		)`,
		`create index reports_status_index on reports (status, created_at)`,

		`alter table events drop constraint events_kind_check`,
		`alter table events add constraint events_kind_check
			check (kind in ('impression', 'open', 'vote', 'save', 'unsave', 'recommend'))`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
