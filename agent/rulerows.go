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
	rows := make([]RuleRow, len(stored))
	for i, r := range stored {
		rows[i] = RuleRow{
			ID: r.ID, Name: r.Rule.Name, Explanation: rules.Explain(r.Rule, b.sources),
			Enabled: r.Rule.Enabled, CreatedAt: r.CreatedAt, Status: labelWork(r.Rule.Labels(), b.labels, labeller),
		}
	}

	return rows, nil
}

// labelWork says what a rule naming keys waits for, or "": a label turned
// off (the stream then leaves the rule out, store.StoredRule.Applies), no
// language model labeller, or the labeller still checking the stories of
// the last 7 days for a label (its backfill).
func labelWork(keys []string, labels map[string]store.LabelInfo, labeller bool) string {
	if len(keys) == 0 {
		return ""
	}
	for _, key := range keys {
		if l, ok := labels[key]; ok && !l.Active {
			return fmt.Sprintf("label “%s” turned off: matches nothing until it is back on", rules.LabelName(key))
		}
	}
	if !labeller {
		return "waits for labelling: without a language model labeller no story has labels yet"
	}
	done, total := 0, 0
	for _, key := range keys {
		if l := labels[key]; l.Backfilling {
			done, total = done+l.BackfillDone, total+l.BackfillTotal
		}
	}
	if total > 0 {
		return fmt.Sprintf("checking the last 7 days: %d of %s", done, plural(total, "story", "stories"))
	}

	return ""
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
		return counts, nil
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
			Since: sinces[i], Text: countText(r.Rule, reach[i], r.CreatedAt.Equal(sinces[i]))}
		counts[r.ID] = c
		fresh[keys[r.ID]] = c
	}

	return counts, cache.PutMany(ctx, fresh, countTTL)
}

func countText(r rules.Rule, e rank.RuleReach, sinceMade bool) string {
	when := "since"
	if !sinceMade {
		when = "in the last 7 days"
	}
	switch r.Action.Type {
	case rules.Hide:
		return fmt.Sprintf("would hide %s %s", plural(e.Hidden, "story", "stories"), when)
	case rules.AlwaysShow:
		return fmt.Sprintf("would show %s %s that your settings hide", plural(e.Shown, "story", "stories"), when)
	case rules.Downrank:
		return fmt.Sprintf("would turn down %s %s", plural(e.Lowered, "story", "stories"), when)
	case rules.Boost:
		return fmt.Sprintf("would turn up %s %s", plural(e.Raised, "story", "stories"), when)
	}

	return ""
}
