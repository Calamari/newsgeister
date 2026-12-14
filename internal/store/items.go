package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"app/internal/domain"
	"app/internal/ingest"
)

const itemColumns = `id, source_id, url, canonical_url, guid, title, author, published_at, image_url,
	language, state, simhash, cluster_id, duplicate_of, reading_minutes, fetched_at, fetched_url,
	content_type, feed_content, content_origin, error, created_at, parent_item_id`

// InsertItems inserts each entry as a discovered item unless the source
// already has its URL or canonical URL.
func (s *Store) InsertItems(ctx context.Context, sourceID int64, entries []ingest.Entry, now time.Time) ([]int64, error) {
	var ids []int64
	for _, e := range entries {
		var id int64
		err := s.db(ctx).QueryRowContext(ctx, `
			insert into items (source_id, url, canonical_url, guid, title, author, published_at,
				image_url, language, feed_content, state, created_at, updated_at,
				parent_item_id, digest_section, digest_position)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'discovered', $11, $11, $12, $13, $14)
			on conflict do nothing
			returning id`,
			sourceID, e.URL, e.CanonicalURL, text(e.GUID), text(domain.CleanLine(e.Title)), text(domain.CleanLine(e.Author)), e.PublishedAt,
			text(e.ImageURL), text(e.Language), text(domain.CleanText(e.Content)), now,
			parentArg(e.Parent), text(e.Section), positionArg(e.Position),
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

// TouchItem records that a job is working on the item, so the sweeper
// leaves it alone.
func (s *Store) TouchItem(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `update items set updated_at = $2 where id = $1`, id, s.now(ctx))

	return err
}

// StuckItems claims up to limit unfinished items that no job has touched
// since before, or since enrichBefore for items that passed dedup and wait
// for enrichment: their job was lost (a push after a commit can fail). It
// touches them, so that the next sweep doesn't claim them again while their
// new job waits in the queue.
func (s *Store) StuckItems(ctx context.Context, before, enrichBefore time.Time, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		update items set updated_at = $3
		where id in (
			select id from items
			where ((state in ('discovered', 'fetched') or (state = 'extracted' and cluster_id is null)) and updated_at < $1)
				or ((state = 'enriched' or (state = 'extracted' and cluster_id is not null)) and updated_at < $2)
			order by id
			limit $4
			for update skip locked
		)
		returning id`,
		before, enrichBefore, s.now(ctx), limit)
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

func (s *Store) MarkFetched(ctx context.Context, id int64, fetchedAt time.Time, finalURL, contentType string) error {
	_, err := s.exec(ctx, `
		update items set state = 'fetched', fetched_at = $2, fetched_url = $3, content_type = $4,
			error = null, updated_at = $5
		where id = $1 and state = 'discovered'`,
		id, fetchedAt, text(finalURL), text(contentType), s.now(ctx))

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
		content.ItemID, domain.CleanText(content.Text), domain.CleanText(content.HTML), content.ExtractedAt, content.ExtractorVersion)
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
			content_origin = $10, error = null, updated_at = $11
		where id = $1`,
		item.ID, text(item.CanonicalURL), simhash, item.ReadingMinutes,
		text(domain.CleanLine(item.Title)), text(domain.CleanLine(item.Author)), text(item.ImageURL), text(item.Language), item.PublishedAt,
		text(item.ContentOrigin), s.now(ctx))

	return err
}

// ItemWithCanonicalURL skips failed items: a page that failed once (a 404
// while it was being published) mustn't swallow a later link to it.
func (s *Store) ItemWithCanonicalURL(ctx context.Context, sourceID int64, canonicalURL string, exceptID int64) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		select id from items
		where source_id = $1 and canonical_url = $2 and id <> $3 and state <> 'failed'
		order by id limit 1`,
		sourceID, canonicalURL, exceptID,
	).Scan(&id)
	if isNoRows(err) {
		return 0, ingest.ErrNotFound
	}

	return id, err
}

// bandLock is the first key of the advisory locks on simhash bands; band k
// locks (bandLock+k, value).
const bandLock = 0x53480000

// LockSimhash takes, until the end of the transaction, a lock on each band of
// hash. Near-copies (up to 3 bits apart) share a band, so their dedup runs one
// after the other and the second sees the first as ready. Locks are taken in
// a fixed order, so two transactions can't wait for each other. Beyond 3 bits
// bands don't help, and one lock serialises all dedup.
func (s *Store) LockSimhash(ctx context.Context, hash uint64, maxDistance int) error {
	if maxDistance > 3 {
		_, err := s.exec(ctx, `select pg_advisory_xact_lock($1, 0)`, bandLock+4)
		return err
	}

	for band := range 4 {
		value := int32(hash >> (48 - 16*band) & 0xffff)
		if _, err := s.exec(ctx, `select pg_advisory_xact_lock($1, $2)`, bandLock+band, value); err != nil {
			return err
		}
	}

	return nil
}

// NearDuplicate finds an item of the window that passed dedup (it is
// enriched or ready, or extracted with a cluster) whose simhash is at most
// maxDistance bits away. Up to 3 bits, two such hashes share one of four
// 16-bit bands, so the band indexes find the few candidates; the
// materialized CTE keeps the planner from walking the primary key for
// "order by id limit 1" instead. Beyond 3 bits it compares every item of the
// window.
func (s *Store) NearDuplicate(ctx context.Context, item domain.Item, since time.Time, maxDistance int) (int64, error) {
	if item.Simhash == nil {
		return 0, ingest.ErrNotFound
	}

	hash := int64(*item.Simhash)
	candidates := `
		select id, simhash from items
		where (simhash_band0 = ($2::bigint >> 48) & 65535 or simhash_band1 = ($2::bigint >> 32) & 65535
			or simhash_band2 = ($2::bigint >> 16) & 65535 or simhash_band3 = $2::bigint & 65535)
			and created_at >= $3 and ` + passedDedup + ` and id <> $1`
	if maxDistance > 3 {
		candidates = `
		select id, simhash from items
		where simhash is not null and created_at >= $3 and ` + passedDedup + ` and id <> $1`
	}

	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		with candidates as materialized (`+candidates+`)
		select id from candidates
		where bit_count((simhash # $2::bigint)::bit(64)) <= $4
		order by id
		limit 1`,
		item.ID, hash, since, maxDistance,
	).Scan(&id)
	if isNoRows(err) {
		return 0, ingest.ErrNotFound
	}

	return id, err
}

// passedDedup matches the items that dedup let through.
const passedDedup = `(state in ('ready', 'enriched') or (state = 'extracted' and cluster_id is not null))`

func (s *Store) MarkUnique(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `
		update items set cluster_id = coalesce(cluster_id, id), error = null, updated_at = $2
		where id = $1`,
		id, s.now(ctx))

	return err
}

// MarkReady makes the item ready, with its match words.
func (s *Store) MarkReady(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `
		update items set state = 'ready', cluster_id = coalesce(cluster_id, id), error = null, updated_at = $2, ready_at = $2
		where id = $1 and state in ('extracted', 'enriched')`,
		id, s.now(ctx))
	if err != nil {
		return err
	}

	return s.RefreshMatchWords(ctx, id)
}

// RefreshMatchWords works out the items' match words (domain.MatchWords)
// from their titles and summaries, which topics and rules match.
func (s *Store) RefreshMatchWords(ctx context.Context, ids ...int64) error {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, coalesce(i.title, ''),
			coalesce((select string_agg(su.what, chr(31) order by su.language) from item_summaries su where su.item_id = i.id), '')
		from items i where i.id = any($1::bigint[])`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	var words []string
	var found []int64
	for rows.Next() {
		var id int64
		var title, whats string
		if err := rows.Scan(&id, &title, &whats); err != nil {
			return err
		}
		found = append(found, id)
		words = append(words, domain.MatchWords(title, strings.Split(whats, "\x1f")...))
	}
	if err := rows.Err(); err != nil || len(found) == 0 {
		return err
	}
	_, err = s.exec(ctx, `
		update items i set match_words = u.words
		from unnest($1::bigint[], $2::text[]) as u(id, words) where i.id = u.id`, found, words)

	return err
}

func (s *Store) MarkSkipped(ctx context.Context, id int64, reason string) error {
	_, err := s.exec(ctx, `
		update items set state = 'skipped', error = $2, updated_at = $3
		where id = $1 and state not in ('ready', 'duplicate')`,
		id, reason, s.now(ctx))

	return err
}

// MarkDuplicate joins the cluster of the original: its cluster_id, or the
// original itself while it has none yet. Items that had joined this item's
// cluster move along, so clusters don't split into chains.
func (s *Store) MarkDuplicate(ctx context.Context, id, originalID int64) error {
	_, err := s.exec(ctx, `
		with root as (select coalesce(cluster_id, id) as id from items where id = $2)
		update items set state = 'duplicate', duplicate_of = $2, cluster_id = (select id from root),
			error = null, updated_at = $3
		where id = $1`,
		id, originalID, s.now(ctx))
	if err != nil {
		return err
	}

	_, err = s.exec(ctx, `
		update items set cluster_id = (select cluster_id from items where id = $1), updated_at = $2
		where cluster_id = $1 and id <> $1`,
		id, s.now(ctx))

	return err
}

// MarkFailed fails an item that hasn't finished; a ready, duplicate or
// skipped item keeps its state.
func (s *Store) MarkFailed(ctx context.Context, id int64, message string) error {
	_, err := s.exec(ctx, `
		update items set state = 'failed', error = $2, updated_at = $3
		where id = $1 and state not in ('ready', 'duplicate', 'skipped', 'expanded')`,
		id, message, s.now(ctx))

	return err
}

// MarkEnrichmentFailed fails an item whose enrichment ran out of retries,
// marked so that `scoring:backfill --failed` can run it again.
func (s *Store) MarkEnrichmentFailed(ctx context.Context, id int64, message string) error {
	_, err := s.exec(ctx, `
		update items set state = 'failed', failed_step = 'enrichment', error = $2, updated_at = $3
		where id = $1 and state in ('extracted', 'enriched')`,
		id, message, s.now(ctx))

	return err
}

// RetryFailedEnrichments puts items created since `since` whose enrichment
// failed back to extracted and returns them, for the enrich queue.
func (s *Store) RetryFailedEnrichments(ctx context.Context, since time.Time, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		update items set state = 'extracted', failed_step = null, error = null, updated_at = $3
		where id in (
			select id from items where state = 'failed' and failed_step = 'enrichment' and created_at >= $1
			order by id limit $2)
		returning id`,
		since, limit, s.now(ctx))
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

func scanItem(row scanner) (domain.Item, error) {
	var (
		item                                         domain.Item
		state                                        string
		canonical, guid, title, author, image, lang  sql.NullString
		fetchedURL, contentType, errMsg              sql.NullString
		feedContent, contentOrigin                   sql.NullString
		publishedAt, fetchedAt                       sql.NullTime
		simhash, clusterID, duplicateOf, readingMins sql.NullInt64
		parent                                       sql.NullInt64
	)
	err := row.Scan(&item.ID, &item.SourceID, &item.URL, &canonical, &guid, &title, &author, &publishedAt,
		&image, &lang, &state, &simhash, &clusterID, &duplicateOf, &readingMins, &fetchedAt, &fetchedURL, &contentType, &feedContent, &contentOrigin, &errMsg, &item.CreatedAt,
		&parent)
	if err != nil {
		return item, err
	}
	item.ParentItemID = nullInt(parent)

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
	item.FetchedURL = nullString(fetchedURL)
	item.ContentType = nullString(contentType)
	item.FeedContent = nullString(feedContent)
	item.ContentOrigin = nullString(contentOrigin)
	item.Error = nullString(errMsg)

	return item, nil
}

// MarkReserved records a text and data mining reservation (ADR 0009): the
// item keeps its title and link and the excerpt as its feed content, its
// stored text goes, and it moves to extracted; the source shows since when
// it reserves.
func (s *Store) MarkReserved(ctx context.Context, id int64, excerpt, policy string, at time.Time) error {
	if _, err := s.exec(ctx, `delete from item_contents where item_id = $1`, id); err != nil {
		return err
	}
	var sourceID int64
	err := s.db(ctx).QueryRowContext(ctx, `
		update items set state = 'extracted', tdm_reserved = true, feed_content = $2, simhash = null,
			reading_minutes = null, content_origin = 'feed', fetched_at = null, fetched_url = null, error = null, updated_at = $3
		where id = $1 returning source_id`, id, text(excerpt), at.UTC()).Scan(&sourceID)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `update sources set tdm_reserved_at = coalesce(tdm_reserved_at, $2), tdm_policy = coalesce($3, tdm_policy)
		where id = $1`, sourceID, at.UTC(), text(policy))

	return err
}

// The steps a failed item can be run again from: its enrichment, or the
// ingest steps before it (fetch, extract, dedup).
const (
	StepEnrichment = "enrichment"
	StepFetch      = "fetch"
)

var (
	// ErrItemNotFailed is an item that is not failed: there is nothing to
	// run again.
	ErrItemNotFailed = errors.New("the item has not failed")
	// ErrFailedElsewhere is an item that failed at a step that can't be
	// run again from here.
	ErrFailedElsewhere = errors.New("the item failed at a step that can't be run again")
)

// FailedItem is what RunFailedItemAgain found: the step it is run again
// from, or, when it isn't, the item's state and step.
type FailedItem struct {
	ID         int64
	State      string
	FailedStep string
	Error      string
	// Step is StepEnrichment or StepFetch once the item is set to run
	// again.
	Step string
}

// RunFailedItemAgain puts a failed item back to the state its failed step
// starts from, keeping what was already stored, and says which step that
// is; the caller queues the step's job in the same transaction. An item
// whose enrichment failed goes back to extracted. One that failed before
// (failed_step is empty: a fetch, extraction or dedup error) goes back to
// extracted when its text is stored, to fetched when its page is, else to
// discovered; ingest then continues from there as after a crash. It
// returns ingest.ErrNotFound, ErrItemNotFailed or ErrFailedElsewhere with
// what it found otherwise.
func (s *Store) RunFailedItemAgain(ctx context.Context, id int64) (FailedItem, error) {
	item := FailedItem{ID: id}
	err := s.db(ctx).QueryRowContext(ctx, `
		select state, coalesce(failed_step, ''), coalesce(error, '') from items where id = $1 for update`,
		id).Scan(&item.State, &item.FailedStep, &item.Error)
	if isNoRows(err) {
		return item, ingest.ErrNotFound
	}
	if err != nil {
		return item, err
	}
	if item.State != string(domain.StateFailed) {
		return item, ErrItemNotFailed
	}
	switch item.FailedStep {
	case StepEnrichment:
		item.Step = StepEnrichment
	case "":
		item.Step = StepFetch
	default:
		return item, ErrFailedElsewhere
	}

	if _, err = s.exec(ctx, `update items i set `+runAgainSet+` where id = $1`, id, s.now(ctx)); err != nil {
		return item, err
	}

	return item, s.forgetFailedItemJobs(ctx, id)
}

// forgetFailedItemJobs deletes the failed item jobs (itemJobSteps) whose
// payload names item id: the item runs again, so they are done with. The
// payload is read as the queue wrote it; one that doesn't parse, or names
// another item, stays.
func (s *Store) forgetFailedItemJobs(ctx context.Context, id int64) error {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, `+jobName+`, payload from failed_jobs
		where `+jobName+` = any($1::text[]) and payload like $2`,
		slices.Collect(maps.Keys(itemJobSteps)), fmt.Sprintf(`%%"item_id":%d%%`, id))
	if err != nil {
		return err
	}
	var done []int64
	for rows.Next() {
		var rowID int64
		var name, payload string
		if err := rows.Scan(&rowID, &name, &payload); err != nil {
			rows.Close()
			return err
		}
		if itemID, _ := failedItemOf(name, payload); itemID == id {
			done = append(done, rowID)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(done) == 0 {
		return err
	}
	_, err = s.exec(ctx, `delete from failed_jobs where id = any($1::bigint[])`, done)

	return err
}

// runAgainSet puts failed item i ($2 is now) back to the state its failed
// step starts from (RunFailedItemAgain).
const runAgainSet = `state = case
		when i.failed_step = 'enrichment' or exists (select from item_contents c where c.item_id = i.id) then 'extracted'
		when i.fetched_at is not null then 'fetched'
		else 'discovered' end,
	failed_step = null, error = null, updated_at = $2`

// itemJobSteps are the item jobs whose retry from the failed jobs runs
// their item again, with the step each runs.
var itemJobSteps = map[string]string{"items.enrich": StepEnrichment, "items.process": StepFetch}

// failedItemOf is the item a failed item job's payload names and the step
// the job runs, or 0 for any other job.
func failedItemOf(name, payload string) (int64, string) {
	step := itemJobSteps[name]
	if step == "" {
		return 0, ""
	}
	var p struct {
		Data struct {
			ItemID int64 `json:"item_id"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(payload), &p) != nil {
		return 0, ""
	}

	return p.Data.ItemID, step
}
