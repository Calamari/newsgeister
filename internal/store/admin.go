package store

import (
	"context"
	"database/sql"
	"time"

	"app/internal/ingest"
)

// SourceSummary is a source with its item counts, for the admin page. The
// counts cover the items created since the start of a window (a week), so
// that the page needn't count the whole table.
type SourceSummary struct {
	ID                  int64      `json:"id"`
	Title               string     `json:"title"`
	URL                 string     `json:"url"`
	SiteURL             string     `json:"siteUrl"`
	Kind                string     `json:"kind"`
	Language            string     `json:"language"`
	Health              string     `json:"health"`
	LastFetchedAt       *time.Time `json:"lastFetchedAt"`
	LastError           string     `json:"lastError"`
	NextFetchAt         *time.Time `json:"nextFetchAt"`
	FetchIntervalSecs   int64      `json:"fetchIntervalSeconds"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	ItemsInWindow       int64      `json:"itemsInWindow"`
	ItemsLast24h        int64      `json:"itemsLast24h"`
	ItemsReady          int64      `json:"itemsReady"`
	ItemsFailed         int64      `json:"itemsFailed"`
	ItemsDuplicate      int64      `json:"itemsDuplicate"`
	ItemsSkipped        int64      `json:"itemsSkipped"`
	ItemsPending        int64      `json:"itemsPending"`
	// TDMReservedAt is when an item of the source was first found with a
	// text and data mining reservation, TDMPolicy the licensing policy it
	// named (ADR 0009); ItemsReserved counts the window's reserved items.
	TDMReservedAt *time.Time `json:"tdmReservedAt"`
	TDMPolicy     string     `json:"tdmPolicy"`
	ItemsReserved int64      `json:"itemsReserved"`
	// ShowImages is the admin's switch for the source's pictures;
	// ImagesReady and ImagesFailed count the window's items with a stored
	// picture and with one that couldn't be used.
	ShowImages   bool  `json:"showImages"`
	ImagesReady  int64 `json:"imagesReady"`
	ImagesFailed int64 `json:"imagesFailed"`
}

// ItemSummary is one item in a source's list on the admin page.
type ItemSummary struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	State       string     `json:"state"`
	PublishedAt *time.Time `json:"publishedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	// UpdatedAt is when the item last changed: for a failed item, when it
	// failed.
	UpdatedAt      time.Time `json:"updatedAt"`
	ReadingMinutes int       `json:"readingMinutes"`
	DuplicateOf    *int64    `json:"duplicateOf"`
	Error          string    `json:"error"`
	TDMReserved    bool      `json:"tdmReserved"`
	// FailedStep is "enrichment" for a failed item whose enrichment ran
	// out of retries, empty for one that failed before (fetch, extract).
	FailedStep string `json:"failedStep"`
}

const summaryQuery = `
	select s.id, s.title, s.url, s.site_url, s.kind, s.language, s.health, s.last_fetched_at,
		s.last_error, s.next_fetch_at, s.fetch_interval_seconds, s.consecutive_failures,
		count(i.id),
		count(i.id) filter (where i.created_at >= $2),
		count(i.id) filter (where i.state = 'ready'),
		count(i.id) filter (where i.state = 'failed'),
		count(i.id) filter (where i.state = 'duplicate'),
		count(i.id) filter (where i.state = 'skipped'),
		count(i.id) filter (where i.state in ('discovered', 'fetched', 'extracted', 'enriched')),
		s.tdm_reserved_at, coalesce(s.tdm_policy, ''), count(i.id) filter (where i.tdm_reserved),
		s.show_images, count(im.item_id) filter (where im.status = 'ready'), count(im.item_id) filter (where im.status = 'failed')
	from sources s
	left join items i on i.source_id = s.id and i.created_at >= $1
	left join item_images im on im.item_id = i.id`

// SourceSummaries lists every source with the counts of its items created
// since windowStart, and of those since dayAgo.
func (s *Store) SourceSummaries(ctx context.Context, windowStart, dayAgo time.Time) ([]SourceSummary, error) {
	rows, err := s.db(ctx).QueryContext(ctx, summaryQuery+`
		group by s.id
		order by lower(coalesce(s.title, s.url)), s.id`,
		windowStart, dayAgo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	summaries := []SourceSummary{}
	for rows.Next() {
		summary, err := scanSummary(rows)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, summary)
	}

	return summaries, rows.Err()
}

func (s *Store) SourceSummary(ctx context.Context, id int64, windowStart, dayAgo time.Time) (SourceSummary, error) {
	row := s.db(ctx).QueryRowContext(ctx, summaryQuery+`
		where s.id = $3
		group by s.id`,
		windowStart, dayAgo, id)
	summary, err := scanSummary(row)
	if isNoRows(err) {
		return summary, ingest.ErrNotFound
	}

	return summary, err
}

const itemSummaryColumns = `id, title, url, state, published_at, created_at, updated_at, reading_minutes, duplicate_of,
	error, tdm_reserved, coalesce(failed_step, '')`

// SetShowImages turns a source's pictures on or off; false without such a
// source.
func (s *Store) SetShowImages(ctx context.Context, id int64, show bool) (bool, error) {
	n, err := s.exec(ctx, `update sources set show_images = $2, updated_at = $3 where id = $1`, id, show, s.now(ctx))

	return n == 1, err
}

// ShowImages is source id's pictures switch; found is false without the
// source.
func (s *Store) ShowImages(ctx context.Context, id int64) (show, found bool, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `select show_images from sources where id = $1`, id).Scan(&show)
	if isNoRows(err) {
		return false, false, nil
	}

	return show, err == nil, err
}

// LatestItems lists a source's newest items.
func (s *Store) LatestItems(ctx context.Context, sourceID int64, limit int) ([]ItemSummary, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select `+itemSummaryColumns+`
		from items
		where source_id = $1
		order by created_at desc, id desc
		limit $2`,
		sourceID, limit)
	if err != nil {
		return nil, err
	}

	return scanItemSummaries(rows)
}

// FailedItems lists a page of a source's failed items, newest first, and
// how many it has in all.
func (s *Store) FailedItems(ctx context.Context, sourceID int64, limit, offset int) ([]ItemSummary, int, error) {
	var total int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from items where source_id = $1 and state = 'failed'`,
		sourceID).Scan(&total)
	if err != nil || total == 0 {
		return []ItemSummary{}, total, err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select `+itemSummaryColumns+`
		from items
		where source_id = $1 and state = 'failed'
		order by updated_at desc, id desc
		limit $2 offset $3`,
		sourceID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	items, err := scanItemSummaries(rows)

	return items, total, err
}

func scanItemSummaries(rows *sql.Rows) ([]ItemSummary, error) {
	defer rows.Close()

	items := []ItemSummary{}
	for rows.Next() {
		var (
			item                ItemSummary
			title, errMsg       sql.NullString
			publishedAt         sql.NullTime
			readingMinutes, dup sql.NullInt64
		)
		err := rows.Scan(&item.ID, &title, &item.URL, &item.State, &publishedAt, &item.CreatedAt, &item.UpdatedAt,
			&readingMinutes, &dup, &errMsg, &item.TDMReserved, &item.FailedStep)
		if err != nil {
			return nil, err
		}
		item.Title = nullString(title)
		item.PublishedAt = nullTime(publishedAt)
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		item.ReadingMinutes = int(readingMinutes.Int64)
		item.DuplicateOf = nullInt(dup)
		item.Error = nullString(errMsg)
		items = append(items, item)
	}

	return items, rows.Err()
}

func scanSummary(row scanner) (SourceSummary, error) {
	var (
		s                                   SourceSummary
		title, siteURL, language, lastError sql.NullString
		lastFetchedAt, nextFetchAt, tdmAt   sql.NullTime
		interval                            sql.NullInt64
	)
	err := row.Scan(&s.ID, &title, &s.URL, &siteURL, &s.Kind, &language, &s.Health, &lastFetchedAt,
		&lastError, &nextFetchAt, &interval, &s.ConsecutiveFailures,
		&s.ItemsInWindow, &s.ItemsLast24h, &s.ItemsReady, &s.ItemsFailed, &s.ItemsDuplicate, &s.ItemsSkipped, &s.ItemsPending,
		&tdmAt, &s.TDMPolicy, &s.ItemsReserved, &s.ShowImages, &s.ImagesReady, &s.ImagesFailed)
	if err != nil {
		return s, err
	}

	s.Title = nullString(title)
	s.SiteURL = nullString(siteURL)
	s.Language = nullString(language)
	s.LastFetchedAt = nullTime(lastFetchedAt)
	s.LastError = nullString(lastError)
	s.NextFetchAt = nullTime(nextFetchAt)
	s.FetchIntervalSecs = interval.Int64
	s.TDMReservedAt = nullTime(tdmAt)

	return s, nil
}
