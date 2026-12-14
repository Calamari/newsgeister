package store

import (
	"context"
	"strings"
	"time"

	"app/internal/images"
	"app/internal/ingest"
)

// ImageCandidate is what images.Fetcher needs to know of item id.
func (s *Store) ImageCandidate(ctx context.Context, id int64) (images.Candidate, error) {
	c := images.Candidate{ItemID: id}
	err := s.db(ctx).QueryRowContext(ctx, `
		select coalesce(i.image_url, ''), s.show_images, i.tdm_reserved, coalesce(im.status, '')
		from items i
		join sources s on s.id = i.source_id
		left join item_images im on im.item_id = i.id
		where i.id = $1 and i.state not in ('failed', 'duplicate', 'skipped', 'expanded')`,
		id).Scan(&c.ImageURL, &c.ShowImages, &c.TDMReserved, &c.Status)
	if isNoRows(err) {
		return c, ingest.ErrNotFound
	}

	return c, err
}

// SaveImage records an item's stored picture.
func (s *Store) SaveImage(ctx context.Context, st images.Stored) error {
	p := st.Picture
	widths := make([]int64, len(p.Variants))
	for i, v := range p.Variants {
		widths[i] = int64(v.Width)
	}
	_, err := s.exec(ctx, `
		insert into item_images (item_id, source_url, status, key, widths, width, height, source_type, bytes,
			process_ms, checked_at, created_at, updated_at)
		values ($1, $2, 'ready', $3, $4::integer[], $5, $6, $7, $8, $9, $10, $10, $10)
		on conflict (item_id) do update set source_url = excluded.source_url, status = 'ready', key = excluded.key,
			widths = excluded.widths, width = excluded.width, height = excluded.height,
			source_type = excluded.source_type, bytes = excluded.bytes, process_ms = excluded.process_ms,
			reason = null, error = null, checked_at = excluded.checked_at, updated_at = excluded.updated_at`,
		st.ItemID, st.SourceURL, p.Key, widths, p.Width, p.Height, p.Source, p.Bytes(),
		st.Took.Milliseconds(), s.now(ctx))

	return err
}

// FailImage records why an item has no picture (status failed or
// skipped). A stored picture is never replaced by a failure.
func (s *Store) FailImage(ctx context.Context, id int64, sourceURL string, f images.Failure) error {
	message := f.Message
	if len(message) > 500 {
		message = strings.ToValidUTF8(message[:500], "")
	}
	_, err := s.exec(ctx, `
		insert into item_images (item_id, source_url, status, reason, error, checked_at, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $7)
		on conflict (item_id) do update set source_url = excluded.source_url, status = excluded.status,
			reason = excluded.reason, error = excluded.error, checked_at = excluded.checked_at,
			updated_at = excluded.updated_at
		where item_images.status <> 'ready'`,
		id, sourceURL, f.Status, f.Reason, message, f.CheckedAt.UTC(), s.now(ctx))

	return err
}

// LastFailure is sourceURL's latest failure of one of reasons checked
// since since, for any item.
func (s *Store) LastFailure(ctx context.Context, sourceURL string, reasons []string, since time.Time) (images.Failure, bool, error) {
	var f images.Failure
	err := s.db(ctx).QueryRowContext(ctx, `
		select status, reason, coalesce(error, ''), checked_at from item_images
		where source_url = $1 and status <> 'ready' and reason = any($2::text[]) and checked_at >= $3
		order by checked_at desc limit 1`,
		sourceURL, reasons, since.UTC()).Scan(&f.Status, &f.Reason, &f.Message, &f.CheckedAt)
	if isNoRows(err) {
		return f, false, nil
	}

	return f, err == nil, err
}

// LockImage takes picture key's lock until the transaction ends: storing
// a picture and deleting its files take turns.
func (s *Store) LockImage(ctx context.Context, key string) error {
	return s.Lock(ctx, "picture "+key, 0)
}

// ItemsWithoutImages returns up to limit items created since since that
// have a picture URL but no picture record yet (with retry, also those
// whose picture failed or was skipped), newest first, for the backfill.
func (s *Store) ItemsWithoutImages(ctx context.Context, since time.Time, retry bool, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id from items i
		join sources s on s.id = i.source_id
		left join item_images im on im.item_id = i.id
		where i.created_at >= $1 and i.image_url is not null and i.image_url <> ''
			and i.state in ('extracted', 'enriched', 'ready') and s.show_images
			and (im.item_id is null or ($2 and im.status <> 'ready'))
		order by i.created_at desc, i.id desc
		limit $3`,
		since, retry, limit)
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

// ExpiredImage is a picture record the purge deletes.
type ExpiredImage struct {
	ItemID int64
	Key    string
}

// ExpiredImages returns up to limit picture records past their retention
// (created before before), of items that are gone, or of sources whose
// pictures are off.
func (s *Store) ExpiredImages(ctx context.Context, before time.Time, limit int) ([]ExpiredImage, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select im.item_id, coalesce(im.key, '') from item_images im
		left join items i on i.id = im.item_id
		left join sources s on s.id = i.source_id
		where im.created_at < $1 or i.id is null or not s.show_images
		order by im.item_id
		limit $2`,
		before.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ExpiredImage
	for rows.Next() {
		var e ExpiredImage
		if err := rows.Scan(&e.ItemID, &e.Key); err != nil {
			return nil, err
		}
		out = append(out, e)
	}

	return out, rows.Err()
}

// ImageUsedElsewhere reports whether a record of another item than
// itemID names picture key.
func (s *Store) ImageUsedElsewhere(ctx context.Context, key string, itemID int64) (bool, error) {
	var used bool
	err := s.db(ctx).QueryRowContext(ctx,
		`select exists (select from item_images where key = $1 and item_id <> $2)`, key, itemID).Scan(&used)

	return used, err
}

// DeleteImageRecord deletes item id's picture record.
func (s *Store) DeleteImageRecord(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `delete from item_images where item_id = $1`, id)

	return err
}

// ImageKeysInUse returns which of keys a record names.
func (s *Store) ImageKeysInUse(ctx context.Context, keys []string) (map[string]bool, error) {
	rows, err := s.db(ctx).QueryContext(ctx,
		`select distinct key from item_images where key = any($1::text[])`, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	used := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		used[key] = true
	}

	return used, rows.Err()
}
