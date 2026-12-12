package store

import (
	"context"
	"strconv"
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
		where i.id = $1 and i.state not in ('failed', 'duplicate', 'skipped')`,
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
			process_ms, created_at, updated_at)
		values ($1, $2, 'ready', $3, $4::integer[], $5, $6, $7, $8, $9, $10, $10)
		on conflict (item_id) do update set source_url = excluded.source_url, status = 'ready', key = excluded.key,
			widths = excluded.widths, width = excluded.width, height = excluded.height,
			source_type = excluded.source_type, bytes = excluded.bytes, process_ms = excluded.process_ms,
			reason = null, error = null, updated_at = excluded.updated_at`,
		st.ItemID, st.SourceURL, p.Key, widths, p.Width, p.Height, p.Source, p.Bytes(),
		st.Took.Milliseconds(), s.now(ctx))

	return err
}

// FailImage records why an item has no picture (status failed or
// skipped). A stored picture is never replaced by a failure.
func (s *Store) FailImage(ctx context.Context, id int64, sourceURL, status, reason, message string) error {
	if len(message) > 500 {
		message = message[:500]
	}
	_, err := s.exec(ctx, `
		insert into item_images (item_id, source_url, status, reason, error, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $6)
		on conflict (item_id) do update set source_url = excluded.source_url, status = excluded.status,
			reason = excluded.reason, error = excluded.error, updated_at = excluded.updated_at
		where item_images.status <> 'ready'`,
		id, sourceURL, status, reason, message, s.now(ctx))

	return err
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

func splitInts(list string) []int {
	var out []int
	for part := range strings.SplitSeq(list, ",") {
		if n, err := strconv.Atoi(part); err == nil {
			out = append(out, n)
		}
	}

	return out
}

// PrunedImage is a stored variant whose last record the purge deleted.
type PrunedImage struct {
	Key    string
	Widths []int
}

// PruneImages deletes up to limit picture records that are past their
// retention (created before before), of items that are gone, or of
// sources whose pictures are off, and returns how many it deleted and the
// pictures no record names anymore, whose files the caller deletes.
func (s *Store) PruneImages(ctx context.Context, before time.Time, limit int) (int64, []PrunedImage, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with gone as (
			delete from item_images im
			where im.item_id in (
				select im2.item_id from item_images im2
				left join items i on i.id = im2.item_id
				left join sources s on s.id = i.source_id
				where im2.created_at < $1 or i.id is null or not s.show_images
				limit $2)
			returning im.item_id, im.key, im.widths
		)
		select g.item_id, coalesce(g.key, ''), array_to_string(g.widths, ','),
			g.key is not null and not exists (
				select from item_images other where other.key = g.key and other.item_id not in (select item_id from gone))
		from gone g`,
		before, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()

	var n int64
	seen := map[string]bool{}
	var pruned []PrunedImage
	for rows.Next() {
		var id int64
		var key string
		var widths string
		var unused bool
		if err := rows.Scan(&id, &key, &widths, &unused); err != nil {
			return n, pruned, err
		}
		n++
		if unused && !seen[key] {
			seen[key] = true
			pruned = append(pruned, PrunedImage{Key: key, Widths: splitInts(widths)})
		}
	}

	return n, pruned, rows.Err()
}
