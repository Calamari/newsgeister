package store

import (
	"context"
	"database/sql"
	"time"

	"app/internal/domain"
	"app/internal/ingest"
)

const itemColumns = `id, source_id, url, canonical_url, guid, title, author, published_at, image_url,
	language, state, simhash, cluster_id, duplicate_of, reading_minutes, fetched_at, error, created_at`

// InsertItems inserts each entry as a discovered item unless the source
// already has its URL or canonical URL.
func (s *Store) InsertItems(ctx context.Context, sourceID int64, entries []ingest.Entry, now time.Time) ([]int64, error) {
	var ids []int64
	for _, e := range entries {
		var id int64
		err := s.db(ctx).QueryRowContext(ctx, `
			insert into items (source_id, url, canonical_url, guid, title, author, published_at,
				image_url, language, state, created_at, updated_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'discovered', $10, $10)
			on conflict do nothing
			returning id`,
			sourceID, e.URL, e.CanonicalURL, text(e.GUID), text(e.Title), text(e.Author), e.PublishedAt,
			text(e.ImageURL), text(e.Language), now,
		).Scan(&id)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return ids, err
		}
		ids = append(ids, id)
	}

	return ids, nil
}

func (s *Store) Item(ctx context.Context, id int64) (domain.Item, error) {
	row := s.db(ctx).QueryRowContext(ctx, `select `+itemColumns+` from items where id = $1`, id)
	item, err := scanItem(row)
	if isNoRows(err) {
		return item, ingest.ErrNotFound
	}

	return item, err
}

func (s *Store) MarkFetched(ctx context.Context, id int64, fetchedAt time.Time) error {
	_, err := s.exec(ctx, `
		update items set state = 'fetched', fetched_at = $2, error = null, updated_at = $3
		where id = $1 and state = 'discovered'`,
		id, fetchedAt, s.now(ctx))

	return err
}

func (s *Store) ResetToDiscovered(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `
		update items set state = 'discovered', fetched_at = null, updated_at = $2
		where id = $1 and state = 'fetched'`,
		id, s.now(ctx))

	return err
}

func (s *Store) SaveExtraction(ctx context.Context, item domain.Item, content domain.Content) error {
	_, err := s.exec(ctx, `
		insert into item_contents (item_id, text, html, extracted_at, extractor_version)
		values ($1, $2, $3, $4, $5)
		on conflict (item_id) do update set
			text = excluded.text, html = excluded.html,
			extracted_at = excluded.extracted_at, extractor_version = excluded.extractor_version`,
		content.ItemID, content.Text, content.HTML, content.ExtractedAt, content.ExtractorVersion)
	if err != nil {
		return err
	}

	var simhash any
	if item.Simhash != nil {
		simhash = int64(*item.Simhash)
	}
	_, err = s.exec(ctx, `
		update items set
			state = 'extracted', canonical_url = $2, simhash = $3, reading_minutes = $4,
			title = $5, author = $6, image_url = $7, language = $8, published_at = $9,
			error = null, updated_at = $10
		where id = $1`,
		item.ID, text(item.CanonicalURL), simhash, item.ReadingMinutes,
		text(item.Title), text(item.Author), text(item.ImageURL), text(item.Language), item.PublishedAt,
		s.now(ctx))

	return err
}

func (s *Store) ItemWithCanonicalURL(ctx context.Context, sourceID int64, canonicalURL string, exceptID int64) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		select id from items where source_id = $1 and canonical_url = $2 and id <> $3
		order by id limit 1`,
		sourceID, canonicalURL, exceptID,
	).Scan(&id)
	if isNoRows(err) {
		return 0, ingest.ErrNotFound
	}

	return id, err
}

// NearDuplicate compares simhashes in SQL: bit_count of the XOR is the
// Hamming distance. It scans the items of the dedup window, which is cheap
// at thousands of items a day; a BK-tree or banded index comes when it isn't.
func (s *Store) NearDuplicate(ctx context.Context, item domain.Item, since time.Time, maxDistance int) (int64, error) {
	if item.Simhash == nil {
		return 0, ingest.ErrNotFound
	}

	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		select id from items
		where id <> $1 and simhash is not null and created_at >= $3
			and (state in ('ready', 'enriched') or (state = 'extracted' and id < $1))
			and bit_count((simhash # $2)::bit(64)) <= $4
		order by id
		limit 1`,
		item.ID, int64(*item.Simhash), since, maxDistance,
	).Scan(&id)
	if isNoRows(err) {
		return 0, ingest.ErrNotFound
	}

	return id, err
}

func (s *Store) MarkReady(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `
		update items set state = 'ready', cluster_id = coalesce(cluster_id, id), error = null, updated_at = $2
		where id = $1`,
		id, s.now(ctx))

	return err
}

func (s *Store) MarkDuplicate(ctx context.Context, id, originalID int64) error {
	_, err := s.exec(ctx, `
		update items set state = 'duplicate', duplicate_of = $2, cluster_id = $2, error = null, updated_at = $3
		where id = $1`,
		id, originalID, s.now(ctx))

	return err
}

// MarkFailed fails an item that hasn't finished; a ready or duplicate item
// keeps its state.
func (s *Store) MarkFailed(ctx context.Context, id int64, message string) error {
	_, err := s.exec(ctx, `
		update items set state = 'failed', error = $2, updated_at = $3
		where id = $1 and state not in ('ready', 'enriched', 'duplicate')`,
		id, message, s.now(ctx))

	return err
}

func scanItem(row scanner) (domain.Item, error) {
	var (
		item                                         domain.Item
		state                                        string
		canonical, guid, title, author, image, lang  sql.NullString
		errMsg                                       sql.NullString
		publishedAt, fetchedAt                       sql.NullTime
		simhash, clusterID, duplicateOf, readingMins sql.NullInt64
	)
	err := row.Scan(&item.ID, &item.SourceID, &item.URL, &canonical, &guid, &title, &author, &publishedAt,
		&image, &lang, &state, &simhash, &clusterID, &duplicateOf, &readingMins, &fetchedAt, &errMsg, &item.CreatedAt)
	if err != nil {
		return item, err
	}

	item.CanonicalURL = nullString(canonical)
	item.GUID = nullString(guid)
	item.Title = nullString(title)
	item.Author = nullString(author)
	item.PublishedAt = nullTime(publishedAt)
	item.ImageURL = nullString(image)
	item.Language = nullString(lang)
	item.State = domain.ItemState(state)
	if simhash.Valid {
		hash := uint64(simhash.Int64)
		item.Simhash = &hash
	}
	item.ClusterID = nullInt(clusterID)
	item.DuplicateOf = nullInt(duplicateOf)
	item.ReadingMinutes = int(readingMins.Int64)
	item.FetchedAt = nullTime(fetchedAt)
	item.Error = nullString(errMsg)

	return item, nil
}
