package store

import (
	"context"
	"database/sql"
	"time"

	"app/internal/domain"
	"app/internal/ingest"
)

const sourceColumns = `id, kind, url, site_url, title, language, health, next_fetch_at,
	fetch_interval_seconds, etag, last_modified, last_fetched_at, consecutive_failures, last_error`

// ClaimDueSources leases due sources with FOR UPDATE SKIP LOCKED, so several
// fetchers never claim the same source. The lease moves next_fetch_at
// forward; RecordFetch replaces it, and a crashed fetcher's sources come due
// again when the lease ends.
func (s *Store) ClaimDueSources(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.Source, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		update sources set next_fetch_at = $2, updated_at = $1
		where id in (
			select id from sources
			where health <> 'paused' and kind in ('rss', 'atom') and activated_at is not null
				and (next_fetch_at is null or next_fetch_at <= $1)
			order by next_fetch_at nulls first, id
			limit $3
			for update skip locked
		)
		returning `+sourceColumns,
		now, leaseUntil, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sources []domain.Source
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		sources = append(sources, src)
	}

	return sources, rows.Err()
}

func (s *Store) RecordFetch(ctx context.Context, sourceID int64, o ingest.FetchOutcome) error {
	_, err := s.exec(ctx, `
		update sources set
			last_fetched_at = $2, next_fetch_at = $3, fetch_interval_seconds = $4, health = $5,
			consecutive_failures = $6, last_error = nullif($7, ''),
			etag = nullif($8, ''), last_modified = nullif($9, ''),
			kind = coalesce(nullif($10, ''), kind),
			title = coalesce(nullif(title, ''), nullif($11, '')),
			site_url = coalesce(nullif(site_url, ''), nullif($12, '')),
			language = coalesce(nullif(language, ''), nullif($13, '')),
			updated_at = $14
		where id = $1`,
		sourceID, o.FetchedAt, o.NextFetchAt, int64(o.Interval/time.Second), string(o.Health),
		o.ConsecutiveFailures, o.Error, o.ETag, o.LastModified,
		string(o.Kind), o.Title, o.SiteURL, o.Language, s.now(ctx))

	return err
}

// ScheduleNow makes a source due at now, for the admin's "fetch now".
func (s *Store) ScheduleNow(ctx context.Context, sourceID int64, now time.Time) error {
	n, err := s.exec(ctx, `update sources set next_fetch_at = $2, updated_at = $2 where id = $1`, sourceID, now)
	if err != nil {
		return err
	}
	if n == 0 {
		return ingest.ErrNotFound
	}

	return nil
}

// SeedSource is a source from the seed list.
type SeedSource struct {
	URL      string
	Title    string
	Kind     domain.SourceKind
	Language string
	SiteURL  string
	Category domain.SourceCategory
}

// UpsertSource adds a seed source (activated, so it is fetched and in the
// catalogue), or, when its URL is already known, updates its title, kind,
// language and site URL and fills its category if it has none. Fetch state
// stays untouched.
func (s *Store) UpsertSource(ctx context.Context, seed SeedSource) error {
	now := s.now(ctx)
	_, err := s.exec(ctx, `
		insert into sources (kind, url, title, language, site_url, category, health, created_at, updated_at, activated_at)
		values ($1, $2, nullif($3, ''), nullif($4, ''), nullif($5, ''), nullif($7, ''), 'ok', $6, $6, $6)
		on conflict (url) do update set
			kind = excluded.kind, title = excluded.title, language = excluded.language,
			activated_at = coalesce(sources.activated_at, excluded.activated_at),
			site_url = coalesce(excluded.site_url, sources.site_url),
			category = coalesce(sources.category, excluded.category), updated_at = excluded.updated_at`,
		string(seed.Kind), seed.URL, seed.Title, seed.Language, seed.SiteURL, now, string(seed.Category))

	return err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSource(row scanner) (domain.Source, error) {
	var (
		src                           domain.Source
		kind, health                  string
		siteURL, title, language      sql.NullString
		etag, lastModified, lastError sql.NullString
		nextFetchAt, lastFetchedAt    sql.NullTime
		interval                      sql.NullInt64
	)
	err := row.Scan(&src.ID, &kind, &src.URL, &siteURL, &title, &language, &health, &nextFetchAt,
		&interval, &etag, &lastModified, &lastFetchedAt, &src.ConsecutiveFailures, &lastError)
	if err != nil {
		return src, err
	}

	src.Kind = domain.SourceKind(kind)
	src.Health = domain.Health(health)
	src.SiteURL = nullString(siteURL)
	src.Title = nullString(title)
	src.Language = nullString(language)
	src.NextFetchAt = nullTime(nextFetchAt)
	src.FetchInterval = time.Duration(interval.Int64) * time.Second
	src.ETag = nullString(etag)
	src.LastModified = nullString(lastModified)
	src.LastFetchedAt = nullTime(lastFetchedAt)
	src.LastError = nullString(lastError)

	return src, nil
}
