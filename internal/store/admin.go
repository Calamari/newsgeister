package store

import (
	"context"
	"database/sql"
	"time"

	"app/internal/domain"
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
	Category            string     `json:"category"`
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
	// Readers counts the people subscribed to the source who haven't
	// paused it, PausedReaders those who have. Admins see the exact
	// counts; the catalogue doesn't (minReaders).
	Readers       int64 `json:"readers"`
	PausedReaders int64 `json:"pausedReaders"`
	// FailedItems counts all the source's failed items that can run
	// again, also those older than the window: what "Retry failed" runs.
	FailedItems int64 `json:"failedItems"`
	// IsDigest marks a source whose entries are newsletter issues that
	// expanders turn into their linked articles (ADR 0012); ItemsExpanded
	// counts the window's issues that were.
	IsDigest      bool  `json:"isDigest"`
	ItemsExpanded int64 `json:"itemsExpanded"`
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

// runsAgain picks the failed items whose step RunFailedItemAgain can run
// again.
const runsAgain = `(failed_step is null or failed_step = 'enrichment')`

const summaryQuery = `
	select s.id, s.title, s.url, s.site_url, s.kind, coalesce(s.category, ''), s.language, s.health, s.last_fetched_at,
		s.last_error, s.next_fetch_at, s.fetch_interval_seconds, s.consecutive_failures,
		count(i.id),
		count(i.id) filter (where i.created_at >= $2),
		count(i.id) filter (where i.state = 'ready'),
		count(i.id) filter (where i.state = 'failed'),
		count(i.id) filter (where i.state = 'duplicate'),
		count(i.id) filter (where i.state = 'skipped'),
		count(i.id) filter (where i.state in ('discovered', 'fetched', 'extracted', 'enriched')),
		s.tdm_reserved_at, coalesce(s.tdm_policy, ''), count(i.id) filter (where i.tdm_reserved),
		s.show_images, count(im.item_id) filter (where im.status = 'ready'), count(im.item_id) filter (where im.status = 'failed'),
		r.active, r.paused,
		(select count(*) from items f where f.source_id = s.id and f.state = 'failed' and ` + runsAgain + `),
		s.is_digest, count(i.id) filter (where i.state = 'expanded')
	from sources s
	cross join lateral (select count(*) filter (where not paused) as active, count(*) filter (where paused) as paused
		from subscriptions where source_id = s.id) r
	left join items i on i.source_id = s.id and i.created_at >= $1
	left join item_images im on im.item_id = i.id`

// SourceSummaries lists every source with the counts of its items created
// since windowStart, and of those since dayAgo.
func (s *Store) SourceSummaries(ctx context.Context, windowStart, dayAgo time.Time) ([]SourceSummary, error) {
	rows, err := s.db(ctx).QueryContext(ctx, summaryQuery+`
		group by s.id, r.active, r.paused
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
		group by s.id, r.active, r.paused`,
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

// SetCategory sets a source's category, "" for none; false without such a
// source.
func (s *Store) SetCategory(ctx context.Context, id int64, category domain.SourceCategory) (bool, error) {
	n, err := s.exec(ctx, `update sources set category = nullif($2, ''), updated_at = $3 where id = $1`,
		id, string(category), s.now(ctx))

	return n == 1, err
}

// SetDigest marks a source as a digest or not; false without such a
// source.
func (s *Store) SetDigest(ctx context.Context, id int64, digest bool) (bool, error) {
	n, err := s.exec(ctx, `update sources set is_digest = $2, updated_at = $3 where id = $1`, id, digest, s.now(ctx))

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

// DeleteSource deletes source id with its items and everything that
// hangs on those by the foreign keys' cascades: subscriptions, the readers'
// daily stats of the source, enrichments, scores, labels, votes, saves,
// recommendations, eval samples and flags. Model calls, agent conversations
// and eval entries keep their rows without the item; duplicates of its
// items in other sources keep state duplicate without a pointer. Reading
// events and picture records stay behind without a match; the privacy prune
// and the picture purge remove them in their time.
//
// It returns false without such a source, and the people who were
// subscribed, whose cached streams are now stale. Run it in a transaction:
// the source's row is locked first, so that the fetcher can't add an item
// while it runs.
func (s *Store) DeleteSource(ctx context.Context, id int64) (found bool, readers []int64, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `select true from sources where id = $1 for update`, id).Scan(&found)
	if isNoRows(err) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `delete from subscriptions where source_id = $1 returning user_id`, id)
	if err != nil {
		return false, nil, err
	}
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			rows.Close()
			return false, nil, err
		}
		readers = append(readers, userID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, nil, err
	}
	if _, err := s.exec(ctx, `delete from items where source_id = $1`, id); err != nil {
		return false, nil, err
	}
	_, err = s.exec(ctx, `delete from sources where id = $1`, id)

	return true, readers, err
}

// FailedItemIDs lists up to limit failed items of the sources ids that
// can be run again (RunFailedItemAgain), most recently failed first.
func (s *Store) FailedItemIDs(ctx context.Context, sourceIDs []int64, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id from items
		where source_id = any($1::bigint[]) and state = 'failed' and `+runsAgain+`
		order by updated_at desc, id desc
		limit $2`,
		sourceIDs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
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
	err := row.Scan(&s.ID, &title, &s.URL, &siteURL, &s.Kind, &s.Category, &language, &s.Health, &lastFetchedAt,
		&lastError, &nextFetchAt, &interval, &s.ConsecutiveFailures,
		&s.ItemsInWindow, &s.ItemsLast24h, &s.ItemsReady, &s.ItemsFailed, &s.ItemsDuplicate, &s.ItemsSkipped, &s.ItemsPending,
		&tdmAt, &s.TDMPolicy, &s.ItemsReserved, &s.ShowImages, &s.ImagesReady, &s.ImagesFailed,
		&s.Readers, &s.PausedReaders, &s.FailedItems, &s.IsDigest, &s.ItemsExpanded)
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
