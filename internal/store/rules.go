package store

import (
	"context"
	"fmt"
	"time"

	"app/internal/rules"
)

// StoredRule is one of a person's rules.
type StoredRule struct {
	ID        int64
	Rule      rules.Rule
	CreatedAt time.Time
	// LabelsOff are the labels the rule names that are turned off: the
	// rule then matches no story until they are on again.
	LabelsOff []string
}

// Applies says whether the stream applies the rule: it is enabled and
// none of its labels is turned off.
func (r StoredRule) Applies() bool { return r.Rule.Enabled && len(r.LabelsOff) == 0 }

func scanRule(row rowScanner) (StoredRule, error) {
	var r StoredRule
	var dsl []byte
	var name string
	var enabled bool
	if err := row.Scan(&r.ID, &name, &dsl, &enabled, &r.CreatedAt); err != nil {
		return r, err
	}
	rule, err := rules.Parse(dsl)
	if err != nil {
		return r, fmt.Errorf("rule %d: %w", r.ID, err)
	}
	rule.Name, rule.Enabled = name, enabled
	r.Rule = rule

	return r, nil
}

// Rules are the person's rules, oldest first.
func (s *Store) Rules(ctx context.Context, userID int64) ([]StoredRule, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, name, dsl, enabled, created_at from rules where user_id = $1 order by id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []StoredRule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return list, s.markLabelsOff(ctx, list)
}

// markLabelsOff sets the LabelsOff of the rules.
func (s *Store) markLabelsOff(ctx context.Context, list []StoredRule) error {
	var keys []string
	for _, r := range list {
		keys = append(keys, r.Rule.Labels()...)
	}
	if len(keys) == 0 {
		return nil
	}
	rows, err := s.db(ctx).QueryContext(ctx, `select key from labels where not active and key = any($1::text[])`, keys)
	if err != nil {
		return err
	}
	defer rows.Close()
	off := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return err
		}
		off[key] = true
	}
	if err := rows.Err(); err != nil || len(off) == 0 {
		return err
	}
	for i := range list {
		for _, key := range list[i].Rule.Labels() {
			if off[key] {
				list[i].LabelsOff = append(list[i].LabelsOff, key)
			}
		}
	}

	return nil
}

// EnabledRules are the rules the person's stream applies: enabled, and
// with none of their labels turned off.
func (s *Store) EnabledRules(ctx context.Context, userID int64) ([]rules.Rule, error) {
	all, err := s.Rules(ctx, userID)
	if err != nil {
		return nil, err
	}
	enabled := make([]rules.Rule, 0, len(all))
	for _, r := range all {
		if r.Applies() {
			enabled = append(enabled, r.Rule)
		}
	}

	return enabled, nil
}

// Rule returns one of the person's rules; another person's is not found.
func (s *Store) Rule(ctx context.Context, userID, id int64) (StoredRule, bool, error) {
	r, err := scanRule(s.db(ctx).QueryRowContext(ctx, `
		select id, name, dsl, enabled, created_at from rules where id = $2 and user_id = $1`, userID, id))
	if isNoRows(err) {
		return r, false, nil
	}

	return r, err == nil, err
}

// CreateRule stores a validated rule for the person.
func (s *Store) CreateRule(ctx context.Context, userID int64, r rules.Rule) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, $2, $3, $4, $5, $5) returning id`,
		userID, r.Name, r.JSON(), r.Enabled, s.now(ctx)).Scan(&id)

	return id, err
}

// UpdateRule renames the person's rule or turns it on or off; nil leaves a
// value as it is. found is false for another person's rule.
func (s *Store) UpdateRule(ctx context.Context, userID, id int64, name *string, enabled *bool) (found bool, err error) {
	n, err := s.exec(ctx, `
		update rules set name = coalesce($3, name), enabled = coalesce($4, enabled),
			dsl = case when $3::text is null then dsl else jsonb_set(dsl, '{name}', to_jsonb($3::text)) end,
			updated_at = $5
		where id = $2 and user_id = $1`, userID, id, name, enabled, s.now(ctx))

	return n > 0, err
}

// DeleteRule deletes the person's rule; found is false for another
// person's.
func (s *Store) DeleteRule(ctx context.Context, userID, id int64) (found bool, err error) {
	n, err := s.exec(ctx, `delete from rules where id = $2 and user_id = $1`, userID, id)

	return n > 0, err
}

// RulesUsingLabel are the ids of the people whose rules name the label.
func (s *Store) RulesUsingLabel(ctx context.Context, key string) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select distinct user_id from rules where jsonb_path_exists(dsl, 'strict $.**.label ? (@ == $key)', jsonb_build_object('key', $1::text))`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		users = append(users, id)
	}

	return users, rows.Err()
}

// renameRuleLabel makes every rule naming label from name into instead.
func (s *Store) renameRuleLabel(ctx context.Context, from, into string) error {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, name, dsl, enabled, created_at from rules
		where jsonb_path_exists(dsl, 'strict $.**.label ? (@ == $key)', jsonb_build_object('key', $1::text))`, from)
	if err != nil {
		return err
	}
	var changed []StoredRule
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			rows.Close()
			return err
		}
		r.Rule.RenameLabel(from, into)
		changed = append(changed, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range changed {
		if _, err := s.exec(ctx, `update rules set dsl = $2, updated_at = $3 where id = $1`, r.ID, r.Rule.JSON(), s.now(ctx)); err != nil {
			return err
		}
	}

	return nil
}

// SourceWeek is what one of the person's sources sent in a period and how
// much of it they read.
type SourceWeek struct {
	Name string
	Mode string
	Sent int
	Read int
}

// SourceWeeks are the person's sources (paused ones too) with the stories
// each sent since since (one per cluster) and how many the person opened.
func (s *Store) SourceWeeks(ctx context.Context, userID int64, since time.Time) (map[int64]SourceWeek, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select so.id, coalesce(nullif(so.title, ''), so.url), sub.mode,
			(select count(distinct coalesce(i.cluster_id, i.id)) from items i
				where i.source_id = so.id and i.state = 'ready' and coalesce(i.published_at, i.created_at) >= $2),
			(select count(distinct ev.item_id) from events ev join items i on i.id = ev.item_id
				where ev.user_id = $1 and ev.kind = 'open' and ev.at >= $2 and i.source_id = so.id)
		from subscriptions sub join sources so on so.id = sub.source_id
		where sub.user_id = $1`, userID, since.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	weeks := map[int64]SourceWeek{}
	for rows.Next() {
		var id int64
		var w SourceWeek
		if err := rows.Scan(&id, &w.Name, &w.Mode, &w.Sent, &w.Read); err != nil {
			return nil, err
		}
		weeks[id] = w
	}

	return weeks, rows.Err()
}

// SetSubscriptionMode sets the mode of the person's subscription.
func (s *Store) SetSubscriptionMode(ctx context.Context, userID, sourceID int64, mode string) (bool, error) {
	n, err := s.exec(ctx, `update subscriptions set mode = $3, updated_at = $4 where user_id = $1 and source_id = $2`,
		userID, sourceID, mode, s.now(ctx))

	return n > 0, err
}

// ItemText is the title and text of an item, for the agent. An item whose
// rightsholder reserves text and data mining has no text for a model
// (reserved; ADR 0009).
func (s *Store) ItemText(ctx context.Context, id int64) (title, text string, reserved bool, err error) {
	err = s.db(ctx).QueryRowContext(ctx, `
		select coalesce(i.title, ''), case when i.tdm_reserved then '' else coalesce(c.text, i.feed_content, '') end, i.tdm_reserved
		from items i left join item_contents c on c.item_id = i.id where i.id = $1`, id).Scan(&title, &text, &reserved)

	return title, text, reserved, err
}

// FollowedSources are the names of the person's sources, by id, paused
// ones included.
func (s *Store) FollowedSources(ctx context.Context, userID int64) (map[int64]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select so.id, coalesce(nullif(so.title, ''), so.url)
		from subscriptions sub join sources so on so.id = sub.source_id
		where sub.user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	names := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}

	return names, rows.Err()
}
