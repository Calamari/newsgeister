package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	appai "app/internal/ai"
	"app/internal/domain"
	"app/internal/legal"
)

// Password is every seeded person's password.
const Password = "loadcheck-password"

// The seeded people's addresses end in this domain.
const peopleDomain = "loadcheck.test"

type item struct {
	source  int32
	at      int64 // unix seconds
	cluster int32 // index of the cluster's first item
}

type seeder struct {
	shape    Shape
	pool     *pgxpool.Pool
	emailKey []byte
	now      time.Time
	r        *rand.Rand

	sourceIDs []int64
	baseItem  int64
	items     []item
	// bySource lists each source's items (indexes into items), oldest first.
	bySource [][]int32
	baseUser int64
	labels   []string
}

func seed(ctx context.Context, url string, shape Shape, emailKey []byte) error {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return err
	}
	cfg.MaxConns = 6
	// pgvector's binary format is written by hand (vectorBytes) and sent as
	// it is: the bytea codec passes bytes through unchanged.
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		for _, name := range []string{"vector", "halfvec"} {
			var oid uint32
			if err := conn.QueryRow(ctx, "select oid from pg_type where typname = $1", name).Scan(&oid); err != nil {
				return err
			}
			conn.TypeMap().RegisterType(&pgtype.Type{Name: name, OID: oid, Codec: &pgtype.ByteaCodec{}})
		}

		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	var seeded bool
	if err := pool.QueryRow(ctx, "select exists (select from users where email like '%@"+peopleDomain+"')").Scan(&seeded); err != nil {
		return err
	}
	if seeded {
		log.Print("The database is seeded already.")
		return nil
	}

	s := &seeder{shape: shape, pool: pool, emailKey: emailKey, now: time.Now().UTC().Truncate(time.Second), r: rand.New(rand.NewPCG(8, 2))}
	steps := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"sources", s.sources},
		{"items, enrichments, contents and summaries", s.allItems},
		{"people", s.people},
		{"subscriptions, votes, saves, events and tastes", s.reading},
		{"rules", s.rules},
		{"friends, recommendations and comments", s.friends},
		{"digests", s.digests},
		{"sequences and statistics", s.finish},
	}
	for _, step := range steps {
		start := time.Now()
		if err := step.fn(ctx); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
		log.Printf("%-50s %s", step.name, time.Since(start).Round(time.Second))
	}

	return nil
}

func (s *seeder) copy(ctx context.Context, table string, columns []string, rows [][]any) error {
	_, err := s.pool.CopyFrom(ctx, pgx.Identifier{table}, columns, pgx.CopyFromRows(rows))

	return err
}

func (s *seeder) sources(ctx context.Context) error {
	var base int64
	if err := s.pool.QueryRow(ctx, "select coalesce(max(id), 0) + 1 from sources").Scan(&base); err != nil {
		return err
	}
	rows := make([][]any, s.shape.Sources)
	s.sourceIDs = make([]int64, s.shape.Sources)
	for i := range rows {
		id := base + int64(i)
		s.sourceIDs[i] = id
		lang := "en"
		if i%4 == 3 {
			lang = "de"
		}
		created := s.now.AddDate(0, 0, -s.shape.Days-1)
		// The fetcher's first round spreads over the first quarter hour.
		next := s.now.Add(time.Duration(s.r.IntN(900)) * time.Second)
		rows[i] = []any{id, "rss", s.shape.FeedURL(i), fmt.Sprintf("Source %d", i), lang, "ok", next, 900, created, created, created}
	}

	return s.copy(ctx, "sources", []string{"id", "kind", "url", "title", "language", "health", "next_fetch_at", "fetch_interval_seconds", "created_at", "updated_at", "activated_at"}, rows)
}

func (s *seeder) allItems(ctx context.Context) error {
	if err := s.pool.QueryRow(ctx, "select coalesce(max(id), 0) + 1 from items").Scan(&s.baseItem); err != nil {
		return err
	}
	rows, err := s.pool.Query(ctx, "select key from labels where active order by key")
	if err != nil {
		return err
	}
	s.labels, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}

	// Every source's items, spread evenly over the days, then in time order.
	w := s.shape.weights()
	span := int64(s.shape.Days) * 86400
	end := s.now.Unix()
	s.items = make([]item, 0, s.shape.Items+s.shape.Sources)
	for i := range w {
		n := int(math.Round(w[i] * float64(s.shape.Items)))
		for range max(n, 1) {
			s.items = append(s.items, item{source: int32(i), at: end - s.r.Int64N(span)})
		}
	}
	slices.SortFunc(s.items, func(a, b item) int { return int(a.at - b.at) })
	s.bySource = make([][]int32, len(w))
	for k := range s.items {
		it := &s.items[k]
		it.cluster = int32(k)
		// A tenth tells a story another source told just before.
		if k > 50 && s.r.IntN(10) == 0 {
			other := s.items[k-1-s.r.IntN(50)]
			if other.source != it.source {
				it.cluster = other.cluster
			}
		}
		s.bySource[it.source] = append(s.bySource[it.source], int32(k))
	}

	const chunk = 20000
	var wg sync.WaitGroup
	errs := make(chan error, 1)
	sem := make(chan struct{}, 4)
	for from := 0; from < len(s.items); from += chunk {
		to := min(from+chunk, len(s.items))
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.itemChunk(ctx, from, to); err != nil {
				select {
				case errs <- err:
				default:
				}
			}
		}()
		select {
		case err := <-errs:
			wg.Wait()
			return err
		default:
		}
		if from/chunk%10 == 0 {
			log.Printf("  items %d of %d", from, len(s.items))
		}
	}
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		return nil
	}
}

var types = []string{"report", "report", "report", "report", "opinion", "announcement", "press_release", "listicle", "review", "interview", "other"}

func (s *seeder) itemChunk(ctx context.Context, from, to int) error {
	r := rand.New(rand.NewPCG(uint64(from), 1))
	n := to - from
	items := make([][]any, 0, n)
	enrichments := make([][]any, 0, n)
	contents := make([][]any, 0, n)
	summaries := make([][]any, 0, n/2)
	for k := from; k < to; k++ {
		it := s.items[k]
		id := s.baseItem + int64(k)
		at := time.Unix(it.at, 0).UTC()
		lang := "en"
		if it.source%4 == 3 {
			lang = "de"
		}
		head := title(r)
		var what string
		if r.IntN(2) == 0 {
			what = sentences(r, 160)
			summaries = append(summaries, []any{id, "en", what, "seeded", at.Add(12 * time.Minute)})
		}
		url := s.shape.ArticleURL(int(it.source), fmt.Sprintf("old-%d", k))
		items = append(items, []any{
			id, s.sourceIDs[it.source], url, url, head, at, lang, "ready", r.Int64(), s.baseItem + int64(it.cluster),
			int16(2 + r.IntN(8)), at.Add(time.Minute), at.Add(time.Minute), at.Add(2 * time.Minute), url, "text/html",
			sentences(r, 150), "page", domain.MatchWords(head, what), at.Add(10 * time.Minute),
		})

		labels := []string{}
		if len(s.labels) > 0 && r.IntN(3) > 0 {
			labels = append(labels, s.labels[r.IntN(len(s.labels))])
			if r.IntN(3) == 0 {
				if l := s.labels[r.IntN(len(s.labels))]; l != labels[0] {
					labels = append(labels, l)
				}
			}
		}
		confidences, _ := json.Marshal(map[string]float64{
			"facts_density": 0.5 + r.Float64()/2, "facts_sourcing": 0.5 + r.Float64()/2,
			"hype": 0.5 + r.Float64()/2, "ai_likelihood": 0.5 + r.Float64()/2, "type": 0.5 + r.Float64()/2,
		})
		ai := 1 + r.IntN(100)
		if r.IntN(10) > 0 {
			ai = 1 + r.IntN(40)
		}
		enrichments = append(enrichments, []any{
			id, int16(10 + r.IntN(86)), int16(10 + r.IntN(86)), int16(1 + r.IntN(100)), int16(ai), false, confidences,
			types[r.IntN(len(types))], "seeded", "v1", at.Add(8 * time.Minute), labels, appai.LLMScorer, "voyage-4", at.Add(8 * time.Minute),
			vectorBytes(r, 1024), labels, s.labels,
		})
		text := sentences(r, 1200)
		contents = append(contents, []any{id, text, "<p>" + text + "</p>", at.Add(2 * time.Minute), "loadcheck"})
	}

	steps := []struct {
		table   string
		columns []string
		rows    [][]any
	}{
		{"items", []string{
			"id", "source_id", "url", "guid", "title", "published_at", "language", "state", "simhash", "cluster_id",
			"reading_minutes", "created_at", "updated_at", "fetched_at", "fetched_url", "content_type",
			"feed_content", "content_origin", "match_words", "ready_at",
		}, items},
		{"item_enrichments", []string{
			"item_id", "facts_density", "facts_sourcing", "hype", "ai_likelihood", "ai_disclosed", "confidences",
			"type", "model", "rubric_version", "created_at", "labels", "scorer", "embedding_model", "updated_at",
			"embedding", "trusted_labels", "labels_checked",
		}, enrichments},
		{"item_contents", []string{"item_id", "text", "html", "extracted_at", "extractor_version"}, contents},
		{"item_summaries", []string{"item_id", "language", "what", "model", "created_at"}, summaries},
	}
	for _, step := range steps {
		if err := s.copy(ctx, step.table, step.columns, step.rows); err != nil {
			return fmt.Errorf("%s: %w", step.table, err)
		}
	}

	return nil
}

// vectorBytes is a random vector in pgvector's binary format: the number
// of dimensions, two unused bytes, then the floats, all big-endian.
func vectorBytes(r *rand.Rand, dims int) []byte {
	b := make([]byte, 4+4*dims)
	binary.BigEndian.PutUint16(b, uint16(dims))
	for i := range dims {
		binary.BigEndian.PutUint32(b[4+4*i:], math.Float32bits(r.Float32()-0.5))
	}

	return b
}

func (s *seeder) user(k int) int64 { return s.baseUser + int64(k) }

func (s *seeder) people(ctx context.Context) error {
	if err := s.pool.QueryRow(ctx, "select coalesce(max(id), 0) + 1 from users").Scan(&s.baseUser); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(Password), 12)
	if err != nil {
		return err
	}
	// The framework writes $2y$, PHP's name for the same algorithm.
	password := "$2y$" + strings.TrimPrefix(string(hash), "$2a$")
	rows := make([][]any, s.shape.People)
	for k := range rows {
		email := fmt.Sprintf("reader%d@%s", k, peopleDomain)
		joined := s.now.Add(-time.Duration(s.r.Int64N(int64(s.shape.Days)*86400)) * time.Second)
		var paidThrough any
		if k%5 == 0 {
			paidThrough = s.now.AddDate(0, 0, 20)
		}
		rows[k] = []any{
			s.user(k), email, joined, password, joined, joined, fmt.Sprintf("reader%d", k),
			domain.EmailHMAC(s.emailKey, email), legal.CurrentTerms.Version, joined, paidThrough,
		}
	}

	return s.copy(ctx, "users", []string{
		"id", "email", "email_verified_at", "password", "created_at", "updated_at", "handle",
		"email_hmac", "terms_version", "terms_accepted_at", "plan_paid_through",
	}, rows)
}

// Power reports whether person k is one of the few who follow a great
// many sources.
func power(k int) bool { return k%20 == 7 }

func (s *seeder) reading(ctx context.Context) error {
	w := s.shape.weights()
	popular := make([]float64, len(w))
	var sum float64
	for i, x := range w {
		sum += math.Pow(x, 0.6)
		popular[i] = sum
	}
	pick := func(r *rand.Rand) int {
		i, _ := slices.BinarySearch(popular, r.Float64()*sum)
		return min(i, len(popular)-1)
	}
	// itemSince picks an item of source i published after t, if any.
	itemSince := func(r *rand.Rand, i int, t int64) (int64, bool) {
		list := s.bySource[i]
		from, _ := slices.BinarySearchFunc(list, t, func(k int32, t int64) int { return int(s.items[k].at - t) })
		if from >= len(list) {
			return 0, false
		}
		return s.baseItem + int64(list[from+r.IntN(len(list)-from)]), true
	}

	month := time.Date(s.now.Year(), s.now.Month(), 1, 0, 0, 0, 0, time.UTC)
	eventsFrom := max(month.Unix(), s.now.AddDate(0, 0, -10).Unix())
	var subs, votes, saves, events, tastes [][]any
	topics := [][]string{{}, {}, {}, {"transit"}, {"housing", "energy"}}
	for k := range s.shape.People {
		r := rand.New(rand.NewPCG(uint64(k), 2))
		n := int(math.Exp(3.2 + 0.6*r.NormFloat64()))
		if power(k) {
			n = 150 + r.IntN(150)
		}
		n = max(3, min(n, 300, s.shape.Sources/2))
		chosen := map[int]bool{}
		for len(chosen) < n {
			chosen[pick(r)] = true
		}
		mine := make([]int, 0, n)
		for i := range chosen {
			mine = append(mine, i)
		}
		slices.Sort(mine)
		joined := s.now.AddDate(0, 0, -s.shape.Days)
		for _, i := range mine {
			mode := "filter"
			if r.IntN(5) == 0 {
				mode = "strong_only"
			}
			subs = append(subs, []any{s.user(k), s.sourceIDs[i], mode, topics[r.IntN(len(topics))], joined, joined})
		}

		recent := s.now.AddDate(0, 0, -30).Unix()
		nVotes := r.IntN(80)
		if power(k) {
			nVotes = 300 + r.IntN(300)
		}
		voted := map[int64]bool{}
		for range nVotes {
			if id, ok := itemSince(r, mine[r.IntN(len(mine))], recent); ok && !voted[id] {
				voted[id] = true
				value := int16(1)
				if r.IntN(3) == 0 {
					value = -1
				}
				at := time.Unix(recent+r.Int64N(s.now.Unix()-recent), 0).UTC()
				votes = append(votes, []any{s.user(k), id, value, at, at})
			}
		}
		if len(voted) >= 5 {
			tastes = append(tastes, []any{s.user(k), vectorBytes(r, 1024), int32(len(voted)), s.now})
		}
		saved := map[int64]bool{}
		for range r.IntN(16) {
			if id, ok := itemSince(r, mine[r.IntN(len(mine))], recent); ok && !saved[id] {
				saved[id] = true
				saves = append(saves, []any{s.user(k), id, s.now})
			}
		}
		for j := range 100 + r.IntN(300) {
			if id, ok := itemSince(r, mine[r.IntN(len(mine))], eventsFrom); ok {
				kind := "impression"
				if j%10 == 0 {
					kind = "open"
				}
				at := time.Unix(eventsFrom+r.Int64N(s.now.Unix()-eventsFrom), 0).UTC()
				events = append(events, []any{s.user(k), id, kind, at})
			}
		}
	}
	for _, step := range []struct {
		table   string
		columns []string
		rows    [][]any
	}{
		{"subscriptions", []string{"user_id", "source_id", "mode", "topics", "created_at", "updated_at"}, subs},
		{"votes", []string{"user_id", "item_id", "value", "created_at", "updated_at"}, votes},
		{"saves", []string{"user_id", "item_id", "created_at"}, saves},
		{"events", []string{"user_id", "item_id", "kind", "at"}, events},
		{"user_tastes", []string{"user_id", "vector", "votes", "updated_at"}, tastes},
	} {
		if err := s.copy(ctx, step.table, step.columns, step.rows); err != nil {
			return fmt.Errorf("%s: %w", step.table, err)
		}
		log.Printf("  %-14s %d", step.table, len(step.rows))
	}

	return nil
}

// ruleTemplates are rules people make early on (as in the stream
// benchmark); %[1]d is one of the person's sources.
var ruleTemplates = []string{
	`{"version":1,"name":"%[2]s","enabled":true,"when":{"signal":"ai","gt":80},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
	`{"version":1,"name":"%[2]s","enabled":true,"when":{"label":"economy"},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`,
	`{"version":1,"name":"%[2]s","enabled":true,"when":{"label":"sponsored"},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
	`{"version":1,"name":"%[2]s","enabled":true,"when":{"topic":"transit"},"scope":{"sources":[%[1]d]},"action":{"type":"always_show"}}`,
	`{"version":1,"name":"%[2]s","enabled":true,"when":{"signal":"hype","gt":70},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.6}}`,
}

func (s *seeder) rules(ctx context.Context) error {
	var rows [][]any
	for k := range s.shape.People {
		r := rand.New(rand.NewPCG(uint64(k), 3))
		for j := range r.IntN(5) {
			name := fmt.Sprintf("Rule %d", j+1)
			dsl := fmt.Sprintf(ruleTemplates[(k+j)%len(ruleTemplates)], s.sourceIDs[r.IntN(len(s.sourceIDs))], name)
			rows = append(rows, []any{s.user(k), name, json.RawMessage(dsl), true, s.now, s.now})
		}
	}
	log.Printf("  rules          %d", len(rows))

	return s.copy(ctx, "rules", []string{"user_id", "name", "dsl", "enabled", "created_at", "updated_at"}, rows)
}

func (s *seeder) friends(ctx context.Context) error {
	people := s.shape.People
	friends := make([][]int, people)
	pairs := map[[2]int]bool{}
	var connections [][]any
	for k := range people {
		r := rand.New(rand.NewPCG(uint64(k), 4))
		for range r.IntN(6) {
			other := r.IntN(people)
			key := [2]int{min(k, other), max(k, other)}
			if other == k || pairs[key] {
				continue
			}
			pairs[key] = true
			friends[k] = append(friends[k], other)
			friends[other] = append(friends[other], k)
			at := s.now.AddDate(0, 0, -r.IntN(60))
			connections = append(connections,
				[]any{s.user(k), s.user(other), "friend", "accepted", at, at, at},
				[]any{s.user(other), s.user(k), "friend", "accepted", at, at, at})
		}
	}
	if err := s.copy(ctx, "connections", []string{"from_user_id", "to_user_id", "kind", "status", "created_at", "updated_at", "accepted_at"}, connections); err != nil {
		return err
	}

	var base int64
	if err := s.pool.QueryRow(ctx, "select coalesce(max(id), 0) + 1 from recommendations").Scan(&base); err != nil {
		return err
	}
	var recs, recipients, comments [][]any
	recent := s.now.AddDate(0, 0, -14).Unix()
	for k := range people {
		if len(friends[k]) == 0 {
			continue
		}
		r := rand.New(rand.NewPCG(uint64(k), 5))
		for range r.IntN(5) {
			k2 := r.IntN(len(s.items))
			if s.items[k2].at < recent {
				k2 = len(s.items) - 1 - r.IntN(len(s.items)/30)
			}
			id := base + int64(len(recs))
			at := time.Unix(max(s.items[k2].at, recent)+int64(r.IntN(3600)), 0).UTC()
			var note any
			if r.IntN(2) == 0 {
				note = sentences(r, 80)
			}
			recs = append(recs, []any{id, s.user(k), s.baseItem + int64(k2), note, r.IntN(5) == 0, at})
			to := map[int]bool{}
			for range 1 + r.IntN(3) {
				to[friends[k][r.IntN(len(friends[k]))]] = true
			}
			for f := range to {
				var read any
				if r.IntN(2) == 0 {
					read = at.Add(time.Hour)
				}
				recipients = append(recipients, []any{id, s.user(f), at, read})
				if r.IntN(5) == 0 {
					comments = append(comments, []any{id, s.user(f), sentences(r, 60), at.Add(2 * time.Hour)})
				}
			}
		}
	}
	for _, step := range []struct {
		table   string
		columns []string
		rows    [][]any
	}{
		{"recommendations", []string{"id", "from_user_id", "item_id", "note", "public", "created_at"}, recs},
		{"recommendation_recipients", []string{"recommendation_id", "user_id", "created_at", "read_at"}, recipients},
		{"comments", []string{"recommendation_id", "user_id", "body", "created_at"}, comments},
	} {
		if err := s.copy(ctx, step.table, step.columns, step.rows); err != nil {
			return fmt.Errorf("%s: %w", step.table, err)
		}
		log.Printf("  %-26s %d", step.table, len(step.rows))
	}
	log.Printf("  connections                %d", len(connections))

	return nil
}

// DigestPeople is how many people get the morning digest; the peak sends
// the first PeakDigests of them at once.
const (
	DigestPeople = 1500
	PeakDigests  = 1000
)

func (s *seeder) digests(ctx context.Context) error {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return err
	}
	local := s.now.In(berlin)
	tomorrow := time.Date(local.Year(), local.Month(), local.Day()+1, 7, 0, 0, 0, berlin)
	var settings, sends [][]any
	for k := range min(DigestPeople, s.shape.People) {
		settings = append(settings, []any{s.user(k), true, int16(420), false, int16(7), "Europe/Berlin", tomorrow.UTC(), tomorrow, s.now, s.now})
		for d := 1; d <= 7; d++ {
			day := tomorrow.AddDate(0, 0, -d-1)
			sent := day.UTC().Add(time.Minute)
			sends = append(sends, []any{s.user(k), day, day.UTC(), "sent", int16(7), int16(0), int16(1), day.UTC(), day.UTC(), sent, sent})
		}
	}
	if err := s.copy(ctx, "digest_settings", []string{"user_id", "enabled", "minute", "weekdays_only", "stories", "timezone", "next_digest_at", "next_digest_day", "created_at", "updated_at"}, settings); err != nil {
		return err
	}

	return s.copy(ctx, "digest_sends", []string{"user_id", "local_date", "due_at", "status", "stories", "recommendations", "attempts", "covers_until", "created_at", "updated_at", "sent_at"}, sends)
}

func (s *seeder) finish(ctx context.Context) error {
	for _, table := range []string{"sources", "items", "users", "rules", "recommendations", "comments", "digest_sends"} {
		if _, err := s.pool.Exec(ctx, fmt.Sprintf("select setval(pg_get_serial_sequence('%[1]s', 'id'), (select max(id) from %[1]s))", table)); err != nil {
			return err
		}
	}
	_, err := s.pool.Exec(ctx, "vacuum analyze")

	return err
}
