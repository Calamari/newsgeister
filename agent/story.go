package agent

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.laravel.com/date"

	"app/internal/rank"
	"app/internal/rules"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
	"app/stream"
)

// ErrNoStory is returned for a story the person may not see.
var ErrNoStory = errors.New("no such story")

// Story is the story a conversation is about, as its tile shows it, with
// the reason it was shown.
type Story struct {
	store.StreamStory
	Why string `json:"why"`
}

// LoadStory returns the story if the person may see it.
func LoadStory(ctx context.Context, user *models.User, id int64) (Story, error) {
	svc := services.From(ctx)
	visible, err := svc.Store.ItemVisible(ctx, user.ID, id)
	if err != nil {
		return Story{}, err
	}
	if !visible {
		return Story{}, ErrNoStory
	}
	tiles, err := svc.Store.StreamStories(ctx, user.ID, []int64{id}, user.StreamSettings().SummaryLanguage)
	if err != nil {
		return Story{}, err
	}
	if len(tiles) == 0 {
		return Story{}, ErrNoStory
	}
	why, err := whyShown(ctx, user, tiles[0])

	return Story{StreamStory: tiles[0], Why: why}, err
}

// whyShown ranks the story as the stream would now, with the person's
// rules, and says why it has its place, or what keeps it out.
func whyShown(ctx context.Context, user *models.User, tile store.StreamStory) (string, error) {
	svc := services.From(ctx)
	enabled, err := svc.Store.EnabledRules(ctx, user.ID)
	if err != nil {
		return "", err
	}
	set := rules.Compile(enabled)
	at := tile.PublishedAt
	candidates, err := stream.Candidates(ctx, user, at.Add(-time.Second), at.Add(time.Second), set, true)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(candidates, func(c rank.Candidate) bool { return c.ItemID == tile.ID })
	if i < 0 {
		return lang(ctx).T("agent.notInSources", nil), nil
	}
	limits := rank.LimitsOf(user.StreamSettings())
	ranked := rank.Rank(candidates[i:i+1], limits, rank.DefaultWeights, set, date.Now(ctx))
	if len(ranked) == 1 {
		return rank.WhyIn(ranked[0], rank.DefaultWeights, legal.Lang(ctx)), nil
	}
	if out := set.Apply(rank.RuleItem(&candidates[i])); out.Hide {
		for _, m := range out.Matched {
			if r := set.Rule(m); r.Action.Type == rules.Hide {
				return lang(ctx).T("agent.ruleHides", map[string]any{"Rule": lang(ctx).Quote(r.Name)}), nil
			}
		}
	}

	return lang(ctx).T("agent.filtersHide", nil), nil
}
