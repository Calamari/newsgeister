package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 3 review: only an LLM scorer's AI value may hide a story, and only
// an LLM scorer's labels (or very sure ones) are shown, so the stream needs
// to know which kind of scorer wrote the signals. LLM scorers are the ones
// named llm-* (internal/ai/defaults.json). ai_confidence no longer fails on
// a confidence that isn't a number.
func addLLMScored(ctx context.Context) error {
	for _, statement := range []string{
		`alter table item_enrichments
			add column llm_scored boolean generated always as (coalesce(scorer like 'llm-%', false)) stored,
			drop column ai_confidence`,
		`alter table item_enrichments
			add column ai_confidence float8 generated always as (case when jsonb_typeof(confidences -> 'ai_likelihood') = 'number'
				then (confidences ->> 'ai_likelihood')::float8 end) stored`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
