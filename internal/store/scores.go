package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/pgvector/pgvector-go"

	"app/internal/ai"
	"app/internal/ai/enrich"
	"app/internal/ai/rubric"
	"app/internal/domain"
)

// LogCall writes a model call to ai_calls.
func (s *Store) LogCall(ctx context.Context, call ai.Call) error {
	_, err := s.exec(ctx, `
		insert into ai_calls (task, provider, model, input_tokens, output_tokens, cost, latency_ms, item_id, error, at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		call.Task, call.Provider, call.Model, call.InputTokens, call.OutputTokens, call.Cost,
		call.Latency.Milliseconds(), call.ItemID, text(call.Error), call.At)

	return err
}

func (s *Store) Labels(ctx context.Context) ([]rubric.Label, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select key, description from labels order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var labels []rubric.Label
	for rows.Next() {
		var l rubric.Label
		if err := rows.Scan(&l.Key, &l.Description); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}

	return labels, rows.Err()
}

func (s *Store) Article(ctx context.Context, id int64) (enrich.Article, error) {
	var (
		a                 enrich.Article
		title, lang, body sql.NullString
		state             string
		cluster           sql.NullInt64
	)
	err := s.db(ctx).QueryRowContext(ctx, `
		select i.id, i.source_id, i.title, c.text, i.language, i.state, i.cluster_id,
			coalesce(i.published_at, i.created_at)
		from items i left join item_contents c on c.item_id = i.id
		where i.id = $1`, id,
	).Scan(&a.ID, &a.SourceID, &title, &body, &lang, &state, &cluster, &a.At)
	if isNoRows(err) {
		return a, enrich.ErrNotFound
	}
	a.Title = title.String
	a.Text = body.String
	a.Language = lang.String
	a.State = domain.ItemState(state)
	a.ClusterID = nullInt(cluster)

	return a, err
}

func (s *Store) SetLanguage(ctx context.Context, id int64, language string) error {
	_, err := s.exec(ctx, `update items set language = $2 where id = $1`, id, language)

	return err
}

func (s *Store) HasScore(ctx context.Context, id int64, scorer, rubricVersion string) (bool, error) {
	var exists bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from item_scores where item_id = $1 and scorer = $2 and rubric_version = $3)`,
		id, scorer, rubricVersion).Scan(&exists)

	return exists, err
}

func (s *Store) SaveScore(ctx context.Context, id int64, score enrich.Score) error {
	confidences, err := json.Marshal(score.Confidences)
	if err != nil {
		return err
	}
	raw := score.Raw
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	_, err = s.exec(ctx, `
		insert into item_scores (item_id, scorer, model, rubric_version, facts_density, facts_sourcing, hype,
			ai_likelihood, ai_disclosed, type, labels, confidences, min_confidence, route, raw, latency_ms, created_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
		on conflict (item_id, scorer, rubric_version) do update set
			model = excluded.model, facts_density = excluded.facts_density, facts_sourcing = excluded.facts_sourcing,
			hype = excluded.hype, ai_likelihood = excluded.ai_likelihood, ai_disclosed = excluded.ai_disclosed,
			type = excluded.type, labels = excluded.labels, confidences = excluded.confidences,
			min_confidence = excluded.min_confidence, route = excluded.route, raw = excluded.raw,
			latency_ms = excluded.latency_ms, created_at = excluded.created_at`,
		id, score.Scorer, score.Model, score.RubricVersion, score.FactsDensity, score.FactsSourcing, score.Hype,
		score.AILikelihood, score.AIDisclosed, text(score.Type), labelsArg(score.Labels), confidences,
		score.MinConfidence, score.Route, raw, score.Latency.Milliseconds(), s.now(ctx))

	return err
}

func (s *Store) SaveSignals(ctx context.Context, id int64, score enrich.Score) error {
	confidences, err := json.Marshal(score.Confidences)
	if err != nil {
		return err
	}
	now := s.now(ctx)
	_, err = s.exec(ctx, `
		insert into item_enrichments (item_id, scorer, model, rubric_version, facts_density, facts_sourcing, hype,
			ai_likelihood, ai_disclosed, type, labels, confidences, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)
		on conflict (item_id) do update set
			scorer = excluded.scorer, model = excluded.model, rubric_version = excluded.rubric_version,
			facts_density = excluded.facts_density, facts_sourcing = excluded.facts_sourcing, hype = excluded.hype,
			ai_likelihood = excluded.ai_likelihood, ai_disclosed = excluded.ai_disclosed, type = excluded.type,
			labels = excluded.labels, confidences = excluded.confidences, updated_at = excluded.updated_at`,
		id, score.Scorer, score.Model, score.RubricVersion, score.FactsDensity, score.FactsSourcing, score.Hype,
		score.AILikelihood, score.AIDisclosed, text(score.Type), labelsArg(score.Labels), confidences, now)
	if err != nil {
		return err
	}

	_, err = s.exec(ctx, `update items set state = 'enriched', updated_at = $2 where id = $1 and state = 'extracted'`, id, now)

	return err
}

func (s *Store) HasEmbedding(ctx context.Context, id int64, model string) (bool, error) {
	var exists bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from item_enrichments where item_id = $1 and embedding_model = $2 and embedding is not null)`,
		id, model).Scan(&exists)

	return exists, err
}

func (s *Store) SaveEmbedding(ctx context.Context, id int64, model string, vector []float32) error {
	now := s.now(ctx)
	_, err := s.exec(ctx, `
		insert into item_enrichments (item_id, embedding, embedding_model, created_at, updated_at)
		values ($1, $2, $3, $4, $4)
		on conflict (item_id) do update set
			embedding = excluded.embedding, embedding_model = excluded.embedding_model, updated_at = excluded.updated_at`,
		id, pgvector.NewVector(vector), model, now)

	return err
}

// Neighbours uses the HNSW index: the window filter applies to the nearest
// candidates it returns, which is enough at a few thousand items a day.
func (s *Store) Neighbours(ctx context.Context, id int64, from, to time.Time, limit int) ([]enrich.Neighbour, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with target as (select embedding, embedding_model from item_enrichments where item_id = $1)
		select i.id, coalesce(i.cluster_id, i.id), i.source_id, 1 - (e.embedding <=> t.embedding)
		from target t
		join item_enrichments e on e.embedding_model = t.embedding_model
		join items i on i.id = e.item_id
		where e.item_id <> $1 and i.state in ('enriched', 'ready')
			and coalesce(i.published_at, i.created_at) between $2 and $3
		order by e.embedding <=> t.embedding
		limit $4`,
		id, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var neighbours []enrich.Neighbour
	for rows.Next() {
		var n enrich.Neighbour
		if err := rows.Scan(&n.ItemID, &n.ClusterID, &n.SourceID, &n.Similarity); err != nil {
			return nil, err
		}
		neighbours = append(neighbours, n)
	}

	return neighbours, rows.Err()
}

// JoinCluster moves the item into clusterID, with the items (copies, or
// other outlets) that had joined the item's own cluster.
func (s *Store) JoinCluster(ctx context.Context, id, clusterID int64) error {
	_, err := s.exec(ctx, `
		update items set cluster_id = $2, updated_at = $3
		where id = $1 or cluster_id = (select coalesce(cluster_id, id) from items where id = $1)`,
		id, clusterID, s.now(ctx))

	return err
}

// UpdateSourceAverages stores the mean signals of the source's last 20
// scored items in sources.avg_signals.
func (s *Store) UpdateSourceAverages(ctx context.Context, sourceID int64) error {
	_, err := s.exec(ctx, `
		update sources set avg_signals = (
			select jsonb_build_object(
				'items', count(*),
				'facts', round(avg((e.facts_density + e.facts_sourcing) / 2.0)),
				'facts_density', round(avg(e.facts_density)),
				'facts_sourcing', round(avg(e.facts_sourcing)),
				'hype', round(avg(e.hype)),
				'ai_likelihood', round(avg(e.ai_likelihood)))
			from (
				select e.* from item_enrichments e join items i on i.id = e.item_id
				where i.source_id = $1 and e.scorer is not null and i.state in ('enriched', 'ready')
				order by coalesce(i.published_at, i.created_at) desc
				limit 20
			) e)
		where id = $1`,
		sourceID)

	return err
}

func (s *Store) HasSummary(ctx context.Context, id int64, language string) (bool, error) {
	var exists bool
	err := s.db(ctx).QueryRowContext(ctx, `
		select exists (select from item_summaries where item_id = $1 and language = $2)`,
		id, language).Scan(&exists)

	return exists, err
}

func (s *Store) SaveSummary(ctx context.Context, id int64, language, summary, model string) error {
	_, err := s.exec(ctx, `
		insert into item_summaries (item_id, language, what, model, created_at)
		values ($1, $2, $3, $4, $5)
		on conflict (item_id, language) do update set what = excluded.what, model = excluded.model,
			created_at = excluded.created_at`,
		id, language, summary, model, s.now(ctx))

	return err
}

// labelsArg binds labels as a text[]; pgx encodes a []string as an array.
func labelsArg(labels []string) []string {
	if labels == nil {
		return []string{}
	}

	return labels
}
