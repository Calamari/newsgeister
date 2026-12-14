package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"go.laravel.com/date"

	"app/internal/ai"
	llm "app/internal/ai/agent"
	"app/internal/rules"
	"app/models"
	"app/services"
	"app/stream"
)

// tools are the language model agent's view of one person's data, for a
// conversation about story (nil: about no story). All of them read; Propose
// checks a proposal without applying it.
type tools struct {
	user     *models.User
	story    *Story
	maxChars int
	// sim simulates the rules of one answer over the same stories.
	sim *simulator
}

var _ llm.Tools = tools{}

func (t tools) Story(ctx context.Context, untrusted func(string) string) (string, error) {
	if t.story == nil {
		return "The conversation is about the person's stream in general, not about one story.", nil
	}
	s := t.story
	var b strings.Builder
	fmt.Fprintf(&b, "Source: %s (id %d)\nPublished: %s\n", s.Source, s.SourceID, s.PublishedAt.Format("2 January 2006 15:04"))
	signal := func(name string, v *int) {
		if v == nil {
			fmt.Fprintf(&b, "%s: not scored\n", name)
			return
		}
		fmt.Fprintf(&b, "%s: %d\n", name, *v)
	}
	signal("Facts", s.Signals.Facts)
	signal("Hype", s.Signals.Hype)
	if s.Signals.AIUnsure {
		b.WriteString("AI: not rated with enough confidence (AI rules don't match it)\n")
	} else {
		signal("AI", s.Signals.AI)
	}
	if s.Type != "" {
		fmt.Fprintf(&b, "Type: %s\n", s.Type)
	}
	if len(s.Labels) > 0 {
		fmt.Fprintf(&b, "Labels: %s\n", strings.Join(s.Labels, ", "))
	} else {
		b.WriteString("Labels: none from the language model labeller\n")
	}
	fmt.Fprintf(&b, "Why it was shown: %s\n\n", s.Why)

	title, text, reserved, err := services.From(ctx).Store.ItemText(ctx, s.ID)
	if err != nil {
		return "", err
	}
	if reserved {
		// No text of it reaches a model (ADR 0009): the title and link only.
		b.WriteString("Text: not available. The publisher reserves text and data mining, so NewsGeister keeps only the title and the link; say so if asked about its content.\n\n")
		b.WriteString(untrusted("Title: " + title))
		return b.String(), nil
	}
	text, _ = ai.Trim(text, t.maxChars)
	b.WriteString(untrusted("Title: " + title + "\n\n" + s.What + "\n\n" + text))

	return b.String(), nil
}

func (t tools) Labels(ctx context.Context) (string, error) {
	labels, err := services.From(ctx).Store.ActiveLabels(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, l := range labels {
		fmt.Fprintf(&b, "%s: %s\n", l.Key, l.Description)
	}

	return b.String(), nil
}

func (t tools) Rules(ctx context.Context) (string, error) {
	svc := services.From(ctx)
	stored, err := svc.Store.Rules(ctx, t.user.ID)
	if err != nil {
		return "", err
	}
	if len(stored) == 0 {
		return "The person has no rules yet.", nil
	}
	b, err := load(ctx, t.user)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, r := range stored {
		state := "on"
		switch {
		case !r.Rule.Enabled:
			state = "off"
		case len(r.LabelsOff) > 0:
			state = "on, but a label it names is turned off, so it matches nothing"
		}
		fmt.Fprintf(&out, "- %s (%s): %s\n", r.Rule.Name, state, rules.Explain(r.Rule, b.sources))
	}

	return out.String(), nil
}

func (t tools) Sources(ctx context.Context) (string, error) {
	weeks, err := services.From(ctx).Store.SourceWeeks(ctx, t.user.ID, date.Now(ctx).Add(-stream.SimulationWindow))
	if err != nil {
		return "", err
	}
	ids := make([]int64, 0, len(weeks))
	for id := range weeks {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var b strings.Builder
	for _, id := range ids {
		w := weeks[id]
		fmt.Fprintf(&b, "- id %d, %s, mode %s: sent %d stories in the last 7 days, the person read %d\n", id, w.Name, w.Mode, w.Sent, w.Read)
	}
	if b.Len() == 0 {
		return "The person follows no sources.", nil
	}

	return b.String(), nil
}

func (t tools) Simulate(ctx context.Context, raw json.RawMessage) (string, error) {
	p, err := t.Propose(ctx, llm.Proposed{Kind: llm.KindRule, Rule: raw})
	if err != nil {
		return "The rule can't be used: " + err.Error(), nil
	}

	return p.Description + " " + p.Effect, nil
}

func (t tools) Propose(ctx context.Context, proposed llm.Proposed) (llm.Proposal, error) {
	switch proposed.Kind {
	case llm.KindJustThisOne:
		if t.story == nil {
			return llm.Proposal{}, rules.Problems{"There is no story to dislike in this conversation."}
		}
		return JustThisOne(lang(ctx), *t.story), nil
	case llm.KindRule:
	default:
		return llm.Proposal{}, rules.Problems{fmt.Sprintf("The kind %q isn't rule or just_this_one.", proposed.Kind)}
	}
	r, err := rules.Parse(proposed.Rule)
	if err != nil {
		return llm.Proposal{}, rules.Problems{err.Error()}
	}
	b, err := load(ctx, t.user)
	if err != nil {
		return llm.Proposal{}, err
	}
	r, labels, err := check(ctx, t.user, b, r, proposed.NewLabels)
	if err != nil {
		return llm.Proposal{}, err
	}

	return ruleProposal(ctx, t.user, b, t.sim, r, labels)
}
