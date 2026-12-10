package store

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"time"

	"github.com/pgvector/pgvector-go"

	"app/internal/domain"
	"app/internal/ingest"
	"app/internal/rank"
)

// listSep joins text arrays in queries; scanning a joined string is much
// cheaper than JSON for the thousands of candidates of a stream.
const listSep = "\x1f"

func splitList(s string) []string {
	if s == "" {
		return nil
	}

	return strings.Split(s, listSep)
}

// StreamCandidates are the ready items of the person's active subscriptions
// published since since, with their taste similarity computed exactly from
// the stored taste vector (no index; see docs/how-to/stream.md).
func (s *Store) StreamCandidates(ctx context.Context, userID int64, since time.Time, language string) ([]rank.Candidate, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, i.source_id, coalesce(i.cluster_id, i.id), coalesce(nullif(s.title, ''), s.url),
			sub.mode, array_to_string(sub.topics, chr(31)),
			coalesce(i.title, ''), coalesce(su.what, ''), coalesce(array_to_string(e.labels, chr(31)), ''),
			`+signalColumns+`,
			case when vector_dims(e.embedding) = vector_dims(t.vector) then 1 - (e.embedding <=> t.vector) end,
			coalesce(i.published_at, i.created_at)
		from subscriptions sub
		join sources s on s.id = sub.source_id
		join items i on i.source_id = sub.source_id and coalesce(i.published_at, i.created_at) >= $2
		left join item_enrichments e on e.item_id = i.id
		left join item_summaries su on su.item_id = i.id and su.language = $3
		left join user_tastes t on t.user_id = sub.user_id
		where sub.user_id = $1 and not sub.paused and i.state = 'ready'`,
		userID, since.UTC(), language)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var candidates []rank.Candidate
	for rows.Next() {
		var c rank.Candidate
		var topics, labels string
		var facts, hype, ai sql.NullInt64
		var aiConfidence, similarity sql.NullFloat64
		if err := rows.Scan(&c.ItemID, &c.SourceID, &c.ClusterID, &c.Source, &c.Mode, &topics,
			&c.Title, &c.Summary, &labels, &facts, &hype, &ai, &aiConfidence, &similarity, &c.PublishedAt); err != nil {
			return nil, err
		}
		c.Topics, c.Labels = splitList(topics), splitList(labels)
		c.Signals = scanSignals(facts, hype, ai, aiConfidence)
		if similarity.Valid {
			c.Similarity = &similarity.Float64
		}
		candidates = append(candidates, c)
	}

	return candidates, rows.Err()
}

// SourceAffinities are the person's leanings towards their sources from
// their votes and opens since since, -1 to 1 per source.
func (s *Store) SourceAffinities(ctx context.Context, userID int64, since time.Time) (map[int64]float64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with votes as (
			select i.source_id, sum(v.value)::int as total from votes v join items i on i.id = v.item_id
			where v.user_id = $1 and v.updated_at >= $2 group by i.source_id
		), opens as (
			select i.source_id, count(distinct ev.item_id)::int as total from events ev join items i on i.id = ev.item_id
			where ev.user_id = $1 and ev.kind = 'open' and ev.at >= $2 group by i.source_id
		)
		select coalesce(v.source_id, o.source_id), coalesce(v.total, 0), coalesce(o.total, 0)
		from votes v full join opens o on o.source_id = v.source_id`,
		userID, since.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	affinities := map[int64]float64{}
	for rows.Next() {
		var source int64
		var votes, opens int
		if err := rows.Scan(&source, &votes, &opens); err != nil {
			return nil, err
		}
		affinities[source] = rank.Affinity(votes, opens)
	}

	return affinities, rows.Err()
}

// ReadItems are the items the person opened since since, or saw in the
// stream (an impression) between since and before: before is the start of
// the current visit, so what this visit shows stays unread until the next.
func (s *Store) ReadItems(ctx context.Context, userID int64, since, before time.Time) (map[int64]bool, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select distinct item_id from events
		where user_id = $1 and at >= $2 and item_id is not null
			and (kind = 'open' or (kind = 'impression' and at < $3))`,
		userID, since.UTC(), before.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	read := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		read[id] = true
	}

	return read, rows.Err()
}

// StreamStory is a story as its tile shows it.
type StreamStory struct {
	ID             int64          `json:"id"`
	Source         string         `json:"source"`
	Title          string         `json:"title"`
	PublishedAt    time.Time      `json:"publishedAt"`
	ReadingMinutes *int           `json:"readingMinutes"`
	Image          string         `json:"image"`
	What           string         `json:"what"`
	WhatKind       string         `json:"whatKind"`
	Type           string         `json:"type"`
	Labels         []string       `json:"labels"`
	Signals        domain.Signals `json:"signals"`
	Saved          bool           `json:"saved"`
	Vote           int            `json:"vote"`
	// Language is the article's language, for the summary in another one.
	Language string `json:"language"`
}

// What kinds: a summary in the person's language, one in the article's
// language while the translation is on its way, or an excerpt.
const (
	WhatSummary  = "summary"
	WhatOriginal = "original"
	WhatExcerpt  = "excerpt"
)

// StreamStories returns the tiles of the items, in the order given.
// Missing items are left out.
func (s *Store) StreamStories(ctx context.Context, userID int64, ids []int64, language string) ([]StreamStory, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, coalesce(nullif(s.title, ''), s.url), coalesce(i.title, ''), coalesce(i.published_at, i.created_at),
			i.reading_minutes, coalesce(i.image_url, ''), coalesce(i.language, ''),
			coalesce(su.what, ''), coalesce(other.what, ''), coalesce(left(c.text, 600), i.feed_content, ''),
			coalesce(e.type, ''), coalesce(array_to_string(e.labels, chr(31)), ''), `+signalColumns+`,
			exists (select from saves sv where sv.user_id = $2 and sv.item_id = i.id),
			coalesce((select v.value from votes v where v.user_id = $2 and v.item_id = i.id), 0)
		from unnest($1::bigint[]) with ordinality as ids(id, n)
		join items i on i.id = ids.id
		join sources s on s.id = i.source_id
		left join item_contents c on c.item_id = i.id
		left join item_enrichments e on e.item_id = i.id
		left join item_summaries su on su.item_id = i.id and su.language = $3
		left join lateral (
			select o.what from item_summaries o where o.item_id = i.id and o.language <> $3
			order by o.language = coalesce(i.language, '') desc, o.created_at limit 1
		) other on su.what is null
		order by ids.n`,
		ids, userID, language)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stories := []StreamStory{}
	for rows.Next() {
		var st StreamStory
		var reading sql.NullInt64
		var summary, original, excerpt, labels string
		var facts, hype, ai sql.NullInt64
		var aiConfidence sql.NullFloat64
		if err := rows.Scan(&st.ID, &st.Source, &st.Title, &st.PublishedAt, &reading, &st.Image, &st.Language,
			&summary, &original, &excerpt, &st.Type, &labels, &facts, &hype, &ai, &aiConfidence, &st.Saved, &st.Vote); err != nil {
			return nil, err
		}
		if reading.Valid {
			st.ReadingMinutes = nullInt32(reading)
		}
		st.Labels = splitList(labels)
		if st.Labels == nil {
			st.Labels = []string{}
		}
		st.Signals = scanSignals(facts, hype, ai, aiConfidence)
		st.Image = webImage(st.Image)
		switch {
		case summary != "":
			st.What, st.WhatKind = summary, WhatSummary
		case original != "":
			st.What, st.WhatKind = original, WhatOriginal
		default:
			st.What, st.WhatKind = ingest.Excerpt(excerpt, 240), WhatExcerpt
		}
		stories = append(stories, st)
	}

	return stories, rows.Err()
}

// webImage keeps only https images: a page served over https would block
// others, and anything else is no picture.
func webImage(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}

	return u.String()
}

// ItemURL is the address an item links to, if it is a web address.
func (s *Store) ItemURL(ctx context.Context, id int64) (string, bool, error) {
	var raw string
	err := s.db(ctx).QueryRowContext(ctx, `select coalesce(canonical_url, url) from items where id = $1`, id).Scan(&raw)
	if isNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false, nil
	}

	return u.String(), true, nil
}

// ItemExists reports whether there is an item with the id.
func (s *Store) ItemExists(ctx context.Context, id int64) (bool, error) {
	var exists bool
	err := s.db(ctx).QueryRowContext(ctx, `select exists (select from items where id = $1)`, id).Scan(&exists)

	return exists, err
}

// SetVote records the person's like (1) or dislike (-1) of an item, or
// removes it (0).
func (s *Store) SetVote(ctx context.Context, userID, itemID int64, value int) error {
	if value == 0 {
		_, err := s.exec(ctx, `delete from votes where user_id = $1 and item_id = $2`, userID, itemID)

		return err
	}
	_, err := s.exec(ctx, `
		insert into votes (user_id, item_id, value, created_at, updated_at) values ($1, $2, $3, $4, $4)
		on conflict (user_id, item_id) do update set value = excluded.value, updated_at = excluded.updated_at`,
		userID, itemID, value, s.now(ctx))

	return err
}

// SetSaved saves an item for the person or takes it out of their saved
// stories; changed says whether it did anything.
func (s *Store) SetSaved(ctx context.Context, userID, itemID int64, saved bool) (changed bool, err error) {
	var n int64
	if saved {
		n, err = s.exec(ctx, `insert into saves (user_id, item_id, created_at) values ($1, $2, $3) on conflict do nothing`,
			userID, itemID, s.now(ctx))
	} else {
		n, err = s.exec(ctx, `delete from saves where user_id = $1 and item_id = $2`, userID, itemID)
	}

	return n > 0, err
}

// SavedItems are the ids of the person's saved stories, last saved first.
func (s *Store) SavedItems(ctx context.Context, userID int64, limit, offset int) ([]int64, int, error) {
	var total int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from saves where user_id = $1`, userID).Scan(&total)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select item_id from saves where user_id = $1 order by created_at desc, item_id desc limit $2 offset $3`,
		userID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, 0, err
		}
		ids = append(ids, id)
	}

	return ids, total, rows.Err()
}

// TasteVotes are the person's latest votes with the items' embeddings.
func (s *Store) TasteVotes(ctx context.Context, userID int64, limit int) ([]rank.Vote, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select v.value, v.updated_at, e.embedding from votes v
		join item_enrichments e on e.item_id = v.item_id and e.embedding is not null
		where v.user_id = $1 order by v.updated_at desc limit $2`,
		userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var votes []rank.Vote
	for rows.Next() {
		var v rank.Vote
		var embedding pgvector.Vector
		if err := rows.Scan(&v.Value, &v.At, &embedding); err != nil {
			return nil, err
		}
		v.Embedding = embedding.Slice()
		votes = append(votes, v)
	}

	return votes, rows.Err()
}

// SaveTaste stores the person's taste vector (nil for none) and the number
// of votes it was made from.
func (s *Store) SaveTaste(ctx context.Context, userID int64, taste []float32, votes int) error {
	var vector any
	if taste != nil {
		vector = pgvector.NewVector(taste)
	}
	_, err := s.exec(ctx, `
		insert into user_tastes (user_id, vector, votes, updated_at) values ($1, $2, $3, $4)
		on conflict (user_id) do update set vector = excluded.vector, votes = excluded.votes, updated_at = excluded.updated_at`,
		userID, vector, votes, s.now(ctx))

	return err
}

// Taste is the person's stored taste vector, nil without one.
func (s *Store) Taste(ctx context.Context, userID int64) ([]float32, error) {
	var vector pgvector.Vector
	var valid bool
	err := s.db(ctx).QueryRowContext(ctx, `select vector is not null, coalesce(vector, '[0]') from user_tastes where user_id = $1`, userID).
		Scan(&valid, &vector)
	if isNoRows(err) || !valid {
		return nil, nil
	}

	return vector.Slice(), err
}

// ExistingItems returns the ids that name items, without repeats.
func (s *Store) ExistingItems(ctx context.Context, ids []int64) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id from items where id = any($1::bigint[]) order by id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	existing := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		existing = append(existing, id)
	}

	return existing, rows.Err()
}
