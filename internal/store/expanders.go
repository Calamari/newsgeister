package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"app/internal/domain"
	"app/internal/ingest"
	"app/internal/ingest/expand"
)

// Expanders (ADR 0012): the pipeline's side first, then the admin's.

func parentArg(id int64) any {
	if id == 0 {
		return nil
	}

	return id
}

func positionArg(n int) any {
	if n == 0 {
		return nil
	}

	return n
}

// int64s binds ids as a bigint[]; pgx encodes a []int64 as an array.
func int64s(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}

	return ids
}

func jsonInt64s(raw []byte) ([]int64, error) {
	ids := []int64{}
	if len(raw) == 0 {
		return ids, nil
	}
	err := json.Unmarshal(raw, &ids)

	return ids, err
}

func (s *Store) ExpandersFor(ctx context.Context, sourceID int64) (ingest.ExpanderSet, error) {
	var set ingest.ExpanderSet
	err := s.db(ctx).QueryRowContext(ctx, `select is_digest from sources where id = $1`, sourceID).Scan(&set.Digest)
	if isNoRows(err) {
		return set, nil
	}
	if err != nil {
		return set, err
	}

	rows, err := s.db(ctx).QueryContext(ctx, `
		select e.id, e.name, e.url_pattern, to_jsonb(e.source_ids), e.input, e.allow_same_site,
			e.active_version_id, v.script, e.health
		from expanders e
		join expander_versions v on v.id = e.active_version_id
		where cardinality(e.source_ids) = 0 or $1 = any(e.source_ids)
		order by e.id`, sourceID)
	if err != nil {
		return set, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			e       domain.Expander
			sources []byte
			version int64
		)
		if err := rows.Scan(&e.ID, &e.Name, &e.URLPattern, &sources, &e.Input, &e.AllowSameSite, &version, &e.Script, &e.Health); err != nil {
			return set, err
		}
		if e.SourceIDs, err = jsonInt64s(sources); err != nil {
			return set, err
		}
		e.VersionID = &version
		set.Expanders = append(set.Expanders, e)
	}

	return set, rows.Err()
}

func (s *Store) SaveExpansion(ctx context.Context, run ingest.Expansion) error {
	dropped, err := json.Marshal(droppedArg(run.Dropped))
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `
		insert into item_expansions (item_id, expander_id, expander_version_id, outcome, kept, new_items,
			dropped, error, steps, duration_ms, ran_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		run.ItemID, run.ExpanderID, run.VersionID, run.Outcome, run.Kept, run.NewItems,
		dropped, text(run.Error), int64(run.Steps), run.Duration.Milliseconds(), run.At)
	if err != nil {
		return err
	}

	_, err = s.exec(ctx, `
		update expanders set
			last_run_at = $2,
			consecutive_failures = case when $3 = 'expanded' then 0 else consecutive_failures + 1 end,
			health = case
				when $3 = 'expanded' then 'ok'
				when consecutive_failures + 1 >= $4 then case when $3 = 'failed' then 'failing' else 'empty' end
				else health end,
			last_error = case when $3 = 'expanded' then null else $5 end,
			updated_at = $2
		where id = $1`,
		run.ExpanderID, run.At, string(run.Outcome), domain.ExpanderFailuresUntilUnhealthy,
		text(cmpOr(run.Error, ingest.ErrExpanderKeptNothing.Error())))

	return err
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func droppedArg(links []expand.Link) []expand.Link {
	if links == nil {
		return []expand.Link{}
	}

	return links
}

func (s *Store) MarkExpanded(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `
		update items set state = 'expanded', error = null, updated_at = $2
		where id = $1 and state in ('discovered', 'fetched')`,
		id, s.now(ctx))

	return err
}

// ExpanderSummary is an expander on the admin's list.
type ExpanderSummary struct {
	ID                  int64      `json:"id"`
	Name                string     `json:"name"`
	URLPattern          string     `json:"urlPattern"`
	SourceIDs           []int64    `json:"sourceIds"`
	Sources             []string   `json:"sources"`
	Input               string     `json:"input"`
	AllowSameSite       bool       `json:"allowSameSite"`
	ActiveVersionID     *int64     `json:"activeVersionId"`
	Health              string     `json:"health"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	LastError           string     `json:"lastError"`
	LastRunAt           *time.Time `json:"lastRunAt"`
	CreatedAt           time.Time  `json:"createdAt"`
	// Kept is what the last runs kept, newest first.
	Kept []int `json:"kept"`
}

const expanderSummaryQuery = `
	select e.id, e.name, e.url_pattern, to_jsonb(e.source_ids), e.input, e.allow_same_site, e.active_version_id,
		e.health, e.consecutive_failures, e.last_error, e.last_run_at, e.created_at,
		coalesce((select jsonb_agg(coalesce(s.title, s.url) order by s.id) from sources s where s.id = any(e.source_ids)), '[]'),
		coalesce((select jsonb_agg(r.kept order by r.id desc) from (
			select id, kept from item_expansions x where x.expander_id = e.id order by id desc limit 10) r), '[]')
	from expanders e`

func scanExpanderSummary(row scanner) (ExpanderSummary, error) {
	var (
		e                      ExpanderSummary
		sourceIDs, names, kept []byte
		lastError              sql.NullString
		lastRun                sql.NullTime
		active                 sql.NullInt64
	)
	err := row.Scan(&e.ID, &e.Name, &e.URLPattern, &sourceIDs, &e.Input, &e.AllowSameSite, &active,
		&e.Health, &e.ConsecutiveFailures, &lastError, &lastRun, &e.CreatedAt, &names, &kept)
	if err != nil {
		return e, err
	}
	if e.SourceIDs, err = jsonInt64s(sourceIDs); err != nil {
		return e, err
	}
	e.Sources, e.Kept = []string{}, []int{}
	if err := json.Unmarshal(names, &e.Sources); err != nil {
		return e, err
	}
	if err := json.Unmarshal(kept, &e.Kept); err != nil {
		return e, err
	}
	e.ActiveVersionID = nullInt(active)
	e.LastError = nullString(lastError)
	e.LastRunAt = nullTime(lastRun)

	return e, nil
}

func (s *Store) ExpanderSummaries(ctx context.Context) ([]ExpanderSummary, error) {
	rows, err := s.db(ctx).QueryContext(ctx, expanderSummaryQuery+` order by lower(e.name), e.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []ExpanderSummary{}
	for rows.Next() {
		e, err := scanExpanderSummary(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, e)
	}

	return list, rows.Err()
}

func (s *Store) ExpanderSummary(ctx context.Context, id int64) (ExpanderSummary, error) {
	e, err := scanExpanderSummary(s.db(ctx).QueryRowContext(ctx, expanderSummaryQuery+` where e.id = $1`, id))
	if isNoRows(err) {
		return e, ingest.ErrNotFound
	}

	return e, err
}

// ExpanderSettings are an expander's fields the admin edits beside its
// script.
type ExpanderSettings struct {
	Name          string
	URLPattern    string
	SourceIDs     []int64
	Input         domain.ExpanderInput
	AllowSameSite bool
}

func (s *Store) CreateExpander(ctx context.Context, settings ExpanderSettings, by *int64) (int64, error) {
	var id int64
	now := s.now(ctx)
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into expanders (name, url_pattern, source_ids, input, allow_same_site, created_by, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $7)
		returning id`,
		settings.Name, settings.URLPattern, int64s(settings.SourceIDs), settings.Input, settings.AllowSameSite, by, now,
	).Scan(&id)

	return id, err
}

// UpdateExpander changes an expander's settings; false without it.
func (s *Store) UpdateExpander(ctx context.Context, id int64, settings ExpanderSettings) (bool, error) {
	n, err := s.exec(ctx, `
		update expanders set name = $2, url_pattern = $3, source_ids = $4, input = $5, allow_same_site = $6, updated_at = $7
		where id = $1`,
		id, settings.Name, settings.URLPattern, int64s(settings.SourceIDs), settings.Input, settings.AllowSameSite, s.now(ctx))

	return n == 1, err
}

// DeleteExpander deletes an expander with its versions, runs' link to it
// and drafts; items it made stay. False without it.
func (s *Store) DeleteExpander(ctx context.Context, id int64) (bool, error) {
	n, err := s.exec(ctx, `delete from expanders where id = $1`, id)

	return n == 1, err
}

// ExpanderVersion is one saved script of an expander.
type ExpanderVersion struct {
	ID         int64      `json:"id"`
	ExpanderID int64      `json:"expanderId"`
	Script     string     `json:"script"`
	Note       string     `json:"note"`
	Origin     string     `json:"origin"`
	KeepsFewer bool       `json:"keepsFewer"`
	TriedAt    *time.Time `json:"triedAt"`
	CreatedBy  string     `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// NewExpanderVersion is a script to save as a version.
type NewExpanderVersion struct {
	ExpanderID int64
	Script     string
	Note       string
	Origin     string
	KeepsFewer bool
	// Tried marks a version whose dry run already ran (the assistant's).
	Tried bool
	By    *int64
}

func (s *Store) AddExpanderVersion(ctx context.Context, v NewExpanderVersion) (int64, error) {
	var id int64
	now := s.now(ctx)
	var tried any
	if v.Tried {
		tried = now
	}
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into expander_versions (expander_id, script, note, origin, keeps_fewer, tried_at, created_by, created_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8)
		returning id`,
		v.ExpanderID, v.Script, text(v.Note), cmpOr(v.Origin, "admin"), v.KeepsFewer, tried, v.By, now,
	).Scan(&id)

	return id, err
}

// ExpanderVersions returns the newest limit versions, and the active one
// when it is older.
func (s *Store) ExpanderVersions(ctx context.Context, expanderID int64, active *int64, limit int) ([]ExpanderVersion, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select v.id, v.expander_id, v.script, coalesce(v.note, ''), v.origin, v.keeps_fewer, v.tried_at,
			coalesce(u.handle, ''), v.created_at
		from expander_versions v
		left join users u on u.id = v.created_by
		where v.expander_id = $1 and (v.id = $3 or v.id in (
			select id from expander_versions where expander_id = $1 order by id desc limit $2))
		order by v.id desc`, expanderID, limit, active)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	versions := []ExpanderVersion{}
	for rows.Next() {
		var (
			v     ExpanderVersion
			tried sql.NullTime
		)
		if err := rows.Scan(&v.ID, &v.ExpanderID, &v.Script, &v.Note, &v.Origin, &v.KeepsFewer, &tried, &v.CreatedBy, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.TriedAt = nullTime(tried)
		versions = append(versions, v)
	}

	return versions, rows.Err()
}

func (s *Store) ExpanderVersion(ctx context.Context, expanderID, versionID int64) (ExpanderVersion, error) {
	var (
		v     ExpanderVersion
		tried sql.NullTime
	)
	err := s.db(ctx).QueryRowContext(ctx, `
		select v.id, v.expander_id, v.script, coalesce(v.note, ''), v.origin, v.keeps_fewer, v.tried_at,
			coalesce(u.handle, ''), v.created_at
		from expander_versions v
		left join users u on u.id = v.created_by
		where v.expander_id = $1 and v.id = $2`, expanderID, versionID,
	).Scan(&v.ID, &v.ExpanderID, &v.Script, &v.Note, &v.Origin, &v.KeepsFewer, &tried, &v.CreatedBy, &v.CreatedAt)
	if isNoRows(err) {
		return v, ingest.ErrNotFound
	}
	v.TriedAt = nullTime(tried)

	return v, err
}

// MarkVersionTried records that a version ran in a dry run.
func (s *Store) MarkVersionTried(ctx context.Context, versionID int64) error {
	_, err := s.exec(ctx, `update expander_versions set tried_at = $2 where id = $1`, versionID, s.now(ctx))

	return err
}

// ErrVersionNotTried is a version switched on before any dry run of it.
var ErrVersionNotTried = errors.New("run the version on a stored page first")

// ActivateExpanderVersion switches a tried version on; its expander starts
// over as healthy.
func (s *Store) ActivateExpanderVersion(ctx context.Context, expanderID, versionID int64) error {
	v, err := s.ExpanderVersion(ctx, expanderID, versionID)
	if err != nil {
		return err
	}
	if v.TriedAt == nil {
		return ErrVersionNotTried
	}
	_, err = s.exec(ctx, `
		update expanders set active_version_id = $2, health = 'ok', consecutive_failures = 0, last_error = null, updated_at = $3
		where id = $1`, expanderID, versionID, s.now(ctx))

	return err
}

// ExpansionRun is a run of an expander on a digest item, for the admin.
type ExpansionRun struct {
	ID          int64         `json:"id"`
	ItemID      int64         `json:"itemId"`
	ItemTitle   string        `json:"itemTitle"`
	ItemURL     string        `json:"itemUrl"`
	ItemState   string        `json:"itemState"`
	SourceID    int64         `json:"sourceId"`
	SourceTitle string        `json:"sourceTitle"`
	ExpanderID  *int64        `json:"expanderId"`
	Expander    string        `json:"expander"`
	VersionID   *int64        `json:"versionId"`
	Outcome     string        `json:"outcome"`
	Kept        int           `json:"kept"`
	NewItems    int           `json:"newItems"`
	Dropped     []expand.Link `json:"dropped"`
	Error       string        `json:"error"`
	Steps       int64         `json:"steps"`
	DurationMS  int           `json:"durationMs"`
	RanAt       time.Time     `json:"ranAt"`
}

const expansionRunColumns = `x.id, x.item_id, coalesce(i.title, ''), i.url, i.state, i.source_id,
	coalesce(s.title, s.url), x.expander_id, coalesce(e.name, ''), x.expander_version_id, x.outcome, x.kept,
	x.new_items, x.dropped, coalesce(x.error, ''), x.steps, x.duration_ms, x.ran_at`

const expansionRunFrom = ` from item_expansions x
	join items i on i.id = x.item_id
	join sources s on s.id = i.source_id
	left join expanders e on e.id = x.expander_id`

func scanExpansionRuns(rows *sql.Rows) ([]ExpansionRun, error) {
	defer rows.Close()
	runs := []ExpansionRun{}
	for rows.Next() {
		var (
			r                 ExpansionRun
			dropped           []byte
			expander, version sql.NullInt64
		)
		err := rows.Scan(&r.ID, &r.ItemID, &r.ItemTitle, &r.ItemURL, &r.ItemState, &r.SourceID, &r.SourceTitle,
			&expander, &r.Expander, &version, &r.Outcome, &r.Kept, &r.NewItems, &dropped, &r.Error, &r.Steps,
			&r.DurationMS, &r.RanAt)
		if err != nil {
			return nil, err
		}
		r.ExpanderID, r.VersionID = nullInt(expander), nullInt(version)
		r.Dropped = []expand.Link{}
		if err := json.Unmarshal(dropped, &r.Dropped); err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}

	return runs, rows.Err()
}

// ExpansionRuns lists an expander's runs, newest first, and their count.
func (s *Store) ExpansionRuns(ctx context.Context, expanderID int64, limit, offset int) ([]ExpansionRun, int, error) {
	var total int
	if err := s.db(ctx).QueryRowContext(ctx, `select count(*) from item_expansions where expander_id = $1`, expanderID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `select `+expansionRunColumns+expansionRunFrom+`
		where x.expander_id = $1 order by x.id desc limit $2 offset $3`, expanderID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	runs, err := scanExpansionRuns(rows)

	return runs, total, err
}

// SourceExpansionRuns lists the latest runs on a source's items.
func (s *Store) SourceExpansionRuns(ctx context.Context, sourceID int64, limit int) ([]ExpansionRun, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select `+expansionRunColumns+expansionRunFrom+`
		where i.source_id = $1 order by x.id desc limit $2`, sourceID, limit)
	if err != nil {
		return nil, err
	}

	return scanExpansionRuns(rows)
}

// ExpandedLink is an item a digest item became.
type ExpandedLink struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	State    string `json:"state"`
	Section  string `json:"section"`
	Position int    `json:"position"`
}

// ExpandedLinks lists the items digest item parent became, in its order.
func (s *Store) ExpandedLinks(ctx context.Context, parent int64) ([]ExpandedLink, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, coalesce(title, ''), url, state, coalesce(digest_section, ''), coalesce(digest_position, 0)
		from items where parent_item_id = $1
		order by digest_position nulls last, id`, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	links := []ExpandedLink{}
	for rows.Next() {
		var l ExpandedLink
		if err := rows.Scan(&l.ID, &l.Title, &l.URL, &l.State, &l.Section, &l.Position); err != nil {
			return nil, err
		}
		links = append(links, l)
	}

	return links, rows.Err()
}

// StoredPage is a digest item whose fetched page is still stored, for dry
// runs, the assistant and running failed digests again.
type StoredPage struct {
	ItemID      int64      `json:"itemId"`
	SourceID    int64      `json:"sourceId"`
	SourceTitle string     `json:"sourceTitle"`
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	FetchedURL  string     `json:"fetchedUrl"`
	ContentType string     `json:"-"`
	FeedContent string     `json:"-"`
	State       string     `json:"state"`
	FetchedAt   *time.Time `json:"fetchedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	Error       string     `json:"error"`
	TDMReserved bool       `json:"tdmReserved"`
}

// DigestPages lists up to limit recent items created since since that
// could be digest issues for an expander limited to sourceIDs (any source
// when empty): items of those sources, or of digest sources, or items
// that were expanded or ran an expander. failedOnly keeps the failed
// ones. The caller matches them against the expander's pattern.
func (s *Store) DigestPages(ctx context.Context, sourceIDs []int64, since time.Time, failedOnly bool, limit int) ([]StoredPage, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, i.source_id, coalesce(s.title, s.url), coalesce(i.title, ''), i.url, coalesce(i.fetched_url, ''),
			coalesce(i.content_type, ''), coalesce(i.feed_content, ''), i.state, i.fetched_at, i.created_at,
			coalesce(i.error, ''), i.tdm_reserved
		from items i
		join sources s on s.id = i.source_id
		where i.created_at >= $2
			and i.parent_item_id is null
			and (not $3 or i.state = 'failed')
			and (case when cardinality($1::bigint[]) > 0 then i.source_id = any($1)
				else s.is_digest or i.state = 'expanded' or exists (select 1 from item_expansions x where x.item_id = i.id) end)
		order by i.id desc
		limit $4`, int64s(sourceIDs), since, failedOnly, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	pages := []StoredPage{}
	for rows.Next() {
		var (
			p       StoredPage
			fetched sql.NullTime
		)
		err := rows.Scan(&p.ItemID, &p.SourceID, &p.SourceTitle, &p.Title, &p.URL, &p.FetchedURL, &p.ContentType,
			&p.FeedContent, &p.State, &fetched, &p.CreatedAt, &p.Error, &p.TDMReserved)
		if err != nil {
			return nil, err
		}
		p.FetchedAt = nullTime(fetched)
		pages = append(pages, p)
	}

	return pages, rows.Err()
}

// DigestPage is one item as a StoredPage.
func (s *Store) DigestPage(ctx context.Context, itemID int64) (StoredPage, error) {
	var (
		p       StoredPage
		fetched sql.NullTime
	)
	err := s.db(ctx).QueryRowContext(ctx, `
		select i.id, i.source_id, coalesce(s.title, s.url), coalesce(i.title, ''), i.url, coalesce(i.fetched_url, ''),
			coalesce(i.content_type, ''), coalesce(i.feed_content, ''), i.state, i.fetched_at, i.created_at,
			coalesce(i.error, ''), i.tdm_reserved
		from items i join sources s on s.id = i.source_id
		where i.id = $1`, itemID,
	).Scan(&p.ItemID, &p.SourceID, &p.SourceTitle, &p.Title, &p.URL, &p.FetchedURL, &p.ContentType,
		&p.FeedContent, &p.State, &fetched, &p.CreatedAt, &p.Error, &p.TDMReserved)
	if isNoRows(err) {
		return p, ingest.ErrNotFound
	}
	p.FetchedAt = nullTime(fetched)

	return p, err
}

// GoodExpansion is a run that expanded a digest item, with the canonical
// URLs of the items it became: the assistant's regression check.
type GoodExpansion struct {
	ItemID int64
	Kept   []string
}

// GoodExpansions returns the expander's latest limit runs that expanded an
// item.
func (s *Store) GoodExpansions(ctx context.Context, expanderID int64, limit int) ([]GoodExpansion, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select r.item_id, coalesce((select jsonb_agg(c.canonical_url order by c.id) from items c
			where c.parent_item_id = r.item_id and c.canonical_url is not null), '[]')
		from (
			select distinct on (item_id) item_id, id from item_expansions
			where expander_id = $1 and outcome = 'expanded'
			order by item_id, id desc
		) r
		order by r.id desc
		limit $2`, expanderID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var good []GoodExpansion
	for rows.Next() {
		var (
			g    GoodExpansion
			kept []byte
		)
		if err := rows.Scan(&g.ItemID, &kept); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(kept, &g.Kept); err != nil {
			return nil, err
		}
		good = append(good, g)
	}

	return good, rows.Err()
}

// KnownURLs reports which of the canonical URLs source already has an item
// for.
func (s *Store) KnownURLs(ctx context.Context, sourceID int64, canonical []string) (map[string]bool, error) {
	known := map[string]bool{}
	if len(canonical) == 0 {
		return known, nil
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select canonical_url from items
		where source_id = $1 and canonical_url = any($2)`,
		sourceID, canonical)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		known[u] = true
	}

	return known, rows.Err()
}

// ExpanderDraft is a request to the assistant.
type ExpanderDraft struct {
	ID            int64     `json:"id"`
	ExpanderID    int64     `json:"expanderId"`
	Kind          string    `json:"kind"`
	Instruction   string    `json:"instruction"`
	ItemIDs       []int64   `json:"itemIds"`
	BaseVersionID *int64    `json:"baseVersionId"`
	Status        string    `json:"status"`
	VersionID     *int64    `json:"versionId"`
	Rounds        int       `json:"rounds"`
	Error         string    `json:"error"`
	RequestedBy   string    `json:"requestedBy"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// NewExpanderDraft is a request to save.
type NewExpanderDraft struct {
	ExpanderID    int64
	Kind          string
	Instruction   string
	ItemIDs       []int64
	BaseVersionID *int64
	By            int64
}

func (s *Store) CreateExpanderDraft(ctx context.Context, d NewExpanderDraft) (int64, error) {
	var id int64
	now := s.now(ctx)
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into expander_drafts (expander_id, kind, instruction, item_ids, base_version_id, requested_by, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $7)
		on conflict (expander_id) where status = 'pending' do nothing
		returning id`,
		d.ExpanderID, d.Kind, d.Instruction, int64s(d.ItemIDs), d.BaseVersionID, d.By, now,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrDraftPending
	}

	return id, err
}

// ErrDraftPending is a draft asked for while the assistant still writes
// the expander's last one.
var ErrDraftPending = errors.New("the assistant is still writing the last draft")

const draftColumns = `d.id, d.expander_id, d.kind, d.instruction, to_jsonb(d.item_ids), d.base_version_id, d.status,
	d.version_id, d.rounds, coalesce(d.error, ''), coalesce(u.handle, ''), d.created_at, d.updated_at`

func scanDraft(row scanner) (ExpanderDraft, error) {
	var (
		d             ExpanderDraft
		items         []byte
		base, version sql.NullInt64
	)
	err := row.Scan(&d.ID, &d.ExpanderID, &d.Kind, &d.Instruction, &items, &base, &d.Status, &version, &d.Rounds,
		&d.Error, &d.RequestedBy, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return d, err
	}
	d.BaseVersionID, d.VersionID = nullInt(base), nullInt(version)
	d.ItemIDs, err = jsonInt64s(items)

	return d, err
}

func (s *Store) ExpanderDraft(ctx context.Context, id int64) (ExpanderDraft, error) {
	d, err := scanDraft(s.db(ctx).QueryRowContext(ctx, `select `+draftColumns+`
		from expander_drafts d left join users u on u.id = d.requested_by where d.id = $1`, id))
	if isNoRows(err) {
		return d, ingest.ErrNotFound
	}

	return d, err
}

// ExpanderDrafts lists an expander's latest drafts.
func (s *Store) ExpanderDrafts(ctx context.Context, expanderID int64, limit int) ([]ExpanderDraft, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select `+draftColumns+`
		from expander_drafts d left join users u on u.id = d.requested_by
		where d.expander_id = $1 order by d.id desc limit $2`, expanderID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	drafts := []ExpanderDraft{}
	for rows.Next() {
		d, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}
		drafts = append(drafts, d)
	}

	return drafts, rows.Err()
}

// PendingExpanderDraft reports whether an expander has a draft being
// written.
func (s *Store) PendingExpanderDraft(ctx context.Context, expanderID int64) (bool, error) {
	var pending bool
	err := s.db(ctx).QueryRowContext(ctx, `select exists (select 1 from expander_drafts where expander_id = $1 and status = 'pending')`, expanderID).Scan(&pending)

	return pending, err
}

// ExpanderDraftsSince counts the drafts an admin asked for since since.
func (s *Store) ExpanderDraftsSince(ctx context.Context, userID int64, since time.Time) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from expander_drafts where requested_by = $1 and created_at >= $2`, userID, since).Scan(&n)

	return n, err
}

// FinishExpanderDraft records the version the assistant wrote.
func (s *Store) FinishExpanderDraft(ctx context.Context, id, versionID int64, rounds int) error {
	_, err := s.exec(ctx, `update expander_drafts set status = 'done', version_id = $2, rounds = $3, error = null, updated_at = $4
		where id = $1`, id, versionID, rounds, s.now(ctx))

	return err
}

// FailExpanderDraft records why the assistant gave no usable script.
func (s *Store) FailExpanderDraft(ctx context.Context, id int64, rounds int, message string) error {
	_, err := s.exec(ctx, `update expander_drafts set status = 'failed', rounds = $2, error = $3, updated_at = $4
		where id = $1 and status = 'pending'`, id, rounds, message, s.now(ctx))

	return err
}
