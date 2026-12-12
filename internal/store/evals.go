package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"app/internal/ai"
	"app/internal/ai/rubric"
	"app/internal/evals"
)

// ErrNoRows is returned for an eval entry, run or item that doesn't exist.
var ErrNoRows = sql.ErrNoRows

const entryColumns = `id, item_id, title, source_title, url, language, content_snapshot, expected, rubric_version,
	split, origin, labelled_by, notes, created_at, updated_at`

func scanEntry(row scanner) (evals.Entry, error) {
	var (
		e                                        evals.Entry
		itemID                                   sql.NullInt64
		source, url, language, labelledBy, notes sql.NullString
		expected                                 []byte
	)
	err := row.Scan(&e.ID, &itemID, &e.Title, &source, &url, &language, &e.Content, &expected, &e.RubricVersion,
		&e.Split, &e.Origin, &labelledBy, &notes, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return e, err
	}
	e.ItemID = nullInt(itemID)
	e.SourceTitle = source.String
	e.URL = url.String
	e.Language = language.String
	e.LabelledBy = labelledBy.String
	e.Notes = notes.String
	if err := json.Unmarshal(expected, &e.Expected); err != nil {
		return e, err
	}
	if e.Expected.Labels == nil {
		e.Expected.Labels = []string{}
	}

	return e, nil
}

func (s *Store) EvalEntries(ctx context.Context, split, rubricVersion string) ([]evals.Entry, error) {
	return s.ListEvalEntries(ctx, EntryFilter{Split: split, RubricVersion: rubricVersion})
}

// EntryFilter narrows the list of eval entries; empty fields (and the split
// "all") don't filter.
type EntryFilter struct {
	Split         string `json:"split"`
	Origin        string `json:"origin"`
	RubricVersion string `json:"rubricVersion"`
}

func (s *Store) ListEvalEntries(ctx context.Context, f EntryFilter) ([]evals.Entry, error) {
	entries, _, err := s.PageEvalEntries(ctx, f, 0, 0)

	return entries, err
}

// PageEvalEntries lists size entries from offset (all with size 0) and
// counts every entry the filter matches.
func (s *Store) PageEvalEntries(ctx context.Context, f EntryFilter, size, offset int) ([]evals.Entry, int, error) {
	split := f.Split
	if split == "all" {
		split = ""
	}
	const where = `where ($1 = '' or split = $1) and ($2 = '' or origin = $2) and ($3 = '' or rubric_version = $3)`
	var total int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from eval_entries `+where, split, f.Origin, f.RubricVersion).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := s.db(ctx).QueryContext(ctx, `select `+entryColumns+` from eval_entries `+where+`
		order by id
		limit nullif($4, 0) offset $5`,
		split, f.Origin, f.RubricVersion, size, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := []evals.Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, 0, err
		}
		entries = append(entries, e)
	}

	return entries, total, rows.Err()
}

// CountEvalEntries counts the entries of a rubric version per split.
func (s *Store) CountEvalEntries(ctx context.Context, rubricVersion string) (map[string]int, error) {
	counts := map[string]int{"total": 0, "dev": 0, "test": 0}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select split, count(*) from eval_entries where rubric_version = $1 group by split`, rubricVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var split string
		var n int
		if err := rows.Scan(&split, &n); err != nil {
			return nil, err
		}
		counts[split] = n
		counts["total"] += n
	}

	return counts, rows.Err()
}

func (s *Store) EvalEntry(ctx context.Context, id int64) (evals.Entry, error) {
	return scanEntry(s.db(ctx).QueryRowContext(ctx, `select `+entryColumns+` from eval_entries where id = $1`, id))
}

func (s *Store) CreateEvalEntry(ctx context.Context, e evals.Entry) (int64, error) {
	expected, err := json.Marshal(e.Expected)
	if err != nil {
		return 0, err
	}
	now := s.now(ctx)
	var id int64
	err = s.db(ctx).QueryRowContext(ctx, `
		insert into eval_entries (item_id, title, source_title, url, language, content_snapshot, expected,
			rubric_version, split, origin, labelled_by, notes, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)
		returning id`,
		e.ItemID, e.Title, text(e.SourceTitle), text(e.URL), text(e.Language), e.Content, expected,
		e.RubricVersion, e.Split, e.Origin, text(e.LabelledBy), text(e.Notes), now,
	).Scan(&id)

	return id, err
}

// UpdateEvalEntry changes an entry's expected values and note; the snapshot,
// split and origin stay.
func (s *Store) UpdateEvalEntry(ctx context.Context, id int64, expected rubric.Signals, rubricVersion, notes string) error {
	data, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	n, err := s.exec(ctx, `
		update eval_entries set expected = $2, rubric_version = $3, notes = $4, updated_at = $5 where id = $1`,
		id, data, rubricVersion, text(notes), s.now(ctx))
	if err == nil && n == 0 {
		return ErrNoRows
	}

	return err
}

func (s *Store) DeleteEvalEntry(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `delete from eval_entries where id = $1`, id)

	return err
}

func (s *Store) SaveRun(ctx context.Context, run evals.Run) (int64, error) {
	metrics, err := json.Marshal(run.Metrics)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db(ctx).QueryRowContext(ctx, `
		insert into eval_runs (task, scorer, model, split, rubric_version, entries, errors, metrics, cost,
			p50_latency_ms, p95_latency_ms, created_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		returning id`,
		run.Task, run.Scorer, text(run.Model), run.Split, run.RubricVersion, run.Metrics.Entries, run.Metrics.Errors,
		metrics, run.Metrics.Cost, run.Metrics.P50LatencyMS, run.Metrics.P95LatencyMS, run.CreatedAt,
	).Scan(&id)
	if err != nil {
		return 0, err
	}

	for _, r := range run.Results {
		var predicted []byte
		if r.Predicted != nil {
			if predicted, err = json.Marshal(r.Predicted); err != nil {
				return id, err
			}
		}
		_, err := s.exec(ctx, `
			insert into eval_results (run_id, entry_id, predicted, latency_ms, cost, error)
			values ($1, $2, $3, $4, $5, $6)`,
			id, r.EntryID, predicted, r.Latency.Milliseconds(), r.Cost, text(r.Error))
		if err != nil {
			return id, err
		}
	}

	return id, nil
}

// RunSummary is an eval run for the admin.
type RunSummary struct {
	ID            int64           `json:"id"`
	Task          string          `json:"task"`
	Scorer        string          `json:"scorer"`
	Model         string          `json:"model"`
	Split         string          `json:"split"`
	RubricVersion string          `json:"rubricVersion"`
	Entries       int             `json:"entries"`
	Errors        int             `json:"errors"`
	Metrics       json.RawMessage `json:"metrics"`
	Cost          *float64        `json:"cost"`
	P50LatencyMS  *int64          `json:"p50LatencyMs"`
	P95LatencyMS  *int64          `json:"p95LatencyMs"`
	CreatedAt     time.Time       `json:"createdAt"`
}

const runColumns = `id, task, scorer, model, split, rubric_version, entries, errors, metrics, cost::float8,
	p50_latency_ms, p95_latency_ms, created_at`

func scanRun(row scanner) (RunSummary, error) {
	var (
		r        RunSummary
		model    sql.NullString
		cost     sql.NullFloat64
		p50, p95 sql.NullInt64
	)
	err := row.Scan(&r.ID, &r.Task, &r.Scorer, &model, &r.Split, &r.RubricVersion, &r.Entries, &r.Errors,
		&r.Metrics, &cost, &p50, &p95, &r.CreatedAt)
	r.Model = model.String
	if cost.Valid {
		r.Cost = &cost.Float64
	}
	r.P50LatencyMS = nullInt(p50)
	r.P95LatencyMS = nullInt(p95)

	return r, err
}

func (s *Store) EvalRuns(ctx context.Context, limit int) ([]RunSummary, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select `+runColumns+` from eval_runs order by id desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	runs := []RunSummary{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}

	return runs, rows.Err()
}

func (s *Store) EvalRun(ctx context.Context, id int64) (RunSummary, error) {
	return scanRun(s.db(ctx).QueryRowContext(ctx, `select `+runColumns+` from eval_runs where id = $1`, id))
}

// Candidate is an article offered for curation, with why.
type Candidate struct {
	ItemID      int64      `json:"itemId"`
	Title       string     `json:"title"`
	SourceTitle string     `json:"sourceTitle"`
	URL         string     `json:"url"`
	Language    string     `json:"language"`
	PublishedAt *time.Time `json:"publishedAt"`
	// Detail says why the article is a candidate ("confidence 0.31").
	Detail string `json:"detail"`
	// InEval is set when the article already has an entry.
	InEval bool `json:"inEval"`
}

const candidateColumns = `i.id, coalesce(i.title, ''), coalesce(s.title, s.url), i.url, coalesce(i.language, ''),
	i.published_at, exists (select from eval_entries e where e.item_id = i.id)`

func (s *Store) candidates(ctx context.Context, query string, args ...any) ([]Candidate, error) {
	rows, err := s.db(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []Candidate{}
	for rows.Next() {
		var c Candidate
		var published sql.NullTime
		var detail sql.NullString
		if err := rows.Scan(&c.ItemID, &c.Title, &c.SourceTitle, &c.URL, &c.Language, &published, &c.InEval, &detail); err != nil {
			return nil, err
		}
		c.PublishedAt = nullTime(published)
		c.Detail = detail.String
		list = append(list, c)
	}

	return list, rows.Err()
}

// SampleCandidates are the latest random daily samples.
func (s *Store) SampleCandidates(ctx context.Context, limit int) ([]Candidate, error) {
	return s.candidates(ctx, `
		select `+candidateColumns+`, 'sample of ' || to_char(es.day, 'YYYY-MM-DD')
		from eval_samples es join items i on i.id = es.item_id join sources s on s.id = i.source_id
		order by es.day desc, es.id
		limit $1`, limit)
}

// FlaggedCandidates are items readers found wrongly scored ("The score
// seems wrong" on the Agent page), latest first, with their notes but
// never who flagged them.
func (s *Store) FlaggedCandidates(ctx context.Context, limit int) ([]Candidate, error) {
	return s.candidates(ctx, `
		select `+candidateColumns+`, 'flagged by ' || f.n || case when f.n = 1 then ' reader' else ' readers' end
			|| coalesce(': ' || f.notes, '')
		from (
			select item_id, count(distinct coalesce(user_id::text, 'flag ' || id)) as n,
				string_agg(note, ' · ' order by id) as notes, max(id) as last
			from eval_flags where handled_at is null group by item_id
		) f join items i on i.id = f.item_id join sources s on s.id = i.source_id
		order by f.last desc
		limit $1`, limit)
}

// LowConfidenceCandidates are items the scorer routed to review, least sure
// first.
func (s *Store) LowConfidenceCandidates(ctx context.Context, scorer string, limit int) ([]Candidate, error) {
	return s.candidates(ctx, `
		select `+candidateColumns+`, 'confidence ' || to_char(sc.min_confidence, 'FM0.00')
		from item_scores sc join items i on i.id = sc.item_id join sources s on s.id = i.source_id
		where sc.scorer = $1 and sc.rubric_version = $2 and sc.route = 'review'
		order by sc.min_confidence nulls first, sc.id desc
		limit $3`, scorer, rubric.Version, limit)
}

// DisagreementCandidates are items two scorers scored for the current
// rubric, the largest difference first: whichever scorers were active or
// shadow when the item came in, so stored scores stay listed after a
// scorer is switched off.
func (s *Store) DisagreementCandidates(ctx context.Context, limit int) ([]Candidate, error) {
	return s.candidates(ctx, `
		with pairs as (
			select distinct on (a.item_id) a.item_id, a.scorer as first, b.scorer as second,
				greatest(abs(a.facts_density - b.facts_density), abs(a.facts_sourcing - b.facts_sourcing),
					abs(a.hype - b.hype), abs(a.ai_likelihood - b.ai_likelihood)) as diff,
				a.type is distinct from b.type as type_differs
			from item_scores a join item_scores b
				on b.item_id = a.item_id and b.rubric_version = a.rubric_version and b.scorer > a.scorer
			where a.rubric_version = $1 and a.error is null and b.error is null
			order by a.item_id, a.scorer, b.scorer
		)
		select `+candidateColumns+`, p.first || ' and ' || p.second || ' differ by ' || coalesce(p.diff, 0)
			|| case when p.type_differs then ', type differs' else '' end
		from pairs p join items i on i.id = p.item_id join sources s on s.id = i.source_id
		order by coalesce(p.diff, 0) + case when p.type_differs then 25 else 0 end desc, i.id desc
		limit $2`, rubric.Version, limit)
}

// SearchCandidates finds scored items by words of their title or source.
func (s *Store) SearchCandidates(ctx context.Context, query string, limit int) ([]Candidate, error) {
	pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.TrimSpace(query)) + "%"

	return s.candidates(ctx, `
		select `+candidateColumns+`, i.state::text
		from items i join sources s on s.id = i.source_id
		where i.state in ('enriched', 'ready') and (i.title ilike $1 or s.title ilike $1)
		order by i.id desc
		limit $2`, pattern, limit)
}

// PickEvalSample adds up to n random scored items created since `since` to
// the day's sample, unless the day has its sample. It returns how many it
// added.
func (s *Store) PickEvalSample(ctx context.Context, now, since time.Time, n int) (int64, error) {
	return s.exec(ctx, `
		insert into eval_samples (item_id, day, created_at)
		select i.id, $1::date, $3 from items i
		where i.state in ('enriched', 'ready') and i.created_at >= $2 and not i.tdm_reserved
			and not exists (select from eval_samples es where es.day = $1::date)
			and not exists (select from eval_samples es where es.item_id = i.id)
		order by random()
		limit $4
		on conflict (item_id) do nothing`,
		now.Format(time.DateOnly), since, now, n)
}

// ScoreView is one scorer's values for an item. The rubric fields keep the
// rubric's names, as in eval entries and results.
type ScoreView struct {
	Scorer        string             `json:"scorer"`
	Model         string             `json:"model"`
	FactsDensity  *int               `json:"facts_density"`
	FactsSourcing *int               `json:"facts_sourcing"`
	Hype          *int               `json:"hype"`
	AILikelihood  *int               `json:"ai_likelihood"`
	AIDisclosed   *bool              `json:"ai_disclosed"`
	Type          string             `json:"type"`
	Labels        []string           `json:"labels"`
	Confidences   map[string]float64 `json:"confidences"`
	MinConfidence *float64           `json:"minConfidence"`
	Route         string             `json:"route"`
}

// CurationItem is an article as the curation page shows it.
type CurationItem struct {
	ID          int64       `json:"id"`
	Title       string      `json:"title"`
	URL         string      `json:"url"`
	SourceTitle string      `json:"sourceTitle"`
	Language    string      `json:"language"`
	PublishedAt *time.Time  `json:"publishedAt"`
	Origin      string      `json:"contentOrigin"`
	Text        string      `json:"text"`
	Scores      []ScoreView `json:"scores"`
	EntryIDs    []int64     `json:"entryIds"`
}

func (s *Store) CurationItem(ctx context.Context, id int64) (CurationItem, error) {
	var (
		c                         CurationItem
		title, lang, origin, body sql.NullString
		published                 sql.NullTime
	)
	err := s.db(ctx).QueryRowContext(ctx, `
		select i.id, i.title, i.url, coalesce(s.title, s.url), i.language, i.published_at, i.content_origin, c.text
		from items i join sources s on s.id = i.source_id left join item_contents c on c.item_id = i.id
		where i.id = $1`, id,
	).Scan(&c.ID, &title, &c.URL, &c.SourceTitle, &lang, &published, &origin, &body)
	if err != nil {
		return c, err
	}
	c.Title, c.Language, c.Origin, c.Text = title.String, lang.String, origin.String, body.String
	c.PublishedAt = nullTime(published)

	if c.Scores, err = s.ScoreViews(ctx, id); err != nil {
		return c, err
	}

	rows, err := s.db(ctx).QueryContext(ctx, `select id from eval_entries where item_id = $1 order by id`, id)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	c.EntryIDs = []int64{}
	for rows.Next() {
		var entryID int64
		if err := rows.Scan(&entryID); err != nil {
			return c, err
		}
		c.EntryIDs = append(c.EntryIDs, entryID)
	}

	return c, rows.Err()
}

// ScoreViews lists the item's scores for the current rubric.
func (s *Store) ScoreViews(ctx context.Context, itemID int64) ([]ScoreView, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select scorer, model, facts_density, facts_sourcing, hype, ai_likelihood, ai_disclosed, type,
			to_jsonb(labels), confidences, min_confidence, route
		from item_scores where item_id = $1 and rubric_version = $2
		order by created_at`, itemID, rubric.Version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	views := []ScoreView{}
	for rows.Next() {
		var (
			v                                     ScoreView
			density, sourcing, hype, aiLikelihood sql.NullInt64
			disclosed                             sql.NullBool
			kind                                  sql.NullString
			labels, confidences                   []byte
			minConfidence                         sql.NullFloat64
		)
		if err := rows.Scan(&v.Scorer, &v.Model, &density, &sourcing, &hype, &aiLikelihood, &disclosed, &kind,
			&labels, &confidences, &minConfidence, &v.Route); err != nil {
			return nil, err
		}
		v.FactsDensity, v.FactsSourcing, v.Hype, v.AILikelihood = intOf(density), intOf(sourcing), intOf(hype), intOf(aiLikelihood)
		if disclosed.Valid {
			v.AIDisclosed = &disclosed.Bool
		}
		v.Type = kind.String
		if minConfidence.Valid {
			v.MinConfidence = &minConfidence.Float64
		}
		if err := json.Unmarshal(labels, &v.Labels); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(confidences, &v.Confidences); err != nil {
			return nil, err
		}
		views = append(views, v)
	}

	return views, rows.Err()
}

func intOf(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)

	return &v
}

// RunResult is one entry's outcome in a run, for comparing runs.
type RunResult struct {
	EntryID   *int64          `json:"entryId"`
	Title     string          `json:"title"`
	Expected  json.RawMessage `json:"expected"`
	Predicted json.RawMessage `json:"predicted"`
	LatencyMS *int64          `json:"latencyMs"`
	Error     string          `json:"error"`
}

func (s *Store) EvalRunResults(ctx context.Context, runID int64) ([]RunResult, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select r.entry_id, coalesce(e.title, '(deleted entry)'), coalesce(e.expected, 'null'), coalesce(r.predicted, 'null'),
			r.latency_ms, r.error
		from eval_results r left join eval_entries e on e.id = r.entry_id
		where r.run_id = $1 order by r.entry_id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	results := []RunResult{}
	for rows.Next() {
		var (
			r       RunResult
			entryID sql.NullInt64
			latency sql.NullInt64
			errMsg  sql.NullString
		)
		if err := rows.Scan(&entryID, &r.Title, &r.Expected, &r.Predicted, &latency, &errMsg); err != nil {
			return nil, err
		}
		r.EntryID, r.LatencyMS, r.Error = nullInt(entryID), nullInt(latency), errMsg.String
		results = append(results, r)
	}

	return results, rows.Err()
}

// CostRow is the model calls of one day, task and model.
type CostRow struct {
	Day          string `json:"day"`
	Task         string `json:"task"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Calls        int64  `json:"calls"`
	Errors       int64  `json:"errors"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
	// CacheReadTokens and CacheWriteTokens are prompt tokens read from and
	// written to the prompt cache; InputTokens are the rest.
	CacheReadTokens  int64    `json:"cacheReadTokens"`
	CacheWriteTokens int64    `json:"cacheWriteTokens"`
	Cost             *float64 `json:"cost"`
	// Unpriced counts calls that used tokens but have no cost (no price
	// known). A failed call without tokens cost nothing and isn't one.
	Unpriced     int64 `json:"unpriced"`
	P95LatencyMS int64 `json:"p95LatencyMs"`
}

// Costs sums ai_calls per day, task and model since `since`.
func (s *Store) Costs(ctx context.Context, since time.Time) ([]CostRow, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select to_char(at, 'YYYY-MM-DD'), task, provider, model, count(*), count(error),
			coalesce(sum(input_tokens), 0), coalesce(sum(output_tokens), 0),
			coalesce(sum(cache_read_tokens), 0), coalesce(sum(cache_write_tokens), 0), sum(cost)::float8,
			count(*) filter (where cost is null and (input_tokens is not null or output_tokens is not null)),
			coalesce(percentile_disc(0.95) within group (order by latency_ms), 0)
		from ai_calls where at >= $1
		group by 1, 2, 3, 4
		order by 1 desc, 2, 4`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []CostRow{}
	for rows.Next() {
		var r CostRow
		var cost sql.NullFloat64
		if err := rows.Scan(&r.Day, &r.Task, &r.Provider, &r.Model, &r.Calls, &r.Errors, &r.InputTokens, &r.OutputTokens,
			&r.CacheReadTokens, &r.CacheWriteTokens, &cost, &r.Unpriced, &r.P95LatencyMS); err != nil {
			return nil, err
		}
		if cost.Valid {
			r.Cost = &cost.Float64
		} else if r.Unpriced == 0 {
			// Only calls without tokens, such as failed ones: they cost
			// nothing, and the page shows no "no price" for them.
			zero := 0.0
			r.Cost = &zero
		}
		list = append(list, r)
	}

	return list, rows.Err()
}

// ItemsToScore lists items created since `since` that passed dedup and lack
// scorer's score for the current rubric (or, with embeddings, an
// embedding). A score stored while the scorer's model was unavailable
// doesn't count, so the backfill asks again once the model is fixed.
// Sources take turns, so a limited backfill covers all of them.
func (s *Store) ItemsToScore(ctx context.Context, since time.Time, scorer string, embeddings bool, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id from (
			select i.id, row_number() over (partition by i.source_id order by i.id) as turn
			from items i
			where i.created_at >= $1 and `+passedDedup+`
				and (not exists (select from item_scores sc where sc.item_id = i.id and sc.scorer = $2 and sc.rubric_version = $3
						and (sc.error is null or strpos(sc.error, $6) = 0))
					or ($4 and not exists (select from item_enrichments e where e.item_id = i.id and e.embedding is not null)))
		) t
		order by turn, id
		limit $5`,
		since, scorer, rubric.Version, embeddings, limit, ai.ErrModelUnavailable.Error())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}
