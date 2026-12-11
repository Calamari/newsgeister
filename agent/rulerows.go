package agent

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"

	"app/internal/rank"
	"app/internal/rules"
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
	rows := make([]RuleRow, len(stored))
	for i, r := range stored {
		rows[i] = RuleRow{
			ID: r.ID, Name: r.Rule.Name, Explanation: rules.Explain(r.Rule, b.sources),
			Enabled: r.Rule.Enabled, CreatedAt: r.CreatedAt,
		}
	}

	return rows, nil
}

// CountWindow is the longest time a rule's counts look back.
const CountWindow = 30 * 24 * time.Hour

// RuleCount is what an enabled rule did since it was made (at most 30 days
// back): Text is the sentence Your rules shows.
type RuleCount struct {
	rank.Effect
	Since time.Time `json:"since"`
	Text  string    `json:"text"`
}

// RuleCounts work out, for each enabled rule, what it did to the stories
// since it was made, ranked as the stream ranks them next to the person's
// other rules (the same code as the simulation). They are cached for an
// hour, and anew when the person's rules or settings change.
func RuleCounts(ctx context.Context, user *models.User) (map[int64]RuleCount, error) {
	generation, err := stream.Generation(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	stored, err := services.From(ctx).Store.Rules(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	counts := map[int64]RuleCount{}
	for _, r := range stored {
		if !r.Rule.Enabled {
			continue
		}
		key := fmt.Sprintf("rule-count:%d:%d:%d", user.ID, r.ID, generation)
		count, err := cache.Remember(ctx, key, time.Hour, func(ctx context.Context) (RuleCount, error) {
			since := r.CreatedAt
			if since.Before(now.Add(-CountWindow)) {
				since = now.Add(-CountWindow)
			}
			effect, err := stream.Simulate(ctx, user, r.Rule, r.ID, since, now)
			if err != nil {
				return RuleCount{}, err
			}

			return RuleCount{Effect: effect, Since: since, Text: countText(r.Rule, effect)}, nil
		})
		if err != nil {
			return nil, err
		}
		counts[r.ID] = count
	}

	return counts, nil
}

func countText(r rules.Rule, e rank.Effect) string {
	switch r.Action.Type {
	case rules.Hide:
		return fmt.Sprintf("hid %s since", plural(e.Hidden, "story", "stories"))
	case rules.AlwaysShow:
		return fmt.Sprintf("showed %s since", plural(e.Shown, "story", "stories"))
	case rules.Downrank:
		return fmt.Sprintf("turned down %s since", plural(e.Lowered, "story", "stories"))
	case rules.Boost:
		return fmt.Sprintf("turned up %s since", plural(e.Raised, "story", "stories"))
	}

	return ""
}
