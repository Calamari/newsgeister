package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Expanders turn a digest's entries (a newsletter issue that only links to
// articles) into one item per linked article (ADR 0012,
// docs/how-to/expanders.md).
//
//   - expanders: a script per URL pattern, optionally limited to sources;
//     its health follows its runs as a source's follows its fetches.
//   - expander_versions: every saved script; tried_at is set by a dry run,
//     which a version needs before it can be switched on.
//   - item_expansions: each run on a digest item, with what it dropped.
//   - expander_drafts: the assistant's requests to write or adapt a script.
//   - items: parent_item_id, digest_section and digest_position link an
//     article to the digest it came from; the digest itself ends in the
//     state expanded.
//   - sources.is_digest: entries of the source must be expanded; one that no
//     expander matches fails instead of becoming one long article.
func addExpanders(ctx context.Context) error {
	for _, statement := range []string{
		`create table expanders (
			id bigserial primary key,
			name text not null,
			url_pattern text not null,
			source_ids bigint[] not null default '{}',
			input text not null default 'page' check (input in ('page', 'entry')),
			allow_same_site boolean not null default false,
			active_version_id bigint,
			health text not null default 'ok' check (health in ('ok', 'failing', 'empty')),
			consecutive_failures integer not null default 0,
			last_error text,
			last_run_at timestamp(0) without time zone,
			created_by bigint references users (id) on delete set null,
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null
		)`,
		`create table expander_versions (
			id bigserial primary key,
			expander_id bigint not null references expanders (id) on delete cascade,
			script text not null,
			note text,
			origin text not null default 'admin' check (origin in ('admin', 'assistant')),
			keeps_fewer boolean not null default false,
			tried_at timestamp(0) without time zone,
			created_by bigint references users (id) on delete set null,
			created_at timestamp(0) without time zone not null
		)`,
		`create index expander_versions_expander_index on expander_versions (expander_id, id desc)`,
		`create index expanders_created_by_index on expanders (created_by) where created_by is not null`,
		`create index expander_versions_created_by_index on expander_versions (created_by) where created_by is not null`,
		`alter table expanders add constraint expanders_active_version_foreign
			foreign key (active_version_id) references expander_versions (id) on delete set null`,
		`create table item_expansions (
			id bigserial primary key,
			item_id bigint not null references items (id) on delete cascade,
			expander_id bigint references expanders (id) on delete set null,
			expander_version_id bigint references expander_versions (id) on delete set null,
			outcome text not null check (outcome in ('expanded', 'failed', 'empty')),
			kept integer not null default 0,
			new_items integer not null default 0,
			dropped jsonb not null default '[]',
			error text,
			steps bigint not null default 0,
			duration_ms integer not null default 0,
			ran_at timestamp(0) without time zone not null
		)`,
		`create index item_expansions_item_index on item_expansions (item_id, id desc)`,
		`create index item_expansions_expander_index on item_expansions (expander_id, id desc)`,
		`create table expander_drafts (
			id bigserial primary key,
			expander_id bigint not null references expanders (id) on delete cascade,
			kind text not null check (kind in ('write', 'adapt')),
			instruction text not null default '',
			item_ids bigint[] not null default '{}',
			base_version_id bigint references expander_versions (id) on delete set null,
			status text not null default 'pending' check (status in ('pending', 'done', 'failed')),
			version_id bigint references expander_versions (id) on delete set null,
			rounds integer not null default 0,
			error text,
			requested_by bigint references users (id) on delete set null,
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null
		)`,
		`create index expander_drafts_expander_index on expander_drafts (expander_id, id desc)`,
		`create unique index expander_drafts_pending_index on expander_drafts (expander_id) where status = 'pending'`,
		`create index expander_drafts_requested_index on expander_drafts (requested_by, created_at)`,
		`alter table items add column parent_item_id bigint references items (id) on delete set null`,
		`alter table items add column digest_section text`,
		`alter table items add column digest_position integer`,
		`create index items_parent_index on items (parent_item_id) where parent_item_id is not null`,
		`alter table items drop constraint items_state_check`,
		`alter table items add constraint items_state_check check (state in
			('discovered', 'fetched', 'extracted', 'enriched', 'ready', 'failed', 'duplicate', 'skipped', 'expanded'))`,
		`alter table sources add column is_digest boolean not null default false`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
