// Package agent is the Agent page: a conversation about a story (or the
// stream), the person's rules beside it.
package agent

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/agent"
	llm "app/internal/ai/agent"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
	"app/stream"
)

type Filter struct {
	Item         int64 `json:"item"`
	Conversation int64 `json:"conversation"`
}

func (f *Filter) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Item, rule.Min(int64(0))),
		rule.Field(&f.Conversation, rule.Min(int64(0))),
	)
}

// Conversation is a conversation as the page shows it.
type Conversation struct {
	ID       int64                `json:"id"`
	State    string               `json:"state"`
	Messages []store.AgentMessage `json:"messages"`
}

func Index(r *web.Request) *web.Response {
	filter, err := r.Query[Filter]()
	if err != nil {
		return web.Fail(err)
	}
	svc := services.From(r)
	user := models.CurrentUser(r)

	var itemID *int64
	var conversation *Conversation
	if filter.Conversation > 0 {
		c, found, err := svc.Store.Conversation(r, user.ID, filter.Conversation)
		if err != nil {
			return web.Fail(err)
		}
		if !found {
			return web.Abort(http.StatusNotFound)
		}
		itemID = c.ItemID
		if conversation, err = load(r, c); err != nil {
			return web.Fail(err)
		}
	} else if filter.Item > 0 {
		itemID = &filter.Item
	}

	var story *agent.Story
	if itemID != nil {
		s, err := agent.LoadStory(r, user, *itemID)
		switch {
		case errors.Is(err, agent.ErrNoStory) && filter.Conversation == 0:
			return web.Abort(http.StatusNotFound)
		case err != nil && !errors.Is(err, agent.ErrNoStory):
			return web.Fail(err)
		case err == nil:
			story = &s
		}
	}

	quickAnswers := []agent.QuickAnswer{}
	if story != nil {
		for _, q := range agent.QuickAnswers {
			quickAnswers = append(quickAnswers, agent.QuickAnswer{Key: q.Key, Label: legal.Translate(r, q.Label)})
		}
		// The quick answers' proposals are simulated over stories read
		// while the person chooses one.
		stream.WarmSimulator(r, user, story.Labels)
	}

	return inertia.Render("Agent/Index", inertia.Props{
		"conversation": conversation,
		"story":        story,
		"quickAnswers": quickAnswers,
		"llm":          svc.AI.Agent() != nil,
		"rules":        func(ctx context.Context) ([]agent.RuleRow, error) { return agent.RuleRows(ctx, user) },
		"ruleCounts": inertia.Defer(func(ctx context.Context) (map[int64]agent.RuleCount, error) {
			return agent.RuleCounts(ctx, user)
		}).Rescue(),
	})
}

func load(ctx context.Context, c store.Conversation) (*Conversation, error) {
	messages, err := services.From(ctx).Store.Messages(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	// Replies stored before the agent took Markdown out show plain too.
	for i := range messages {
		switch messages[i].Role {
		case store.RoleAgent:
			messages[i].Body = llm.Plain(messages[i].Body)
		case store.RoleNotice, store.RoleChoice, store.RoleQuick:
			// Stored in English: notices come from the reply job, which
			// doesn't know the person's language.
			messages[i].Body = legal.Translate(ctx, messages[i].Body)
		}
	}

	return &Conversation{ID: c.ID, State: c.State, Messages: messages}, nil
}
