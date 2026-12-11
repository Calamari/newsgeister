package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Fixes after the phase 5 review:
//
//   - connections.via_email becomes hidden_from_sender: a request the sender
//     can't see, either because an email invite made it or because the
//     sender took back a request that had been declined (which stays
//     declined, so asking again doesn't reach the other person).
//   - limit_uses: one row per use of a daily limit (email invites, friend
//     requests, recommendations, comments), counted over the last 24 hours
//     under a per-person lock. Its own ledger, because the rows it limits
//     can be deleted (a comment, a request taken back) and deleting must not
//     give the use back.
//   - reports keep what was reported (target, snapshot, author_id) and
//     survive the deletion of the comment or recommendation.
//   - indexes for the foreign keys that cascade or set null.
func addSocialReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table connections rename column via_email to hidden_from_sender`,

		`create table limit_uses (
			user_id bigint not null references users (id) on delete cascade,
			kind text not null,
			created_at timestamp(6) without time zone not null
		)`,
		`create index limit_uses_user_kind_index on limit_uses (user_id, kind, created_at)`,
		`create index limit_uses_created_index on limit_uses (created_at)`,

		`alter table reports alter column recommendation_id drop not null`,
		`alter table reports drop constraint reports_recommendation_id_fkey`,
		`alter table reports add constraint reports_recommendation_id_fkey
			foreign key (recommendation_id) references recommendations (id) on delete set null`,
		`alter table reports drop constraint reports_comment_id_fkey`,
		`alter table reports add constraint reports_comment_id_fkey
			foreign key (comment_id) references comments (id) on delete set null`,
		`alter table reports add column target text not null default 'note' check (target in ('note', 'comment'))`,
		`update reports set target = 'comment' where comment_id is not null`,
		`alter table reports alter column target drop default`,
		`alter table reports add column snapshot text not null default ''`,
		`alter table reports add column author_id bigint references users (id) on delete set null`,
		`update reports rp set snapshot = c.body, author_id = c.user_id from comments c where c.id = rp.comment_id`,
		`update reports rp set snapshot = coalesce(r.note, ''), author_id = r.from_user_id
			from recommendations r where r.id = rp.recommendation_id and rp.target = 'note'`,

		`create index comments_user_index on comments (user_id)`,
		`create index invites_accepted_by_index on invites (accepted_by) where accepted_by is not null`,
		`create index invites_recommendation_index on invites (recommendation_id) where recommendation_id is not null`,
		`create index reports_recommendation_index on reports (recommendation_id)`,
		`create index reports_comment_index on reports (comment_id) where comment_id is not null`,
		`create index reports_reporter_index on reports (reporter_id) where reporter_id is not null`,
		`create index reports_handled_by_index on reports (handled_by) where handled_by is not null`,
		`create index reports_author_index on reports (author_id) where author_id is not null`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
