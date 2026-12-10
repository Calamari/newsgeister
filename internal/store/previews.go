package store

import (
	"context"
	"database/sql"

	"app/internal/domain"
	"app/internal/ingest"
)

// PreviewItem is one of a source's latest stories in "Add a source".
type PreviewItem struct {
	ID       int64          `json:"id"`
	SourceID int64          `json:"sourceId"`
	Title    string         `json:"title"`
	Excerpt  string         `json:"excerpt"`
	Signals  domain.Signals `json:"signals"`
	// Scoring is set while the story is still on its way to its signals.
	Scoring bool `json:"scoring"`
}

// signalColumns reads Facts, Hype, AI and the AI confidence of the
// item_enrichments row aliased e.
const signalColumns = `round((e.facts_density + e.facts_sourcing) / 2.0)::int, e.hype::int, e.ai_likelihood::int,
	(e.confidences ->> 'ai_likelihood')::float8`

func scanSignals(facts, hype, ai sql.NullInt64, aiConfidence sql.NullFloat64) domain.Signals {
	var conf *float64
	if aiConfidence.Valid {
		conf = &aiConfidence.Float64
	}

	return domain.NewSignals(nullInt32(facts), nullInt32(hype), nullInt32(ai), conf)
}

func nullInt32(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)

	return &v
}

// PreviewItems returns up to perSource latest stories of each source.
func (s *Store) PreviewItems(ctx context.Context, sourceIDs []int64, perSource int) ([]PreviewItem, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, i.source_id, coalesce(i.title, ''), coalesce(left(c.text, 600), i.feed_content, ''),
			i.state in ('discovered', 'fetched', 'extracted'), `+signalColumns+`
		from unnest($1::bigint[]) with ordinality as src(id, n)
		cross join lateral (
			select * from items i
			where i.source_id = src.id and i.state not in ('failed', 'duplicate', 'skipped')
			order by coalesce(i.published_at, i.created_at) desc, i.id desc
			limit $2
		) i
		left join item_contents c on c.item_id = i.id
		left join item_enrichments e on e.item_id = i.id
		order by src.n, coalesce(i.published_at, i.created_at) desc, i.id desc`,
		sourceIDs, perSource)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []PreviewItem{}
	for rows.Next() {
		var it PreviewItem
		var text string
		var facts, hype, ai sql.NullInt64
		var aiConfidence sql.NullFloat64
		if err := rows.Scan(&it.ID, &it.SourceID, &it.Title, &text, &it.Scoring, &facts, &hype, &ai, &aiConfidence); err != nil {
			return nil, err
		}
		it.Excerpt = ingest.Excerpt(text, 160)
		it.Signals = scanSignals(facts, hype, ai, aiConfidence)
		items = append(items, it)
	}

	return items, rows.Err()
}
