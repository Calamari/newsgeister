package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"app/internal/ai/enrich"
	"app/internal/ai/rubric"
)

// ActiveLabels are the labels the labeller asks about every article.
func (s *Store) ActiveLabels(ctx context.Context) ([]rubric.Label, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select key, description from labels where active order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	labels := []rubric.Label{}
	for rows.Next() {
		var l rubric.Label
		if err := rows.Scan(&l.Key, &l.Description); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}

	return labels, rows.Err()
}

// trustedLabellers matches the item_labels rows of the trusted (language
// model) labellers: enrich.Trusted.
const trustedLabellers = `labeller like 'llm-%'`

// CheckedLabels are the labels the labeller has answered for the item; for
// a trusted labeller, those any trusted labeller has answered (the
// language model scorer answers the rubric's labels).
func (s *Store) CheckedLabels(ctx context.Context, id int64, labeller string) ([]string, error) {
	var checked string
	err := s.db(ctx).QueryRowContext(ctx, `
		select coalesce(array_to_string(array(
			select distinct k from item_labels, unnest(checked) k
			where item_id = $1 and (labeller = $2 or ($3 and `+trustedLabellers+`)) order by 1), chr(31)), '')`,
		id, labeller, enrich.Trusted(labeller)).Scan(&checked)

	return splitList(checked), err
}

// SaveLabels adds a labeller's answer to the item's labels, with the
// answers for merged labels counted for the label they went into. A
// trusted labeller's answer also goes to item_enrichments, which the
// stream reads.
func (s *Store) SaveLabels(ctx context.Context, id int64, l enrich.Labels) error {
	probabilities, err := json.Marshal(l.Probabilities)
	if err != nil {
		return err
	}
	// A call asked before a merge answers for the label merged away.
	merged, err := s.mergedLabels(ctx, l.Checked)
	if err != nil {
		return err
	}
	if len(merged) > 0 {
		l.Labels, l.Checked = mapKeys(l.Labels, merged), mapKeys(l.Checked, merged)
	}
	now := s.now(ctx)
	// Labels already answered keep their answer unless asked again.
	_, err = s.exec(ctx, `
		insert into item_labels as il (item_id, labeller, model, labels, checked, probabilities, error, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $8)
		on conflict (item_id, labeller) do update set
			model = coalesce(excluded.model, il.model),
			labels = array(select l from unnest(il.labels) l where l <> all(excluded.checked) union select unnest(excluded.labels) order by 1),
			checked = array(select unnest(il.checked) union select unnest(excluded.checked) order by 1),
			probabilities = coalesce(il.probabilities, '{}') || coalesce(excluded.probabilities, '{}'),
			error = excluded.error,
			updated_at = excluded.updated_at`,
		id, l.Labeller, text(l.Model), l.Labels, l.Checked, probabilities, text(l.Error), now)
	if err != nil || !l.Trusted || len(l.Checked) == 0 {
		return err
	}
	return s.refreshTrustedLabels(ctx, []int64{id})
}

// refreshTrustedLabels sets the items' trusted labels, which the stream
// reads, to all the trusted labellers' answers together.
func (s *Store) refreshTrustedLabels(ctx context.Context, ids []int64) error {
	_, err := s.exec(ctx, `
		insert into item_enrichments (item_id, trusted_labels, labels_checked, created_at, updated_at)
		select il.item_id,
			array(select distinct k from item_labels t, unnest(t.labels) k where t.item_id = il.item_id and t.`+trustedLabellers+` order by 1),
			array(select distinct k from item_labels t, unnest(t.checked) k where t.item_id = il.item_id and t.`+trustedLabellers+` order by 1),
			$2, $2
		from (select distinct item_id from item_labels where item_id = any($1::bigint[]) and `+trustedLabellers+`) il
		on conflict (item_id) do update set trusted_labels = excluded.trusted_labels, labels_checked = excluded.labels_checked`,
		ids, s.now(ctx))

	return err
}

// LabelInfo is a label as rules and the admin see it. Nobody but the admin
// sees how many people asked for it, and nobody sees who.
type LabelInfo struct {
	ID          int64     `json:"id"`
	Key         string    `json:"key"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Active      bool      `json:"active"`
	Rubric      bool      `json:"rubric"`
	MergedInto  string    `json:"mergedInto"`
	CreatedAt   time.Time `json:"createdAt"`
	// Backfill progress: Done of Total ready stories of the last days.
	BackfillTotal int  `json:"backfillTotal"`
	BackfillDone  int  `json:"backfillDone"`
	Backfilling   bool `json:"backfilling"`
}

const labelColumns = `l.id, l.key, l.title, l.description, l.active, l.rubric, coalesce(m.key, ''), l.created_at,
	l.backfill_total, l.backfill_done, l.backfill_started_at is not null and l.backfill_done < l.backfill_total`

func scanLabel(row rowScanner, l *LabelInfo) error {
	return row.Scan(&l.ID, &l.Key, &l.Title, &l.Description, &l.Active, &l.Rubric, &l.MergedInto, &l.CreatedAt,
		&l.BackfillTotal, &l.BackfillDone, &l.Backfilling)
}

// AllLabels are every label, active first, by key; merged ones name the
// label they went into.
func (s *Store) AllLabels(ctx context.Context) ([]LabelInfo, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select `+labelColumns+` from labels l left join labels m on m.id = l.merged_into
		order by l.active desc, l.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	labels := []LabelInfo{}
	for rows.Next() {
		var l LabelInfo
		if err := scanLabel(rows, &l); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}

	return labels, rows.Err()
}

// Label returns the label with the key, active or not.
func (s *Store) Label(ctx context.Context, key string) (LabelInfo, bool, error) {
	var l LabelInfo
	err := scanLabel(s.db(ctx).QueryRowContext(ctx, `
		select `+labelColumns+` from labels l left join labels m on m.id = l.merged_into where l.key = $1`, key), &l)
	if isNoRows(err) {
		return l, false, nil
	}

	return l, err == nil, err
}

// LabelByID returns the label with the id.
func (s *Store) LabelByID(ctx context.Context, id int64) (LabelInfo, bool, error) {
	var l LabelInfo
	err := scanLabel(s.db(ctx).QueryRowContext(ctx, `
		select `+labelColumns+` from labels l left join labels m on m.id = l.merged_into where l.id = $1`, id), &l)
	if isNoRows(err) {
		return l, false, nil
	}

	return l, err == nil, err
}

// LabelsCreatedSince counts the labels the person's rules created since.
func (s *Store) LabelsCreatedSince(ctx context.Context, userID int64, since time.Time) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from labels where created_by = $1 and created_at >= $2`,
		userID, since.UTC()).Scan(&n)

	return n, err
}

// ActiveLabelCount counts the active labels.
func (s *Store) ActiveLabelCount(ctx context.Context) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from labels where active`).Scan(&n)

	return n, err
}

// CreateLabel adds a label a person's rule asked for; created is false
// when a label with the key exists already (then nothing changes).
func (s *Store) CreateLabel(ctx context.Context, userID int64, key, title, description string) (id int64, created bool, err error) {
	now := s.now(ctx)
	err = s.db(ctx).QueryRowContext(ctx, `
		insert into labels (key, title, description, created_by, created_at, updated_at) values ($1, $2, $3, $4, $5, $5)
		on conflict (key) do nothing returning id`, key, title, description, userID, now).Scan(&id)
	if isNoRows(err) {
		return 0, false, nil
	}

	return id, err == nil, err
}

// RequestLabel records that the person's rule uses the label, for the
// admin's count of people asking for it.
func (s *Store) RequestLabel(ctx context.Context, userID int64, key string) error {
	_, err := s.exec(ctx, `
		insert into label_requests (label_id, user_id, created_at) select id, $2, $3 from labels where key = $1
		on conflict do nothing`, key, userID, s.now(ctx))

	return err
}

// AdminLabel is a label with what the admin sees of its use: how many
// people asked for it (never who), how many rules use it and how many
// stories of the last 30 days have it.
type AdminLabel struct {
	LabelInfo
	People  int `json:"people"`
	Rules   int `json:"rules"`
	Stories int `json:"stories"`
}

// AdminLabels lists every label with its counts.
func (s *Store) AdminLabels(ctx context.Context) ([]AdminLabel, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with stories as (
			select l, count(*) as n from item_enrichments e join items i on i.id = e.item_id, unnest(e.trusted_labels) l
			where coalesce(i.published_at, i.created_at) >= $1 group by l
		), used as (
			select l, count(*) as n from rules r,
				jsonb_path_query(r.dsl, 'strict $.**.label') l
			group by l
		)
		select `+labelColumns+`,
			(select count(*) from label_requests q where q.label_id = l.id),
			coalesce((select u.n from used u where u.l = to_jsonb(l.key)), 0),
			coalesce((select st.n from stories st where st.l = l.key), 0)
		from labels l left join labels m on m.id = l.merged_into
		order by l.active desc, l.key`, s.now(ctx).AddDate(0, 0, -30).UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	labels := []AdminLabel{}
	for rows.Next() {
		var l AdminLabel
		if err := rows.Scan(&l.ID, &l.Key, &l.Title, &l.Description, &l.Active, &l.Rubric, &l.MergedInto, &l.CreatedAt,
			&l.BackfillTotal, &l.BackfillDone, &l.Backfilling, &l.People, &l.Rules, &l.Stories); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}

	return labels, rows.Err()
}

// LabelArticle is a story with a label, as the admin's list of the
// label's stories shows it.
type LabelArticle struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	SourceID    int64      `json:"sourceId"`
	Source      string     `json:"source"`
	PublishedAt *time.Time `json:"publishedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// LabelArticles lists a page of the stories whose trusted labels have the
// key, newest first, and how many there are in all.
func (s *Store) LabelArticles(ctx context.Context, key string, limit, offset int) ([]LabelArticle, int, error) {
	var total int
	err := s.db(ctx).QueryRowContext(ctx,
		`select count(*) from item_enrichments where trusted_labels @> array[$1]::text[]`, key).Scan(&total)
	if err != nil || total == 0 {
		return []LabelArticle{}, total, err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, i.title, i.url, s.id, coalesce(nullif(s.title, ''), s.url), i.published_at, i.created_at
		from item_enrichments e
			join items i on i.id = e.item_id
			join sources s on s.id = i.source_id
		where e.trusted_labels @> array[$1]::text[]
		order by coalesce(i.published_at, i.created_at) desc, i.id desc
		limit $2 offset $3`, key, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	articles := []LabelArticle{}
	for rows.Next() {
		var (
			a           LabelArticle
			title       sql.NullString
			publishedAt sql.NullTime
		)
		if err := rows.Scan(&a.ID, &title, &a.URL, &a.SourceID, &a.Source, &publishedAt, &a.CreatedAt); err != nil {
			return nil, 0, err
		}
		a.Title = nullString(title)
		a.PublishedAt = nullTime(publishedAt)
		a.CreatedAt = a.CreatedAt.UTC()
		articles = append(articles, a)
	}

	return articles, total, rows.Err()
}

// SetLabelActive turns a label on or off. A label that is off is asked of
// no article, and rules naming it wait.
func (s *Store) SetLabelActive(ctx context.Context, id int64, active bool) (bool, error) {
	n, err := s.exec(ctx, `update labels set active = $2, updated_at = $3 where id = $1 and merged_into is null`,
		id, active, s.now(ctx))

	return n > 0, err
}

// MergeLabel folds label from into label into, for good: rules naming from
// name into; the labellers' answers for from (in item_labels, and so the
// stories' trusted labels) become answers for into; labels merged into
// from before now point at into, so every merged label points straight at
// a label in use; and from is turned off. SaveLabels maps an answer for a
// merged label that arrives later. Run it in a transaction.
func (s *Store) MergeLabel(ctx context.Context, from, into LabelInfo) error {
	now := s.now(ctx)
	var merged string
	err := s.db(ctx).QueryRowContext(ctx, `
		with moved as (
			update labels set active = false, merged_into = $2, updated_at = $3
			where id = $1 or merged_into = $1 returning key
		) select array_to_string(array(select key from moved order by 1), chr(31))`,
		from.ID, into.ID, now).Scan(&merged)
	if err != nil {
		return err
	}
	keys := splitList(merged)
	if _, err := s.exec(ctx, `
		insert into label_requests (label_id, user_id, created_at)
		select $2, user_id, created_at from label_requests where label_id = $1 on conflict do nothing`,
		from.ID, into.ID); err != nil {
		return err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		update item_labels set
			labels = array(select distinct case when k = any($1::text[]) then $2 else k end from unnest(labels) k order by 1),
			checked = array(select distinct case when k = any($1::text[]) then $2 else k end from unnest(checked) k order by 1),
			updated_at = $3
		where labels && $1::text[] or checked && $1::text[]
		returning item_id`, keys, into.Key, now)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if err := s.refreshTrustedLabels(ctx, ids); err != nil {
		return err
	}

	return s.renameRuleLabel(ctx, from.Key, into.Key)
}

// mergedLabels maps the keys of merged labels among keys to the label they
// were merged into; MergeLabel keeps that one level deep.
func (s *Store) mergedLabels(ctx context.Context, keys []string) (map[string]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select l.key, m.key from labels l join labels m on m.id = l.merged_into where l.key = any($1::text[])`, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	merged := map[string]string{}
	for rows.Next() {
		var from, into string
		if err := rows.Scan(&from, &into); err != nil {
			return nil, err
		}
		merged[from] = into
	}

	return merged, rows.Err()
}

// mapKeys replaces merged keys by their label's, keeping keys sorted and
// unique.
func mapKeys(keys []string, merged map[string]string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if into, ok := merged[k]; ok {
			k = into
		}
		out = append(out, k)
	}
	slices.Sort(out)

	return slices.Compact(out)
}

// StartLabelBackfill sets the label's backfill to the ready stories
// published since since that the labeller hasn't answered it for yet.
func (s *Store) StartLabelBackfill(ctx context.Context, id int64, key string, since time.Time, labeller string) (int, error) {
	var total int
	err := s.db(ctx).QueryRowContext(ctx, `
		update labels set backfill_total = (
			select count(*) from items i left join item_labels il on il.item_id = i.id and il.labeller = $5
			where i.state = 'ready' and coalesce(i.published_at, i.created_at) >= $3
				and not coalesce(il.checked @> array[$2], false) and il.error is null
		), backfill_done = 0, backfill_started_at = $4, updated_at = $4
		where id = $1 returning backfill_total`, id, key, since.UTC(), s.now(ctx), labeller).Scan(&total)

	return total, err
}

// LabelBackfillBatch returns up to limit ready stories published since
// since that the labeller hasn't answered the label for, newest first.
func (s *Store) LabelBackfillBatch(ctx context.Context, key string, since time.Time, labeller string, limit int) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id from items i
		left join item_labels il on il.item_id = i.id and il.labeller = $3
		where i.state = 'ready' and coalesce(i.published_at, i.created_at) >= $2
			and not coalesce(il.checked @> array[$1], false) and il.error is null
		order by coalesce(i.published_at, i.created_at) desc, i.id desc limit $4`,
		key, since.UTC(), labeller, limit)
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

// AddBackfillProgress counts n more stories of the label's backfill done.
func (s *Store) AddBackfillProgress(ctx context.Context, id int64, n int) error {
	_, err := s.exec(ctx, `update labels set backfill_done = least(backfill_total, backfill_done + $2) where id = $1`, id, n)

	return err
}

// FinishLabelBackfill marks the label's backfill done.
func (s *Store) FinishLabelBackfill(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `update labels set backfill_done = backfill_total where id = $1`, id)

	return err
}
