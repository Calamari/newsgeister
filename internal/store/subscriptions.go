package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"app/internal/ingest"
)

// Subscription modes.
const (
	ModeFilter     = "filter"
	ModeStrongOnly = "strong_only"
)

// AvgSignals are a source's average signals over its latest scored stories
// (sources.avg_signals); nil fields mean no scored story yet.
type AvgSignals struct {
	Items int  `json:"items"`
	Facts *int `json:"facts"`
	Hype  *int `json:"hype"`
	AI    *int `json:"ai"`
}

// minReaders is the smallest reader count the catalogue shows as a number.
const minReaders = 5

// minPopularReaders is how many readers a source needs before the catalogue
// suggests it as popular.
const minPopularReaders = 3

// SourceRow is a source as the Sources page lists it.
type SourceRow struct {
	ID             int64      `json:"id"`
	Title          string     `json:"title"`
	URL            string     `json:"url"`
	SiteURL        string     `json:"siteUrl"`
	Kind           string     `json:"kind"`
	Category       string     `json:"category"`
	Health         string     `json:"health"`
	StoriesPerWeek int        `json:"storiesPerWeek"`
	Signals        AvgSignals `json:"signals"`
	// Readers counts the active subscriptions; below minReaders it is 0
	// and FewReaders is set, so that small counts give nobody away.
	Readers    int  `json:"readers"`
	FewReaders bool `json:"fewReaders"`
	// The person's own subscription, when they have one.
	Subscribed bool     `json:"subscribed"`
	Paused     bool     `json:"paused"`
	Mode       string   `json:"mode"`
	Topics     []string `json:"topics"`
}

const sourceRowSelect = `
	select s.id, coalesce(nullif(s.title, ''), s.url), s.url, coalesce(s.site_url, ''), s.kind, coalesce(s.category, ''), s.health,
		(select count(*) from items i
			where i.source_id = s.id and i.state in ('enriched', 'ready')
				and coalesce(i.published_at, i.created_at) > $2),
		coalesce(s.avg_signals, '{}'),
		readers.n,
		sub.id is not null, coalesce(sub.paused, false), coalesce(sub.mode, ''), to_jsonb(coalesce(sub.topics, '{}'))
	from sources s
	left join subscriptions sub on sub.source_id = s.id and sub.user_id = $1
	cross join lateral (select count(*) as n from subscriptions r where r.source_id = s.id and not r.paused) readers`

// byReaders orders sources by their readers, most first, with all counts
// below minReaders as one, so that the order doesn't give them away either.
var byReaders = fmt.Sprintf(`case when readers.n >= %d then readers.n else least(readers.n, 1) end desc`, minReaders)

func (s *Store) scanSourceRows(ctx context.Context, query string, args ...any) ([]SourceRow, error) {
	rows, err := s.db(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []SourceRow{}
	for rows.Next() {
		var r SourceRow
		var signals []byte
		var topics []byte
		if err := rows.Scan(&r.ID, &r.Title, &r.URL, &r.SiteURL, &r.Kind, &r.Category, &r.Health, &r.StoriesPerWeek, &signals,
			&r.Readers, &r.Subscribed, &r.Paused, &r.Mode, &topics); err != nil {
			return nil, err
		}
		r.Signals = avgSignals(signals)
		if r.Readers > 0 && r.Readers < minReaders {
			r.Readers, r.FewReaders = 0, true
		}
		_ = json.Unmarshal(topics, &r.Topics)
		if r.Topics == nil {
			r.Topics = []string{}
		}
		list = append(list, r)
	}

	return list, rows.Err()
}

func avgSignals(raw []byte) AvgSignals {
	var stored struct {
		Items int  `json:"items"`
		Facts *int `json:"facts"`
		Hype  *int `json:"hype"`
		AI    *int `json:"ai_likelihood"`
	}
	_ = json.Unmarshal(raw, &stored)

	return AvgSignals{Items: stored.Items, Facts: stored.Facts, Hype: stored.Hype, AI: stored.AI}
}

func searchPattern(search string) string {
	search = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(search))

	return "%" + search + "%"
}

// MySources lists the person's subscriptions, active first, matching search
// in title or address.
func (s *Store) MySources(ctx context.Context, userID int64, search string, now time.Time) ([]SourceRow, error) {
	return s.scanSourceRows(ctx, sourceRowSelect+`
		where sub.id is not null and (s.title ilike $3 or s.url ilike $3)
		order by sub.paused, lower(coalesce(s.title, s.url))`,
		userID, now.Add(-7*24*time.Hour), searchPattern(search))
}

// Catalogue lists the activated sources, the most read first.
func (s *Store) Catalogue(ctx context.Context, userID int64, search string, now time.Time, limit int) ([]SourceRow, error) {
	return s.scanSourceRows(ctx, sourceRowSelect+`
		where s.activated_at is not null and (s.title ilike $3 or s.url ilike $3 or s.site_url ilike $3)
		order by `+byReaders+`, lower(coalesce(s.title, s.url))
		limit $4`,
		userID, now.Add(-7*24*time.Hour), searchPattern(search), limit)
}

// PopularSources are the most read activated sources the person doesn't
// follow yet.
func (s *Store) PopularSources(ctx context.Context, userID int64, now time.Time, limit int) ([]SourceRow, error) {
	return s.popularSources(ctx, userID, now, 0, limit)
}

// SuggestedSources are the popular sources the Sources page suggests: those
// with at least minPopularReaders readers, and none until there are limit of
// them, so the page doesn't suggest sources hardly anyone reads.
func (s *Store) SuggestedSources(ctx context.Context, userID int64, now time.Time, limit int) ([]SourceRow, error) {
	list, err := s.popularSources(ctx, userID, now, minPopularReaders, limit)
	if err != nil || len(list) < limit {
		return []SourceRow{}, err
	}

	return list, nil
}

func (s *Store) popularSources(ctx context.Context, userID int64, now time.Time, readers, limit int) ([]SourceRow, error) {
	return s.scanSourceRows(ctx, sourceRowSelect+`
		where s.activated_at is not null and sub.id is null and s.health <> 'paused' and readers.n >= $3
		order by `+byReaders+`, lower(coalesce(s.title, s.url)), s.id
		limit $4`,
		userID, now.Add(-7*24*time.Hour), readers, limit)
}

// SourceRowFor returns one source as the person sees it.
func (s *Store) SourceRowFor(ctx context.Context, userID, sourceID int64, now time.Time) (SourceRow, error) {
	list, err := s.scanSourceRows(ctx, sourceRowSelect+` where s.id = $3`, userID, now.Add(-7*24*time.Hour), sourceID)
	if err != nil {
		return SourceRow{}, err
	}
	if len(list) == 0 {
		return SourceRow{}, ingest.ErrNotFound
	}

	return list[0], nil
}

// Subscribe adds the source to the person's sources, or updates the mode and
// topics of an existing subscription and resumes it. A source that only had
// a preview is activated, and due for its first full fetch.
func (s *Store) Subscribe(ctx context.Context, userID, sourceID int64, mode string, topics []string) error {
	now := s.now(ctx)
	// A source nobody follows yet is only open to the person whose discovery
	// found it.
	n, err := s.exec(ctx, `
		update sources set activated_at = coalesce(activated_at, $2),
			next_fetch_at = case when activated_at is null then $2 else next_fetch_at end,
			updated_at = $2
		where id = $1 and (activated_at is not null or exists (
			select from source_discoveries d where d.user_id = $3
				and d.options @> jsonb_build_array(jsonb_build_object('sourceId', $1::bigint))))`, sourceID, now, userID)
	if err != nil {
		return err
	}
	if n == 0 {
		return ingest.ErrNotFound
	}

	_, err = s.exec(ctx, `
		insert into subscriptions (user_id, source_id, mode, topics, paused, created_at, updated_at)
		values ($1, $2, $3, $4, false, $5, $5)
		on conflict (user_id, source_id) do update set
			mode = excluded.mode, topics = excluded.topics, paused = false, updated_at = excluded.updated_at`,
		userID, sourceID, mode, labelsArg(topics), now)

	return err
}

// UpdateSubscription pauses or resumes a subscription.
func (s *Store) PauseSubscription(ctx context.Context, userID, sourceID int64, paused bool) error {
	n, err := s.exec(ctx, `update subscriptions set paused = $3, updated_at = $4 where user_id = $1 and source_id = $2`,
		userID, sourceID, paused, s.now(ctx))
	if err == nil && n == 0 {
		return ingest.ErrNotFound
	}

	return err
}

// Unsubscribe removes the source from the person's sources.
func (s *Store) Unsubscribe(ctx context.Context, userID, sourceID int64) error {
	n, err := s.exec(ctx, `delete from subscriptions where user_id = $1 and source_id = $2`, userID, sourceID)
	if err == nil && n == 0 {
		return ingest.ErrNotFound
	}

	return err
}

// SubscriptionCounts returns how many sources the person follows and how
// many stories they brought in the last week.
func (s *Store) SubscriptionCounts(ctx context.Context, userID int64, now time.Time) (sources, stories int, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `
		select count(*),
			coalesce(sum((select count(*) from items i
				where i.source_id = sub.source_id and i.state in ('enriched', 'ready')
					and coalesce(i.published_at, i.created_at) > $2)), 0)
		from subscriptions sub where sub.user_id = $1`, userID, now.Add(-7*24*time.Hour)).Scan(&sources, &stories)

	return sources, stories, err
}

// HasSubscriptions reports whether the person follows any source, paused
// or not.
func (s *Store) HasSubscriptions(ctx context.Context, userID int64) (bool, error) {
	var has bool
	err := s.db(ctx).QueryRowContext(ctx, `select exists (select 1 from subscriptions where user_id = $1)`, userID).Scan(&has)

	return has, err
}

// Discovery is one look at an address for "Add a source".
type Discovery struct {
	ID      int64             `json:"id"`
	UserID  int64             `json:"-"`
	URL     string            `json:"url"`
	Status  string            `json:"status"`
	Error   string            `json:"error"`
	Options []DiscoveryOption `json:"options"`
}

// DiscoveryOption is a feed a discovery found, as a source.
type DiscoveryOption struct {
	SourceID       int64  `json:"sourceId"`
	URL            string `json:"url"`
	Title          string `json:"title"`
	Kind           string `json:"kind"`
	StoriesPerWeek *int   `json:"storiesPerWeek"`
	// Known is set when the source was already in the catalogue.
	Known bool `json:"known"`
}

// Discovery statuses.
const (
	DiscoveryPending = "pending"
	DiscoveryDone    = "done"
	DiscoveryFailed  = "failed"
)

func (s *Store) CreateDiscovery(ctx context.Context, userID int64, url string) (int64, error) {
	var id int64
	now := s.now(ctx)
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into source_discoveries (user_id, url, status, created_at, updated_at)
		values ($1, $2, 'pending', $3, $3) returning id`, userID, url, now).Scan(&id)

	return id, err
}

func (s *Store) Discovery(ctx context.Context, id int64) (Discovery, error) {
	var d Discovery
	var errText sql.NullString
	var options []byte
	err := s.db(ctx).QueryRowContext(ctx, `
		select id, user_id, url, status, error, options from source_discoveries where id = $1`, id).
		Scan(&d.ID, &d.UserID, &d.URL, &d.Status, &errText, &options)
	if isNoRows(err) {
		return d, ingest.ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.Error = errText.String
	d.Options = []DiscoveryOption{}
	if err := json.Unmarshal(options, &d.Options); err != nil {
		return d, err
	}

	return d, nil
}

func (s *Store) FinishDiscovery(ctx context.Context, id int64, options []DiscoveryOption) error {
	raw, err := json.Marshal(options)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `update source_discoveries set status = 'done', options = $2, error = null, updated_at = $3 where id = $1`,
		id, raw, s.now(ctx))

	return err
}

func (s *Store) FailDiscovery(ctx context.Context, id int64, message string) error {
	_, err := s.exec(ctx, `update source_discoveries set status = 'failed', error = $2, updated_at = $3 where id = $1`,
		id, message, s.now(ctx))

	return err
}

// KnownSource returns the activated source with the given feed address.
func (s *Store) KnownSource(ctx context.Context, url string) (DiscoveryOption, bool, error) {
	var o DiscoveryOption
	err := s.db(ctx).QueryRowContext(ctx, `
		select id, url, coalesce(nullif(title, ''), url), kind from sources
		where url = $1 and activated_at is not null`, url).Scan(&o.SourceID, &o.URL, &o.Title, &o.Kind)
	if isNoRows(err) {
		return o, false, nil
	}
	o.Known = true

	return o, err == nil, err
}

// PreviewSource returns the source of a found feed, adding it (not activated)
// when its address is new. Known reports whether it was activated already.
func (s *Store) PreviewSource(ctx context.Context, feed ingest.FeedOption) (DiscoveryOption, error) {
	now := s.now(ctx)
	o := DiscoveryOption{URL: feed.URL, Title: feed.Title, Kind: string(feed.Kind), StoriesPerWeek: feed.StoriesPerWeek}
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into sources (kind, url, title, language, site_url, health, created_at, updated_at)
		values ($1, $2, nullif($3, ''), nullif($4, ''), nullif($5, ''), 'ok', $6, $6)
		on conflict (url) do update set
			title = coalesce(sources.title, excluded.title),
			site_url = coalesce(sources.site_url, excluded.site_url),
			language = coalesce(sources.language, excluded.language)
		returning id, activated_at is not null, coalesce(title, url)`,
		string(feed.Kind), feed.URL, feed.Title, feed.Language, feed.SiteURL, now).Scan(&o.SourceID, &o.Known, &o.Title)

	return o, err
}
