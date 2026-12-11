package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 4 review.
//
// ai_calls records prompt cache reads and writes, which are priced apart.
// agent_messages marks the person's messages that went to the language
// model (to_model): only those count toward the daily cap, not quick
// answers (role choice) or notes.
func addAgentReviewFixes(ctx context.Context) error {
	for _, statement := range []string{
		`alter table ai_calls
			add column cache_read_tokens integer,
			add column cache_write_tokens integer`,
		`alter table agent_messages
			add column to_model boolean not null default false,
			drop constraint agent_messages_role_check,
			add constraint agent_messages_role_check check (role in ('person', 'choice', 'agent', 'quick', 'notice'))`,
		`update agent_messages set role = 'choice'
			where role = 'person' and body in ('Too much hype', 'Looks machine-written', 'Not my topic', 'The score seems wrong', 'Bad source')`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
