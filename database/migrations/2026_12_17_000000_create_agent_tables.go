package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 4 (Agent, rules and stats).
//
// Labels become global and growable: rules add labels, which an LLM
// labeller of their own (the labels task) classifies, apart from the
// signals rubric. The rubric keeps asking the fifteen labels it was built
// with (rubric), so a new label doesn't change rubric_version. created_by
// is kept for limits and admin review only; nobody else sees it.
//
// item_labels keeps every labeller's answer; item_enrichments.trusted_labels
// and labels_checked are the language model labeller's, the only labels
// tiles show and rules match (null: not labelled by it yet).
//
// Rules, agent conversations and eval flags are private to their person.
// stats_daily holds one row per person, day and source; the stats rollup
// fills it up to the day before today (stats_rollups.rolled_until).
func createAgentTables(ctx context.Context) error {
	for _, statement := range []string{
		`alter table labels
			drop column created_by_rule_id,
			add column rubric boolean not null default false,
			add column active boolean not null default true,
			add column created_by bigint references users (id) on delete set null,
			add column merged_into bigint references labels (id) on delete set null,
			add column backfill_total integer not null default 0,
			add column backfill_done integer not null default 0,
			add column backfill_started_at timestamp(0) without time zone,
			add column updated_at timestamp(0) without time zone`,
		`update labels set rubric = true`,
		`create index labels_created_by_index on labels (created_by, created_at)`,
		`create table label_requests (
			label_id bigint not null references labels (id) on delete cascade,
			user_id bigint not null references users (id) on delete cascade,
			created_at timestamp(0) without time zone not null,
			primary key (label_id, user_id)
		)`,

		`create table item_labels (
			item_id bigint not null references items (id) on delete cascade,
			labeller text not null,
			model text,
			labels text[] not null default '{}',
			checked text[] not null default '{}',
			probabilities jsonb,
			error text,
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null,
			primary key (item_id, labeller)
		)`,
		`alter table item_enrichments
			add column trusted_labels text[],
			add column labels_checked text[]`,

		`create table rules (
			id bigserial primary key,
			user_id bigint not null references users (id) on delete cascade,
			name text not null,
			dsl jsonb not null,
			enabled boolean not null default true,
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null
		)`,
		`create index rules_user_id_index on rules (user_id, id)`,

		`create table agent_conversations (
			id bigserial primary key,
			user_id bigint not null references users (id) on delete cascade,
			item_id bigint references items (id) on delete set null,
			state text not null default 'idle' check (state in ('idle', 'pending', 'failed')),
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null
		)`,
		`create index agent_conversations_user_index on agent_conversations (user_id, updated_at)`,
		`create index agent_conversations_updated_index on agent_conversations (updated_at)`,
		`create table agent_messages (
			id bigserial primary key,
			conversation_id bigint not null references agent_conversations (id) on delete cascade,
			role text not null check (role in ('person', 'agent', 'quick', 'notice')),
			body text not null default '',
			proposals jsonb not null default '[]',
			created_at timestamp(0) without time zone not null
		)`,
		`create index agent_messages_conversation_index on agent_messages (conversation_id, id)`,

		`create table eval_flags (
			id bigserial primary key,
			item_id bigint not null references items (id) on delete cascade,
			user_id bigint references users (id) on delete set null,
			note text,
			created_at timestamp(0) without time zone not null,
			handled_at timestamp(0) without time zone
		)`,
		`create index eval_flags_open_index on eval_flags (created_at) where handled_at is null`,

		`create table stats_daily (
			user_id bigint not null references users (id) on delete cascade,
			day date not null,
			source_id bigint not null references sources (id) on delete cascade,
			arrived integer not null,
			shown integer not null,
			opened integer not null,
			liked integer not null,
			disliked integer not null,
			arrived_scored integer not null,
			arrived_facts_n integer not null, arrived_facts_sum bigint not null,
			arrived_hype_n integer not null, arrived_hype_sum bigint not null,
			arrived_ai_n integer not null, arrived_ai_sum bigint not null,
			read_scored integer not null,
			read_facts_n integer not null, read_facts_sum bigint not null,
			read_hype_n integer not null, read_hype_sum bigint not null,
			read_ai_n integer not null, read_ai_sum bigint not null,
			primary key (user_id, day, source_id)
		)`,
		`create table stats_rollups (
			id integer primary key check (id = 1),
			rolled_until date,
			events_until timestamp(0) without time zone
		)`,
		`insert into stats_rollups (id) values (1)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
