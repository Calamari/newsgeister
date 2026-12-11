package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"

	"app/internal/domain"
	"app/internal/ingest"
	"app/internal/rank"
	"app/internal/rules"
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

// CandidateQuery selects a person's stream candidates.
type CandidateQuery struct {
	// Since and Until bound the publication time: the window, up to the
	// start of the visit, so that ranking again within a visit finds the
	// same stories.
	Since, Until time.Time
	Language     string
	Limits       rank.Limits
	Weights      rank.Weights
	// TasteModel is the embedding model whose first 256 dimensions the
	// taste is compared in; items embedded by another model, or every item
	// when it is empty, get no similarity.
	TasteModel string
	// Rules are the person's enabled rules: the stories of sources a rule
	// reads the content of come with it.
	Rules *rules.Set
	// Unfiltered keeps the stories the Settings filters would drop, for a
	// rule that always shows stories and for simulations.
	Unfiltered bool
}

// StreamCandidates are the ready items of the person's active subscriptions
// published in the query's window, with their taste similarity computed
// exactly over the 256-dimension taste embeddings (no index; see the
// migration add_ranking_columns). Title, summary, trusted labels, type and
// language, which topics and rules read, come only for the sources whose
// subscription has topics or that a rule reads the content of. Unless the
// query is Unfiltered, it leaves out what rank would drop for certain (the
// hard filters, and stories of "only strong matches" subscriptions without
// topics that aren't close to the taste), so that fewer rows travel; rank
// checks them all again.
func (s *Store) StreamCandidates(ctx context.Context, userID int64, q CandidateQuery) ([]rank.Candidate, error) {
	subs, err := s.activeSubscriptions(ctx, userID)
	if err != nil || len(subs) == 0 {
		return nil, err
	}

	// The subscriptions go in as lists rather than a join: all of them,
	// those whose stories' content is read (topics and rules), and the
	// "only strong matches" ones without topics (whose stories need to be
	// close to the taste).
	ruleSources, allContent := q.Rules.ContentSources()
	sources, content, strongOnly := []int64{}, []int64{}, []int64{}
	for id, sub := range subs {
		sources = append(sources, id)
		if len(sub.topics) > 0 || allContent || slices.Contains(ruleSources, id) {
			content = append(content, id)
		}
		if len(sub.topics) == 0 && sub.mode == rank.ModeStrongOnly {
			strongOnly = append(strongOnly, id)
		}
	}
	// The "what" line is matched against topics: those of subscriptions,
	// and those of rules. It comes from a query of its own that runs
	// while the candidates query does.
	summarized := []int64{}
	for id, sub := range subs {
		if len(sub.topics) > 0 || (q.Rules.NeedsText() && slices.Contains(content, id)) {
			summarized = append(summarized, id)
		}
	}
	// Stories that rules always show reach the ranking even where the
	// Settings filters would drop them.
	alwaysSources, alwaysAny := q.Rules.AlwaysShowSources()
	if alwaysSources == nil {
		alwaysSources = []int64{}
	}
	ruleLabels := q.Rules.Labels()
	if ruleLabels == nil {
		ruleLabels = []string{}
	}

	// The fence (offset 0) computes each row's similarity once, for the
	// filter and the result. Signals come packed in one integer and the
	// content in one text: with tens of thousands of rows, every column
	// scanned costs milliseconds.
	//
	// The query is planned for its window every time (customPlan): the
	// generic plan of a prepared statement can't use the statistics of the
	// window and guesses a few hundred rows instead of tens of thousands.
	//
	// Doubling, not append's slower growth for large slices: a stream can
	// have tens of thousands of candidates, and copying them added up.
	candidates := make([]rank.Candidate, 0, 8192)
	// Few distinct label lists repeat over thousands of rows: each is split
	// once. Rule contents are allocated in chunks.
	lists := map[string][]string{}
	list := func(s string) []string {
		if s == "" {
			return nil
		}
		l, ok := lists[s]
		if !ok {
			l = splitList(s)
			lists[s] = l
		}
		return l
	}
	var contents []rank.RuleContent
	err = s.scanMany(ctx, func(rows rowScanner) error {
		var c rank.Candidate
		var text string
		var signals int64
		var similarity *float64
		if err := rows.Scan(&c.ItemID, &c.SourceID, &c.ClusterID, &text, &signals, &similarity, &c.PublishedAt); err != nil {
			return err
		}
		sub := subs[c.SourceID]
		c.Source, c.Mode, c.Topics = sub.name, sub.mode, sub.topics
		if text != "" {
			// The title and labels, and for rules the type, the language,
			// whether the labeller has looked and what it hasn't asked.
			title, rest, _ := strings.Cut(text, "\x1e")
			labels, rest, more := strings.Cut(rest, "\x1e")
			c.Text, c.Labels = title, list(labels)
			if more {
				if len(contents) == cap(contents) {
					contents = make([]rank.RuleContent, 0, 1024)
				}
				typ, rest, _ := strings.Cut(rest, "\x1e")
				language, rest, _ := strings.Cut(rest, "\x1e")
				labelled, unchecked, _ := strings.Cut(rest, "\x1e")
				contents = append(contents, rank.RuleContent{Type: typ, Language: language, Labelled: labelled == "1", Unchecked: list(unchecked)})
				c.Rule = &contents[len(contents)-1]
			}
		}
		// One allocation for the values the candidate points to, not four.
		v := &packed{}
		c.Signals = v.unpack(signals)
		if similarity != nil {
			v.similarity = *similarity
			c.Similarity = &v.similarity
		}
		if len(candidates) == cap(candidates) {
			candidates = slices.Grow(candidates, len(candidates))
		}
		candidates = append(candidates, c)

		return nil
	}, `
		with taste as materialized (
			select l2_normalize(subvector(vector, 1, 256))::halfvec(256) as vector from user_tastes
			where user_id = $1 and vector_dims(vector) >= 256 and $8 <> ''
		)
		select id, source_id, cluster_id, text,
			coalesce(facts, 1023) | (coalesce(hype, 1023) << 10) | (coalesce(ai, 1023) << 20)
				| ((ai_trust < $5)::int << 30),
			similarity, published_at
		from (
			select i.id, i.source_id, coalesce(i.cluster_id, i.id) as cluster_id,
				case when i.source_id <> all($10::bigint[]) then ''
					when not $14 then coalesce(i.title, '') || coalesce(' ' || su.what, '') || chr(30) || coalesce(array_to_string(e.trusted_labels, chr(31)), '')
					else concat_ws(chr(30),
						coalesce(i.title, '') || coalesce(' ' || su.what, ''), coalesce(array_to_string(e.trusted_labels, chr(31)), ''),
						case when e.llm_scored then coalesce(e.type, '') else '' end, coalesce(i.language, ''),
						(e.labels_checked is not null)::int,
						`+uncheckedLabels(len(ruleLabels))+`)
				end as text,
				e.facts, e.hype, e.ai_likelihood as ai, `+aiTrust+` as ai_trust,
				case when e.embedding_model = $8 then 1 - (e.taste_embedding <=> (select vector from taste)) end as similarity,
				coalesce(i.published_at, i.created_at) as published_at
			from items i
			left join item_enrichments e on e.item_id = i.id
			left join item_summaries su on su.item_id = i.id and su.language = $16 and i.source_id = any($17::bigint[])
			where i.source_id = any($9::bigint[]) and i.state = 'ready'
				and coalesce(i.published_at, i.created_at) >= $2 and coalesce(i.published_at, i.created_at) <= $7
			offset 0
		) c
		where $13 or source_id = any($15::bigint[]) or (coalesce(facts >= $3, true) and (coalesce(ai <= $4, true) or ai_trust < $5)
			and (source_id <> all($11::bigint[]) or coalesce(similarity >= $6, false)))`,
		customPlan, userID, q.Since.UTC(), q.Limits.FactsMin, q.Limits.AIMax, domain.AIConfidenceMin, q.Weights.StrongSimilarity,
		q.Until.UTC(), q.TasteModel, sources, content, strongOnly, ruleLabels, q.Unfiltered || alwaysAny,
		q.Rules.NeedsContent(), alwaysSources, q.Language, summarized)
	if err != nil {
		return nil, err
	}

	return candidates, nil
}

// uncheckedLabels lists, joined by chr(31), which of the n rule labels in
// $12 the labeller hasn't answered for the item; one cheap test per label,
// so that the projection runs in the parallel workers.
func uncheckedLabels(n int) string {
	if n == 0 {
		return "coalesce(($12::text[])[0], '')" // $12 still needs its type
	}
	tests := make([]string, n)
	for k := range n {
		tests[k] = fmt.Sprintf("case when e.labels_checked @> ($12::text[])[%[1]d:%[1]d] then null else ($12::text[])[%[1]d] end", k+1)
	}

	return "concat_ws(chr(31), " + strings.Join(tests, ", ") + ")"
}

// summaries are the "what" lines in the language of the ready items of the
// sources published in the query's window.
func (s *Store) summaries(ctx context.Context, sources []int64, q CandidateQuery) (map[int64]string, error) {
	summaries := map[int64]string{}
	err := s.scanMany(ctx, func(rows rowScanner) error {
		var id int64
		var what string
		if err := rows.Scan(&id, &what); err != nil {
			return err
		}
		summaries[id] = what

		return nil
	}, `
		select su.item_id, su.what from items i join item_summaries su on su.item_id = i.id and su.language = $4
		where i.source_id = any($1::bigint[]) and i.state = 'ready'
			and coalesce(i.published_at, i.created_at) >= $2 and coalesce(i.published_at, i.created_at) <= $3`,
		customPlan, sources, q.Since.UTC(), q.Until.UTC(), q.Language)

	return summaries, err
}

// rowScanner is what scanMany's callback reads a row with.
type rowScanner interface {
	Scan(dest ...any) error
}

// Raw runs fn on a connection of its own from the pool, or returns
// ErrNoRaw (inside a transaction, which all queries must use). pgx scans
// rows several times faster than database/sql.
type Raw func(ctx context.Context, fn func(conn *pgx.Conn) error) error

// ErrNoRaw is Raw's answer when the query has to go through database/sql.
var ErrNoRaw = errors.New("no raw connection")

// parallelFriendly lets PostgreSQL plan parallel workers for a query that
// reads tens of thousands of rows of a large table: with the default costs
// it scanned all of item_enrichments alone, taking twice as long.
const parallelFriendly = `set local parallel_setup_cost = 0; set local parallel_tuple_cost = 0.01; set local jit = off`

// scanMany runs a query that returns many rows and calls scan for each, on
// a raw pgx connection when the store has one.
func (s *Store) scanMany(ctx context.Context, scan func(rows rowScanner) error, query string, args ...any) error {
	if s.Raw != nil {
		err := s.Raw(ctx, func(conn *pgx.Conn) error {
			return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, parallelFriendly); err != nil {
					return err
				}
				rows, err := tx.Query(ctx, query, args...)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					if err := scan(rows); err != nil {
						return err
					}
				}

				return rows.Err()
			})
		})
		if !errors.Is(err, ErrNoRaw) {
			return err
		}
	}

	rows, err := s.db(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}

	return rows.Err()
}

// customPlan, as a query's first argument, has PostgreSQL plan it with its
// arguments each time rather than reuse a generic plan (pgx runs it as an
// unnamed statement).
const customPlan = pgx.QueryExecModeExec

// packed holds a candidate's signals and similarity, unpacked from the
// candidates query.
type packed struct {
	facts, hype, ai int
	similarity      float64
}

const packedNull = 1023

func (v *packed) unpack(signals int64) domain.Signals {
	value := func(shift int, into *int) *int {
		*into = int(signals>>shift) & packedNull
		if *into == packedNull {
			return nil
		}

		return into
	}
	s := domain.Signals{Facts: value(0, &v.facts), Hype: value(10, &v.hype), AI: value(20, &v.ai)}
	s.AIUnsure = s.AI != nil && signals>>30&1 == 1

	return s
}

type subscription struct {
	name   string
	mode   string
	topics []string
}

// activeSubscriptions are the person's subscriptions that aren't paused, by
// source.
func (s *Store) activeSubscriptions(ctx context.Context, userID int64) (map[int64]subscription, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select s.id, coalesce(nullif(s.title, ''), s.url), sub.mode, array_to_string(sub.topics, chr(31))
		from subscriptions sub join sources s on s.id = sub.source_id
		where sub.user_id = $1 and not sub.paused`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	subs := map[int64]subscription{}
	for rows.Next() {
		var id int64
		var sub subscription
		var topics string
		if err := rows.Scan(&id, &sub.name, &sub.mode, &topics); err != nil {
			return nil, err
		}
		sub.topics = splitList(topics)
		subs[id] = sub
	}

	return subs, rows.Err()
}

// SourceAffinity is the person's leaning towards one of their sources from
// their votes and opens, -1 to 1, and how many of its stories they opened.
type SourceAffinity struct {
	Affinity float64
	Opens    int
}

// SourceAffinities are the person's leanings towards their sources from
// their votes and opens since since.
func (s *Store) SourceAffinities(ctx context.Context, userID int64, since time.Time) (map[int64]SourceAffinity, error) {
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

	affinities := map[int64]SourceAffinity{}
	for rows.Next() {
		var source int64
		var votes, opens int
		if err := rows.Scan(&source, &votes, &opens); err != nil {
			return nil, err
		}
		affinities[source] = SourceAffinity{Affinity: rank.Affinity(votes, opens), Opens: opens}
	}

	return affinities, rows.Err()
}

// ReadClusters are the stories the person has read, by cluster (an item's
// own id when it has none): one of the cluster's items was opened since
// since, or seen in the stream (an impression) between since and before.
// before is the start of the current visit, so what this visit shows stays
// unread until the next.
func (s *Store) ReadClusters(ctx context.Context, userID int64, since, before time.Time) (map[int64]bool, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select distinct (select coalesce(i.cluster_id, i.id) from items i where i.id = ev.item_id)
		from (
			select distinct item_id from events
			where user_id = $1 and at >= $2 and (kind = 'open' or (kind = 'impression' and at < $3))
		) ev`,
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
	SourceID       int64          `json:"sourceId"`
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
		select i.id, i.source_id, coalesce(nullif(s.title, ''), s.url), coalesce(i.title, ''), coalesce(i.published_at, i.created_at),
			i.reading_minutes, coalesce(i.image_url, ''), coalesce(i.language, ''),
			coalesce(su.what, ''), coalesce(other.what, ''), coalesce(left(c.text, 600), i.feed_content, ''),
			case when `+sure("'type'")+` then coalesce(e.type, '') else '' end,
			coalesce(array_to_string(e.trusted_labels, chr(31)), ''),
			`+signalColumns+`,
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
		ids, userID, language, domain.LabelConfidenceMin)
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
		if err := rows.Scan(&st.ID, &st.SourceID, &st.Source, &st.Title, &st.PublishedAt, &reading, &st.Image, &st.Language,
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

// sure is the condition that the scorer of enrichment e is sure enough of
// the answer with the given confidences key to show it ($4 is the minimum
// confidence).
func sure(key string) string {
	return `(e.llm_scored or coalesce(case when jsonb_typeof(e.confidences -> (` + key + `)) = 'number'
		then (e.confidences ->> (` + key + `))::float8 end, 0) >= $4)`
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

// visibleItem is the condition under which person $1 may see item i: it
// comes from one of their subscriptions (paused ones too), they saved it, or
// it is a preview of a feed one of their own discoveries found.
const visibleItem = `(
	exists (select from subscriptions sub where sub.user_id = $1 and sub.source_id = i.source_id)
	or exists (select from saves sv where sv.user_id = $1 and sv.item_id = i.id)
	or exists (select from source_discoveries d where d.user_id = $1
		and d.options @> jsonb_build_array(jsonb_build_object('sourceId', i.source_id))))`

// ItemURL returns the article address of an item the person may see, if it
// is a web link.
func (s *Store) ItemURL(ctx context.Context, userID, id int64) (string, bool, error) {
	var raw string
	err := s.db(ctx).QueryRowContext(ctx, `select coalesce(i.canonical_url, i.url) from items i where i.id = $2 and `+visibleItem,
		userID, id).Scan(&raw)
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

// ItemVisible reports whether the person may see the item (visibleItem).
func (s *Store) ItemVisible(ctx context.Context, userID, id int64) (bool, error) {
	var visible bool
	err := s.db(ctx).QueryRowContext(ctx, `select exists (select from items i where i.id = $2 and `+visibleItem+`)`,
		userID, id).Scan(&visible)

	return visible, err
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
func (s *Store) TasteVotes(ctx context.Context, userID int64, model string, limit int) ([]rank.Vote, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select v.value, v.updated_at, e.embedding from votes v
		join item_enrichments e on e.item_id = v.item_id and e.embedding is not null and e.embedding_model = $3
		where v.user_id = $1 order by v.updated_at desc limit $2`,
		userID, limit, model)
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

// VisibleItems keeps the ids of items the person may see, in id order.
func (s *Store) VisibleItems(ctx context.Context, userID int64, ids []int64) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id from items i where i.id = any($2::bigint[]) and `+visibleItem+` order by i.id`, userID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	visible := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		visible = append(visible, id)
	}

	return visible, rows.Err()
}
