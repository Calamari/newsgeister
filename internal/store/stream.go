package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pgvector/pgvector-go"

	"app/internal/domain"
	"app/internal/images"
	"app/internal/ingest"
	"app/internal/policy"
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
	// ReadyAfter, when set, keeps only the clusters with an item that
	// became ready after it (the digest's "new since the last
	// one"), with all their items in the window, so the ranking picks each
	// cluster's story as the stream does. Items made ready before ready_at
	// existed count from their creation.
	ReadyAfter time.Time
}

// StreamCandidates are the ready items of the person's active subscriptions
// published in the query's window, with their taste similarity computed
// exactly over the 256-dimension taste embeddings (no index; see the
// migration add_ranking_columns). The match words (title and summaries in
// every language, normalized), trusted labels, type and language, which
// topics and rules read, come only for the sources whose subscription has
// topics or that a rule reads the content of. Unless the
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
	// The words of title and summaries are matched against topics: those
	// of subscriptions, and those of rules.
	wordSources := []int64{}
	for id, sub := range subs {
		if len(sub.topics) > 0 || (q.Rules.NeedsText() && slices.Contains(content, id)) {
			wordSources = append(wordSources, id)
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
	// filter and the result. Signals come packed in one integer: with tens
	// of thousands of rows, every column scanned costs milliseconds. The
	// match words were worked out when the item got ready (match_words),
	// and the enrichments are read through their window index
	// (item_enrichments_window_index), not all of them.
	//
	// The query is planned for its window every time (customPlan): the
	// generic plan of a prepared statement can't use the statistics of the
	// window and guesses a few hundred rows instead of tens of thousands.
	//
	// The candidates are gathered in chunks and copied once into place: a
	// growing slice of a hundred thousand candidates was copied and
	// cleared again and again. The scan targets are reused for each row:
	// pointers handed to Scan escape, and new ones each row were as many
	// allocations.
	const chunkSize = 8192
	var chunks [][]rank.Candidate
	n := 0
	at := func(i int) *rank.Candidate { return &chunks[i/chunkSize][i%chunkSize] }
	var c rank.Candidate
	var labelled bool
	var signals int64
	var similarity pgtype.Float8
	// The text columns are read without copying (their bytes are the
	// driver's until the next row): few distinct label lists, types and
	// languages repeat over thousands of rows and are made strings once,
	// and the words of many rows share one string. Rule contents and
	// signal values are allocated in chunks: with a hundred thousand
	// candidates, each allocation per row shows in the garbage collector.
	var labels, typ, language, unchecked, words pgtype.DriverBytes
	var dest []any
	interned := map[string]string{}
	intern := func(b []byte) string {
		if len(b) == 0 {
			return ""
		}
		s, ok := interned[string(b)]
		if !ok {
			s = string(b)
			interned[s] = s
		}
		return s
	}
	lists := map[string][]string{}
	list := func(b []byte) []string {
		if len(b) == 0 {
			return nil
		}
		l, ok := lists[string(b)]
		if !ok {
			l = strings.Fields(string(b))
			lists[string(b)] = l
		}
		return l
	}
	var arena []byte
	type place struct{ candidate, end int }
	var waiting []place // the candidates whose words are in arena
	flush := func() {
		all := string(arena)
		start := 0
		for _, p := range waiting {
			at(p.candidate).Words = all[start:p.end]
			start = p.end
		}
		waiting = waiting[:0]
	}
	needsContent := q.Rules.NeedsContent()
	var contents []rank.RuleContent
	var values []packed
	err = s.scanManyWith(ctx, throughWindowIndex, func(r rowScanner) error {
		if dest == nil {
			dest = []any{&c.ItemID, &c.SourceID, &c.ClusterID, &words, &labels, &typ, &language, &labelled, &unchecked,
				&signals, &similarity, &c.PublishedAt}
			if _, ok := r.(pgx.Rows); !ok {
				for _, i := range []int{3, 4, 5, 6, 8} {
					dest[i] = (*sql.RawBytes)(dest[i].(*pgtype.DriverBytes))
				}
			}
		}
		c = rank.Candidate{}
		if err := r.Scan(dest...); err != nil {
			return err
		}
		sub := subs[c.SourceID]
		c.Source, c.Mode, c.Topics = sub.name, sub.mode, sub.topics
		c.Labels = list(labels)
		if needsContent && slices.Contains(content, c.SourceID) {
			// The type, the language, whether the labeller has looked and
			// what it hasn't asked, for rules.
			if len(contents) == cap(contents) {
				contents = make([]rank.RuleContent, 0, 1024)
			}
			contents = append(contents, rank.RuleContent{Type: intern(typ), Language: intern(language), Labelled: labelled, Unchecked: list(unchecked)})
			c.Rule = &contents[len(contents)-1]
		}
		if len(values) == cap(values) {
			values = make([]packed, 0, 1024)
		}
		values = append(values, packed{})
		v := &values[len(values)-1]
		c.Signals = v.unpack(signals)
		if similarity.Valid {
			v.similarity = similarity.Float64
			c.Similarity = &v.similarity
		}
		if len(words) > 0 {
			if len(arena)+len(words) > cap(arena) {
				flush()
				arena = make([]byte, 0, max(64<<10, len(words)))
			}
			arena = append(arena, words...)
			waiting = append(waiting, place{n, len(arena)})
		}
		if n%chunkSize == 0 {
			chunks = append(chunks, make([]rank.Candidate, chunkSize))
		}
		*at(n) = c
		n++

		return nil
	}, `
		with taste as materialized (
			select l2_normalize(subvector(vector, 1, 256))::halfvec(256) as vector from user_tastes
			where user_id = $1 and vector_dims(vector) >= 256 and $8 <> ''
		)
		select id, source_id, cluster_id, words, labels, type, language, labelled, unchecked,
			coalesce(facts, 1023) | (coalesce(hype, 1023) << 10) | (coalesce(ai, 1023) << 20)
				| ((ai_trust < $5)::int << 30),
			similarity, published_at
		from (
			select i.id, i.source_id, coalesce(i.cluster_id, i.id) as cluster_id,
				case when i.source_id = any($16::bigint[]) then coalesce(i.match_words, '') else '' end as words,
				coalesce(e.labels, '') as labels, coalesce(e.type, '') as type,
				case when $14 then coalesce(i.language, '') else '' end as language,
				coalesce(e.labelled, false) as labelled,
				case when $14 and i.source_id = any($10::bigint[]) then coalesce(e.unchecked, array_to_string($12::text[], ' ')) else '' end as unchecked,
				e.facts, e.hype, e.ai, coalesce(e.ai_trust, 0) as ai_trust, e.similarity,
				coalesce(i.published_at, i.created_at) as published_at
			from items i
			left join (
				-- What the stream reads of the enrichments, worked out as
				-- they are read: the taste embeddings don't travel through
				-- the join.
				select e.item_id,
					case when e.source_id = any($10::bigint[]) then coalesce(array_to_string(e.trusted_labels, ' '), '') end as labels,
					case when $14 and e.llm_scored and e.source_id = any($10::bigint[]) then e.type end as type,
					$14 and e.labels_checked is not null as labelled,
					case when $14 and e.source_id = any($10::bigint[]) then `+uncheckedLabels(len(ruleLabels))+` end as unchecked,
					e.facts, e.hype, e.ai_likelihood as ai, `+aiTrust+` as ai_trust,
					case when e.embedding_model = $8 then 1 - (e.taste_embedding <=> (select vector from taste)) end as similarity
				from item_enrichments e
				where e.source_id = any($9::bigint[]) and e.window_at >= $2 and e.window_at <= $7
			) e on e.item_id = i.id
			where i.source_id = any($9::bigint[]) and i.state = 'ready'
				and coalesce(i.published_at, i.created_at) >= $2 and coalesce(i.published_at, i.created_at) <= $7
				and ($17::timestamp is null or coalesce(i.cluster_id, i.id) in (
					select coalesce(n.cluster_id, n.id) from items n
					where n.source_id = any($9::bigint[]) and n.state = 'ready' and coalesce(n.ready_at, n.created_at) > $17
						and coalesce(n.published_at, n.created_at) >= $2 and coalesce(n.published_at, n.created_at) <= $7))
			offset 0
		) c
		where $13 or source_id = any($15::bigint[]) or (coalesce(facts >= $3, true) and (coalesce(ai <= $4, true) or ai_trust < $5)
			and (source_id <> all($11::bigint[]) or coalesce(similarity >= $6, false)))`,
		customPlan, userID, q.Since.UTC(), q.Limits.FactsMin, q.Limits.AIMax, domain.AIConfidenceMin, q.Weights.StrongSimilarity,
		q.Until.UTC(), q.TasteModel, sources, content, strongOnly, ruleLabels, q.Unfiltered || alwaysAny,
		needsContent, alwaysSources, wordSources, readyAfter(q.ReadyAfter))
	if err != nil {
		return nil, err
	}
	flush()
	candidates := make([]rank.Candidate, 0, n)
	for _, chunk := range chunks {
		candidates = append(candidates, chunk[:min(chunkSize, n-len(candidates))]...)
	}

	return candidates, nil
}

func readyAfter(t time.Time) any {
	if t.IsZero() {
		return nil
	}

	return t.UTC()
}

// uncheckedLabels lists, joined by spaces, which of the n rule labels in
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

	return "concat_ws(' ', " + strings.Join(tests, ", ") + ")"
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

// throughWindowIndex has the candidates query read the enrichments of the
// window through item_enrichments_window_index. The planner, which prices
// heap pages as random reads, scans the whole table instead once the window
// holds a good part of it (three days of seven), and reads three times the
// pages: 75 ms instead of 50 on the benchmark's 117,000 enrichments.
const throughWindowIndex = parallelFriendly + `; set local enable_seqscan = off`

// scanMany runs a query that returns many rows and calls scan for each, on
// a raw pgx connection when the store has one.
func (s *Store) scanMany(ctx context.Context, scan func(rows rowScanner) error, query string, args ...any) error {
	return s.scanManyWith(ctx, parallelFriendly, scan, query, args...)
}

// scanManyWith is scanMany with the planner settings of the raw
// connection's transaction.
func (s *Store) scanManyWith(ctx context.Context, settings string, scan func(rows rowScanner) error, query string, args ...any) error {
	if s.Raw != nil {
		err := s.Raw(ctx, func(conn *pgx.Conn) error {
			return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, settings); err != nil {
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
const customPlan = pgx.QueryExecModeDescribeExec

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
// their votes and opens, -1 to 1, and how many of its stories they opened
// (an open from a digest's link counting half, rounded down).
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
		), opened as (
			-- Each story counts once, as its strongest open: a full one from
			-- the app, half of one from a digest's link (a link in an email
			-- says less about a source than choosing it in the stream).
			select item_id, max(case when meta ->> 'from' = 'digest' then 0.5 else 1 end) as weight
			from events where user_id = $1 and kind = 'open' and at >= $2 group by item_id
		), opens as (
			select i.source_id, sum(o.weight)::float8 as total from opened o join items i on i.id = o.item_id
			group by i.source_id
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
		var votes int
		var opens float64
		if err := rows.Scan(&source, &votes, &opens); err != nil {
			return nil, err
		}
		affinities[source] = SourceAffinity{Affinity: rank.Affinity(votes, opens), Opens: int(opens)}
	}

	return affinities, rows.Err()
}

// ReadClusters are the stories the person has read, by cluster (an item's
// own id when it has none): one of the cluster's items was opened since
// since, or seen in the stream (an impression) between since and before.
// A story that was only in a digest isn't read: its impression
// counts as shown in Stats, not as read.
// before is the start of the current visit, so what this visit shows stays
// unread until the next.
func (s *Store) ReadClusters(ctx context.Context, userID int64, since, before time.Time) (map[int64]bool, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select distinct (select coalesce(i.cluster_id, i.id) from items i where i.id = ev.item_id)
		from (
			select distinct item_id from events
			where user_id = $1 and at >= $2
				and (kind = 'open' or (kind = 'impression' and at < $3 and meta ->> 'from' is distinct from 'digest'))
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
	ID       int64  `json:"id"`
	SourceID int64  `json:"sourceId"`
	Source   string `json:"source"`
	// Via is the digest that linked the article (ADR 0012); Source is
	// then the article's own site.
	Via            string    `json:"via,omitempty"`
	Title          string    `json:"title"`
	PublishedAt    time.Time `json:"publishedAt"`
	ReadingMinutes *int      `json:"readingMinutes"`
	// Image is our copy of the article's picture (/img/…, the widest
	// stored), ImageSrcset all its widths; both empty without one, and
	// the tile draws its generated cover.
	Image       string   `json:"image"`
	ImageSrcset string   `json:"imageSrcset"`
	What        string   `json:"what"`
	WhatKind    string   `json:"whatKind"`
	Type        string   `json:"type"`
	Labels      []string `json:"labels"`
	// LabelTitles are the Labels' titles in the reader's language, in the
	// same order.
	LabelTitles []string       `json:"labelTitles"`
	Signals     domain.Signals `json:"signals"`
	Saved       bool           `json:"saved"`
	Vote        int            `json:"vote"`
	// Language is the article's language, and so its summary's and
	// excerpt's; "" when unknown.
	Language string `json:"language"`
	// WhatLanguage is What's language: the article's, or "en" for the
	// summary of an article whose language is unknown.
	WhatLanguage string `json:"whatLanguage"`
}

// What kinds: the summary, or an excerpt while there is none.
const (
	WhatSummary = "summary"
	WhatExcerpt = "excerpt"
)

// StreamStories returns the tiles of the items, in the order given.
// Missing items are left out. The summary is the one in the article's
// language, whoever reads it; the labels' titles are in the reader's
// language.
func (s *Store) StreamStories(ctx context.Context, userID int64, ids []int64, language string) ([]StreamStory, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, i.source_id, coalesce(nullif(s.title, ''), s.url), coalesce(i.title, ''), coalesce(i.published_at, i.created_at),
			i.reading_minutes, coalesce(im.key, ''), coalesce(array_to_string(im.widths, ','), ''), coalesce(i.language, ''),
			coalesce(su.what, ''), coalesce(left(c.text, 600), i.feed_content, ''),
			case when `+sure("'type'")+` then coalesce(e.type, '') else '' end,
			coalesce(array_to_string(e.trusted_labels, chr(31)), ''),
			coalesce(array_to_string(array(
				select coalesce(nullif(lt.title, ''), nullif(l.title, ''), upper(left(replace(k.key, '_', ' '), 1)) || substr(replace(k.key, '_', ' '), 2))
				from unnest(e.trusted_labels) with ordinality k(key, n)
					left join labels l on l.key = k.key
					left join label_translations lt on lt.label_id = l.id and lt.language = $4
				order by k.n), chr(31)), ''),
			`+signalColumns+`,
			exists (select from saves sv where sv.user_id = $2 and sv.item_id = i.id),
			coalesce((select v.value from votes v where v.user_id = $2 and v.item_id = i.id), 0),
			i.parent_item_id is not null, i.url
		from unnest($1::bigint[]) with ordinality as ids(id, n)
		join items i on i.id = ids.id
		join sources s on s.id = i.source_id
		left join item_contents c on c.item_id = i.id
		left join item_enrichments e on e.item_id = i.id
		left join item_images im on im.item_id = i.id and im.status = 'ready' and s.show_images
		left join item_summaries su on su.item_id = i.id and su.language = coalesce(nullif(i.language, ''), 'en')
		order by ids.n`,
		ids, userID, domain.LabelConfidenceMin, language)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stories := []StreamStory{}
	for rows.Next() {
		var st StreamStory
		var reading sql.NullInt64
		var summary, excerpt, labels, titles, imageKey, imageWidths string
		var facts, hype, ai sql.NullInt64
		var aiConfidence sql.NullFloat64
		var linked bool
		var address string
		if err := rows.Scan(&st.ID, &st.SourceID, &st.Source, &st.Title, &st.PublishedAt, &reading, &imageKey, &imageWidths, &st.Language,
			&summary, &excerpt, &st.Type, &labels, &titles, &facts, &hype, &ai, &aiConfidence, &st.Saved, &st.Vote,
			&linked, &address); err != nil {
			return nil, err
		}
		if site := siteName(address); linked && site != "" {
			st.Source, st.Via = site, st.Source
		}
		if reading.Valid {
			st.ReadingMinutes = nullInt32(reading)
		}
		st.Labels, st.LabelTitles = splitList(labels), splitList(titles)
		if st.Labels == nil {
			st.Labels, st.LabelTitles = []string{}, []string{}
		}
		st.Signals = scanSignals(facts, hype, ai, aiConfidence)
		// Only our own copy of the picture: loading the publisher's would
		// send the reader's address to its host (ADR 0009).
		st.Image, st.ImageSrcset = pictureURLs(imageKey, imageWidths)
		st.WhatLanguage = st.Language
		if summary != "" {
			st.What, st.WhatKind = summary, WhatSummary
			if st.WhatLanguage == "" {
				st.WhatLanguage = "en"
			}
		} else {
			st.What, st.WhatKind = ingest.Excerpt(excerpt, domain.ExcerptLength), WhatExcerpt
		}
		stories = append(stories, st)
	}

	return stories, rows.Err()
}

// siteName is the host of an article's address without "www.".
func siteName(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}

	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// pictureURLs are the src (the widest variant) and srcset of a stored
// picture, empty without one: widths are the variants' real widths, in
// slot order (images.Slots), each file named by its slot.
func pictureURLs(key, widths string) (string, string) {
	if key == "" {
		return "", ""
	}
	var src string
	var set []string
	for i, part := range strings.Split(widths, ",") {
		w, err := strconv.Atoi(part)
		if err != nil || i >= len(images.Slots) {
			break
		}
		src = images.URL(key, images.Slots[i])
		set = append(set, fmt.Sprintf("%s %dw", src, w))
	}

	return src, strings.Join(set, ", ")
}

// sure is the condition that the scorer of enrichment e is sure enough of
// the answer with the given confidences key to show it ($3 is the minimum
// confidence).
func sure(key string) string {
	return `(e.llm_scored or coalesce(case when jsonb_typeof(e.confidences -> (` + key + `)) = 'number'
		then (e.confidences ->> (` + key + `))::float8 end, 0) >= $3)`
}

// ownItem is the condition under which item i is one of person $1's own:
// it comes from one of their subscriptions (paused ones too), they saved
// it, or it is a preview of a feed one of their own discoveries found.
// Besides those, an item opens through a recommendation (itemsOpenedByRecommendation).
var ownItem = `(
	exists (select from subscriptions sub where sub.user_id = $1 and sub.source_id = i.source_id)
	or exists (select from saves sv where sv.user_id = $1 and sv.item_id = i.id)
	or exists (select from source_discoveries d where d.user_id = $1
		and d.options @> jsonb_build_array(jsonb_build_object('sourceId', i.source_id))))`

// itemsOpenedByRecommendation keeps the ids of items the person may open
// through a recommendation: SQL reads a few recommendations of each item
// that mayReadRecommendation lets through, and the policy decides on each
// in Go (policy.CanOpenRecommendedItem): besides those, the public ones of
// someone who blocked the person, which open to them as to a stranger.
// Nothing else about the item opens up with the recommendation.
func (s *Store) itemsOpenedByRecommendation(ctx context.Context, userID int64, ids []int64) (map[int64]bool, error) {
	opened := map[int64]bool{}
	if userID == 0 || len(ids) == 0 {
		return opened, nil
	}
	rows, err := s.recommendations(ctx, userID, 0, `
		select `+recommendationColumns+`, `+factColumns+`
		from unnest($2::bigint[]) as wanted (id)
		cross join lateral (
			select r.* from recommendations r where r.item_id = wanted.id
				and (`+mayReadRecommendation("$1")+` or (r.public and not `+hasBlocked("$1", "r.from_user_id")+`))
			limit 5
		) r
		join users u on u.id = r.from_user_id`, userID, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if policy.CanOpenRecommendedItem(row.Relation, row.Policy()) {
			opened[row.ItemID] = true
		}
	}

	return opened, nil
}

// ItemURL returns the article address of an item the person may see
// (VisibleItems), if it is a web link.
func (s *Store) ItemURL(ctx context.Context, userID, id int64) (string, bool, error) {
	var raw string
	var own bool
	err := s.db(ctx).QueryRowContext(ctx, `select coalesce(i.canonical_url, i.url), `+ownItem+` from items i where i.id = $2`,
		userID, id).Scan(&raw, &own)
	if isNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !own {
		opened, err := s.itemsOpenedByRecommendation(ctx, userID, []int64{id})
		if err != nil || !opened[id] {
			return "", false, err
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false, nil
	}

	return u.String(), true, nil
}

// ItemVisible reports whether the person may see the item (VisibleItems).
func (s *Store) ItemVisible(ctx context.Context, userID, id int64) (bool, error) {
	visible, err := s.VisibleItems(ctx, userID, []int64{id})

	return len(visible) == 1, err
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

// VisibleItems keeps the ids of items the person may see, in id order:
// their own (ownItem), and those they may open through a recommendation
// (itemsOpenedByRecommendation). Seeing an item lets them open, vote on,
// save and ask the agent about it.
func (s *Store) VisibleItems(ctx context.Context, userID int64, ids []int64) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, `+ownItem+` from items i where i.id = any($2::bigint[]) order by i.id`, userID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var all, others []int64
	own := map[int64]bool{}
	for rows.Next() {
		var id int64
		var mine bool
		if err := rows.Scan(&id, &mine); err != nil {
			return nil, err
		}
		all = append(all, id)
		if mine {
			own[id] = true
		} else {
			others = append(others, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	opened, err := s.itemsOpenedByRecommendation(ctx, userID, others)
	if err != nil {
		return nil, err
	}
	visible := []int64{}
	for _, id := range all {
		if own[id] || opened[id] {
			visible = append(visible, id)
		}
	}

	return visible, nil
}
