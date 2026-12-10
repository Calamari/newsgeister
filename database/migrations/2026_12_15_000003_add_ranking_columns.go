package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Phase 3 (stream): the stream reads every candidate's signals and compares
// it with the person's taste, exactly (no index), at read time; with 50,000
// candidates each column counts.
//   - taste_embedding: a full embedding is 4 KB and lives in TOAST; reading
//     50,000 took 600 ms. The first 256 dimensions of our embeddings,
//     normalised, are a 256-dimension embedding of their own (the embedding
//     model is trained so); as halfvec they are 512 bytes kept in the row.
//   - facts and ai_confidence: computed once instead of per read (the
//     confidences hold one entry per rubric question).
//   - statistics on the publication time: the window's selectivity was
//     guessed at a third, which misled the planner's joins.
func addRankingColumns(ctx context.Context) error {
	for _, statement := range []string{
		`alter table item_enrichments
			add column taste_embedding halfvec(256) generated always as (case when vector_dims(embedding) >= 256
				then l2_normalize(subvector(embedding, 1, 256))::halfvec(256) end) stored,
			add column facts smallint generated always as (round((facts_density + facts_sourcing) / 2.0)) stored,
			add column ai_confidence float8 generated always as ((confidences ->> 'ai_likelihood')::float8) stored`,
		`create statistics items_published_stats on (coalesce(published_at, created_at)) from items`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
