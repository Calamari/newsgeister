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
		insert into ai_calls (task, provider, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
			cost, latency_ms, item_id, error, at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		call.Task, call.Provider, call.Model, call.InputTokens, call.OutputTokens, call.CacheReadTokens, call.CacheWriteTokens,
		call.Cost, call.Latency.Milliseconds(), call.ItemID, text(call.Error), call.At)

	return err
}

// UnavailableModel is a task's model that the provider answered it doesn't
// know or serve (ai.ErrModelUnavailable), with how often and when last.
type UnavailableModel struct {
	Task  string
	Model string
	Calls int64
	Last  time.Time
}

// UnavailableModels lists the tasks and models whose calls since `since`
// were answered that the model is unavailable. It reads the hour or so of
// ai_calls_at_index from since.
func (s *Store) UnavailableModels(ctx context.Context, since time.Time) ([]UnavailableModel, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select task, model, count(*), max(at) from ai_calls
		where at >= $1 and error is not null and strpos(error, $2) > 0
		group by task, model
		order by task, model`, since, ai.ErrModelUnavailable.Error())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []UnavailableModel
	for rows.Next() {
		var m UnavailableModel
		if err := rows.Scan(&m.Task, &m.Model, &m.Calls, &m.Last); err != nil {
			return nil, err
		}
		list = append(list, m)
	}

	return list, rows.Err()
}

// Labels are the labels the signals rubric asks about: the ones it was
// built with, so that new labels leave rubric_version as it is.
func (s *Store) Labels(ctx context.Context) ([]rubric.Label, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select key, description from labels where rubric order by id`)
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
			coalesce(i.published_at, i.created_at), i.tdm_reserved
		from items i left join item_contents c on c.item_id = i.id
		where i.id = $1`, id,
	).Scan(&a.ID, &a.SourceID, &title, &body, &lang, &state, &cluster, &a.At, &a.Reserved)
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

func (s *Store) StoredScore(ctx context.Context, id int64, scorer, rubricVersion string) (enrich.Score, bool, error) {
	var (
		score                                 enrich.Score
		density, sourcing, hype, aiLikelihood sql.NullInt64
		disclosed                             sql.NullBool
		kind, failure                         sql.NullString
		labels, confidences                   []byte
		minConfidence                         sql.NullFloat64
		latency                               sql.NullInt64
	)
	err := s.db(ctx).QueryRowContext(ctx, `
		select scorer, model, rubric_version, facts_density, facts_sourcing, hype, ai_likelihood, ai_disclosed, type,
			to_jsonb(labels), confidences, min_confidence, route, raw, latency_ms, truncated, error
		from item_scores where item_id = $1 and scorer = $2 and rubric_version = $3`,
		id, scorer, rubricVersion,
	).Scan(&score.Scorer, &score.Model, &score.RubricVersion, &density, &sourcing, &hype, &aiLikelihood, &disclosed, &kind,
		&labels, &confidences, &minConfidence, &score.Route, &score.Raw, &latency, &score.Truncated, &failure)
	if isNoRows(err) {
		return score, false, nil
	}
	if err != nil {
		return score, false, err
	}
	score.FactsDensity, score.FactsSourcing, score.Hype, score.AILikelihood = intOf(density), intOf(sourcing), intOf(hype), intOf(aiLikelihood)
	if disclosed.Valid {
		score.AIDisclosed = &disclosed.Bool
	}
	score.Type = kind.String
	score.MinConfidence = minConfidence.Float64
	score.Latency = time.Duration(latency.Int64) * time.Millisecond
	score.Error = failure.String
	if err := json.Unmarshal(labels, &score.Labels); err != nil {
		return score, false, err
	}
	if err := json.Unmarshal(confidences, &score.Confidences); err != nil {
		return score, false, err
	}

	return score, true, nil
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
			ai_likelihood, ai_disclosed, type, labels, confidences, min_confidence, route, raw, latency_ms, created_at,
			truncated, error)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
		on conflict (item_id, scorer, rubric_version) do update set
			model = excluded.model, facts_density = excluded.facts_density, facts_sourcing = excluded.facts_sourcing,
			hype = excluded.hype, ai_likelihood = excluded.ai_likelihood, ai_disclosed = excluded.ai_disclosed,
			type = excluded.type, labels = excluded.labels, confidences = excluded.confidences,
			min_confidence = excluded.min_confidence, route = excluded.route, raw = excluded.raw,
			latency_ms = excluded.latency_ms, created_at = excluded.created_at, truncated = excluded.truncated,
			error = excluded.error`,
		id, score.Scorer, score.Model, score.RubricVersion, score.FactsDensity, score.FactsSourcing, score.Hype,
		score.AILikelihood, score.AIDisclosed, text(score.Type), labelsArg(score.Labels), confidences,
		minConfidence(score), score.Route, raw, latencyMS(score.Latency), s.now(ctx), score.Truncated, text(score.Error))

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

// Neighbours compares the item with every embedded item of another source
// in the time window, exactly: the window holds a few thousand items, and
// an HNSW index would return its nearest candidates before the window and
// source filters, missing matches. The materialized CTE keeps the planner
// from ordering by an index.
func (s *Store) Neighbours(ctx context.Context, id, sourceID int64, from, to time.Time, limit int) ([]enrich.Neighbour, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with target as (select embedding, embedding_model from item_enrichments where item_id = $1),
		candidates as materialized (
			select i.id, coalesce(i.cluster_id, i.id) as cluster_id, i.source_id, e.embedding <=> t.embedding as distance
			from target t
			join item_enrichments e on e.embedding_model = t.embedding_model
			join items i on i.id = e.item_id
			where e.item_id <> $1 and i.source_id <> $2 and i.state in ('enriched', 'ready')
				and coalesce(i.published_at, i.created_at) between $3 and $4
				and e.embedding is not null
		)
		select id, cluster_id, source_id, 1 - distance from candidates
		order by distance
		limit $5`,
		id, sourceID, from, to, limit)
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
				select e.* from items i join item_enrichments e on e.item_id = i.id
				where i.source_id = $1 and i.state in ('enriched', 'ready') and e.facts_density is not null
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
		id, language, domain.CleanText(summary), model, s.now(ctx))
	if err != nil {
		return err
	}

	return s.RefreshMatchWords(ctx, id)
}

func (s *Store) OtherSummary(ctx context.Context, id int64, language string) (string, error) {
	var what string
	err := s.db(ctx).QueryRowContext(ctx, `
		select su.what from item_summaries su join items i on i.id = su.item_id
		where su.item_id = $1 and su.language <> $2
		order by su.language = coalesce(i.language, '') desc, su.created_at
		limit 1`, id, language).Scan(&what)
	if isNoRows(err) {
		return "", nil
	}

	return what, err
}

// minConfidence is null for a score without answers.
func minConfidence(score enrich.Score) *float64 {
	if score.Error != "" || len(score.Confidences) == 0 {
		return nil
	}

	return &score.MinConfidence
}

func latencyMS(d time.Duration) *int64 {
	if d == 0 {
		return nil
	}
	ms := d.Milliseconds()

	return &ms
}

// labelsArg binds labels as a text[]; pgx encodes a []string as an array.
func labelsArg(labels []string) []string {
	if labels == nil {
		return []string{}
	}

	return labels
}

// AISpentSince is what the model calls since since cost, in US dollars
// (the gateway's daily budget).
func (s *Store) AISpentSince(ctx context.Context, since time.Time) (float64, error) {
	var spent float64
	err := s.db(ctx).QueryRowContext(ctx, `select coalesce(sum(cost), 0)::float8 from ai_calls where at >= $1`, since.UTC()).Scan(&spent)

	return spent, err
}
