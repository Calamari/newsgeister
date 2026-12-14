package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"

	"app/internal/rank"
	"app/internal/rules"
	"app/internal/store"
	"app/internal/text"
	"app/models"
	"app/services"
	"app/stream"
)

// RuleRow is one of the person's rules as Your rules lists it.
type RuleRow struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Explanation string    `json:"explanation"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
	// Status says what the rule's labels wait for, or is empty: a label
	// turned off (the rule matches nothing), no labeller, or the labeller
	// still checking the last 7 days for a new label.
	Status string `json:"status"`
	// LabelOff is set when the status is a label turned off: the rule has
	// no count to wait for.
	LabelOff bool `json:"labelOff"`
}

// RuleRows are the person's rules, oldest first.
func RuleRows(ctx context.Context, user *models.User) ([]RuleRow, error) {
	stored, err := services.From(ctx).Store.Rules(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	b, err := load(ctx, user)
	if err != nil {
		return nil, err
	}
	labeller := services.From(ctx).Enricher.Labeller != nil
	t := lang(ctx)
	rows := make([]RuleRow, len(stored))
	for i, r := range stored {
		rows[i] = RuleRow{
			ID: r.ID, Name: r.Rule.Name, Explanation: rules.ExplainIn(r.Rule, b.sources, t),
			Enabled: r.Rule.Enabled, CreatedAt: r.CreatedAt, Status: labelWork(t, r.Rule.Labels(), b.labels, labeller),
			LabelOff: labelOff(r.Rule.Labels(), b.labels),
		}
	}

	return rows, nil
}

// labelWork says what a rule naming keys waits for, or "": a label turned
// off (the stream then leaves the rule out, store.StoredRule.Applies), no
// language model labeller, or the labeller still checking the stories of
// the last 7 days for a label (its backfill).
func labelWork(t text.Lang, keys []string, labels map[string]store.LabelInfo, labeller bool) string {
	if len(keys) == 0 {
		return ""
	}
	for _, key := range keys {
		if l, ok := labels[key]; ok && !l.Active {
			return t.T("agent.effect.labelOff", map[string]any{"Label": t.Quote(rules.LabelName(key))})
		}
	}
	if !labeller {
		return t.T("agent.effect.noLabeller", nil)
	}
	done, total := 0, 0
	for _, key := range keys {
		if l := labels[key]; l.Backfilling {
			done, total = done+l.BackfillDone, total+l.BackfillTotal
		}
	}
	if total > 0 {
		return t.T("agent.effect.checking", map[string]any{
			"Done": done, "Stories": t.N("agent.stories", total, nil), "StoriesDative": t.N("agent.storiesDative", total, nil),
		})
	}

	return ""
}

// labelOff reports whether one of keys names a label turned off.
func labelOff(keys []string, labels map[string]store.LabelInfo) bool {
	for _, key := range keys {
		if l, ok := labels[key]; ok && !l.Active {
			return true
		}
	}

	return false
}

// CountWindow is the longest time a rule's counts look back: the stories
// of the stream window and the simulation of a proposal.
const CountWindow = stream.SimulationWindow

// RuleCount is what an enabled rule would do on its own (rank.Reach) to the
// stories since it was made, at most CountWindow back: Text is the sentence
// Your rules shows.
type RuleCount struct {
	Hidden  int       `json:"hidden"`
	Shown   int       `json:"shown"`
	Lowered int       `json:"lowered"`
	Raised  int       `json:"raised"`
	Since   time.Time `json:"since"`
	Text    string    `json:"text"`
}

// countTTL is how long a rule's count is kept: new stories arrive, and
// a change of subscriptions shows within it.
const countTTL = time.Hour

// RuleCounts work out what each rule the stream applies would do on its own, next to
// the Settings filters but none of the other rules, so that two rules that
// hide the same stories both count them. A count is cached per rule, under
// the rule and the person's settings: adding, changing or deleting a rule
// counts only that rule again, in one pass over the candidates for all the
// rules not cached.
func RuleCounts(ctx context.Context, user *models.User) (map[int64]RuleCount, error) {
	stored, err := services.From(ctx).Store.Rules(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	settings, err := json.Marshal(user.StreamSettings())
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	keys := map[int64]string{}
	var enabled []store.StoredRule
	for _, r := range stored {
		if !r.Applies() {
			continue
		}
		enabled = append(enabled, r)
		sum := sha256.Sum256(append(append(r.Rule.JSON(), 0), settings...))
		keys[r.ID] = fmt.Sprintf("rule-count:%d:%d:%x", user.ID, r.ID, sum[:8])
	}
	cached, err := cache.Many[RuleCount](ctx, slices.Collect(maps.Values(keys))...)
	if err != nil {
		return nil, err
	}
	counts := map[int64]RuleCount{}
	var missing []store.StoredRule
	for _, r := range enabled {
		if c, ok := cached[keys[r.ID]]; ok {
			counts[r.ID] = c
		} else {
			missing = append(missing, r)
		}
	}
	if len(missing) == 0 {
		return withTexts(ctx, enabled, counts), nil
	}

	since := now
	ruleList, sinces := make([]rules.Rule, len(missing)), make([]time.Time, len(missing))
	for i, r := range missing {
		ruleList[i], sinces[i] = r.Rule, r.CreatedAt
		if sinces[i].Before(now.Add(-CountWindow)) {
			sinces[i] = now.Add(-CountWindow)
		}
		if sinces[i].Before(since) {
			since = sinces[i]
		}
	}
	candidates, err := stream.Candidates(ctx, user, since, now, rules.Compile(ruleList), false)
	if err != nil {
		return nil, err
	}
	reach := rank.Reach(candidates, rank.LimitsOf(user.StreamSettings()), rank.DefaultWeights, ruleList, sinces, now)
	fresh := map[string]any{}
	for i, r := range missing {
		c := RuleCount{Hidden: reach[i].Hidden, Shown: reach[i].Shown, Lowered: reach[i].Lowered, Raised: reach[i].Raised,
			Since: sinces[i]}
		counts[r.ID] = c
		fresh[keys[r.ID]] = c
	}
	if err := cache.PutMany(ctx, fresh, countTTL); err != nil {
		return nil, err
	}

	return withTexts(ctx, enabled, counts), nil
}

// withTexts writes each count's text in the request's language; the cache
// keeps the numbers only.
func withTexts(ctx context.Context, enabled []store.StoredRule, counts map[int64]RuleCount) map[int64]RuleCount {
	t := lang(ctx)
	for _, r := range enabled {
		if c, ok := counts[r.ID]; ok {
			c.Text = countText(t, r.Rule, c, r.CreatedAt.Equal(c.Since))
			counts[r.ID] = c
		}
	}

	return counts
}

func countText(t text.Lang, r rules.Rule, c RuleCount, sinceMade bool) string {
	count := map[string]int{rules.Hide: c.Hidden, rules.AlwaysShow: c.Shown, rules.Downrank: c.Lowered, rules.Boost: c.Raised}
	n, ok := count[r.Action.Type]
	if !ok {
		return ""
	}
	when := t.T("agent.count.since", nil)
	if !sinceMade {
		when = t.T("agent.count.lastWeek", nil)
	}

	return t.N("agent.count."+r.Action.Type, n, map[string]any{"Stories": t.N("agent.stories", n, nil), "When": when})
}
