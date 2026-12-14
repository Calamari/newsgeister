package agent

import (
	"context"
	"fmt"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/date"

	llm "app/internal/ai/agent"
	"app/internal/rules"
	"app/internal/store"
	"app/internal/text"
	"app/legal"
	"app/models"
	"app/services"
	"app/stream"
)

// QuickAnswer is a reply the person can pick instead of writing. Quick
// answers are worked out in code, without a language model.
type QuickAnswer struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// quickKeys are the quick answers about a story, in their order.
var quickKeys = []string{"hype", "machine", "topic", "score", "source"}

// QuickAnswers are the quick answers about a story in the request's
// language.
func QuickAnswers(ctx context.Context) []QuickAnswer {
	t := lang(ctx)
	out := make([]QuickAnswer, len(quickKeys))
	for i, key := range quickKeys {
		out[i] = QuickAnswer{Key: key, Label: t.T("agent.quick."+key, nil)}
	}

	return out
}

// QuickAnswerLabel is the label of a quick answer in the request's
// language, "" for an unknown key.
func QuickAnswerLabel(ctx context.Context, key string) string {
	for _, q := range QuickAnswers(ctx) {
		if q.Key == key {
			return q.Label
		}
	}

	return ""
}

// isFlagThanks reports whether body is the answer to "The score seems
// wrong", in any language: the person's next message in the conversation
// becomes the flag's note.
func isFlagThanks(body string) bool {
	for _, code := range text.Languages() {
		if body == text.In(code).T("agent.flagThanks", nil) {
			return true
		}
	}

	return false
}

// lang is the request's language for the agent's sentences.
func lang(ctx context.Context) text.Lang {
	return text.In(legal.Lang(ctx))
}

// Quick works out the quick answer with key for the story: a short message
// and proposals, each with its simulation.
func Quick(ctx context.Context, user *models.User, story Story, key string) (string, []llm.Proposal, error) {
	b, err := load(ctx, user)
	if err != nil {
		return "", nil, err
	}
	q := quick{ctx: ctx, t: lang(ctx), user: user, story: story, book: b, sim: &simulator{}}
	switch key {
	case "hype":
		return q.hype()
	case "machine":
		return q.machine()
	case "topic":
		return q.topic()
	case "score":
		_, err := services.From(ctx).Store.CreateEvalFlag(ctx, user.ID, story.ID, "")
		return lang(ctx).T("agent.flagThanks", nil), nil, err
	case "source":
		return q.source()
	}

	return "", nil, fmt.Errorf("no quick answer %q", key)
}

type quick struct {
	ctx   context.Context
	t     text.Lang
	user  *models.User
	story Story
	book  book
	sim   *simulator
}

func (q quick) follows() bool {
	_, ok := q.book.sources[q.story.SourceID]
	return ok
}

// proposals checks and simulates the rules, then adds "Just this one".
func (q quick) proposals(rs ...rules.Rule) ([]llm.Proposal, error) {
	var out []llm.Proposal
	for _, r := range rs {
		r, labels, err := check(q.ctx, q.user, q.book, r, nil)
		if err != nil {
			continue
		}
		p, err := ruleProposal(q.ctx, q.user, q.book, q.sim, r, labels)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}

	return append(out, JustThisOne(q.t, q.story)), nil
}

// JustThisOne dislikes the story, without a rule.
func JustThisOne(t text.Lang, story Story) llm.Proposal {
	return llm.Proposal{
		Kind:        llm.KindJustThisOne,
		Title:       t.T("agent.proposal.justThisOne", nil),
		Description: t.T("agent.proposal.justThisOneText", nil),
		Effect:      t.T("agent.proposal.noRule", nil),
		ItemID:      story.ID,
	}
}

func signalRule(name string, signal string, above int, scope rules.Scope, action rules.Action) rules.Rule {
	return rules.Rule{
		Version: rules.Version, Name: name, Enabled: true,
		When:  rules.Condition{Signal: signal, Gt: &above},
		Scope: scope, Action: action,
	}
}

// near is a round threshold just below a value, so that a rule built on it
// catches the story: hype 78 gives "above 70".
func near(value int) int {
	t := (value - 1) / 10 * 10
	if t < 10 {
		t = max(value-1, 1)
	}

	return t
}

func (q quick) only() rules.Scope { return rules.Scope{Sources: []int64{q.story.SourceID}} }

// maxSourceInName keeps rule names with a source's name within
// rules.MaxNameLength, so that a long name doesn't make the rule invalid.
const maxSourceInName = 45

// sourceInName is the story's source name as a rule name shows it.
func (q quick) sourceInName() string {
	name := q.story.Source
	if utf8.RuneCountInString(name) <= maxSourceInName {
		return name
	}

	return string([]rune(name)[:maxSourceInName-1]) + "…"
}

// minAIThreshold is the lowest AI value a quick answer's rule hides above:
// below it, a value says little about how a story was written.
const minAIThreshold = 60

func (q quick) hype() (string, []llm.Proposal, error) {
	h := q.story.Signals.Hype
	if h == nil || *h <= 1 {
		p, err := q.proposals()
		return q.t.T("agent.hypeNone", nil), p, err
	}
	t := near(*h)
	var rs []rules.Rule
	if q.follows() {
		rs = append(rs, signalRule(q.name("hideHypeFrom", t), rules.Hype, t, q.only(), rules.Action{Type: rules.Hide}))
	}
	rs = append(rs, signalRule(q.name("turnDownHype", t), rules.Hype, t, rules.Scope{}, rules.Action{Type: rules.Downrank, Factor: 0.5}))
	p, err := q.proposals(rs...)

	return q.t.T("agent.hypeIs", map[string]any{"Hype": *h}), p, err
}

func (q quick) machine() (string, []llm.Proposal, error) {
	a := q.story.Signals.AI
	trusted := a != nil && !q.story.Signals.AIUnsure
	t := 70
	if trusted && *a > 1 {
		t = max(min(near(*a), 70), minAIThreshold)
	}
	rs := []rules.Rule{signalRule(q.name("hideAI", t), rules.AI, t, rules.Scope{}, rules.Action{Type: rules.Hide})}
	if q.follows() {
		rs = append(rs, signalRule(q.name("turnDownAIFrom", t), rules.AI, t, q.only(), rules.Action{Type: rules.Downrank, Factor: 0.5}))
	}
	p, err := q.proposals(rs...)
	note := q.t.T("rule.aiNote", nil)
	if !trusted {
		return q.t.T("agent.aiUnsure", map[string]any{"Note": note}), p, err
	}

	if *a <= t {
		return q.t.T("agent.aiLow", map[string]any{"AI": *a, "Threshold": t, "Note": note}), p, err
	}

	return q.t.T("agent.aiIs", map[string]any{"AI": *a, "Note": note}), p, err
}

func (q quick) topic() (string, []llm.Proposal, error) {
	var rs []rules.Rule
	for _, l := range q.story.Labels {
		if len(rs) == 2 {
			break
		}
		rs = append(rs, rules.Rule{
			Version: rules.Version, Name: q.t.T("agent.name.turnDownLabel", map[string]any{"Label": q.labelInName(l)}), Enabled: true,
			When: rules.Condition{Label: l}, Action: rules.Action{Type: rules.Downrank, Factor: 0.3},
		})
	}
	p, err := q.proposals(rs...)
	if len(rs) == 0 {
		return q.t.T("agent.topicNone", nil), p, err
	}

	return q.t.T("agent.topicRules", nil), p, err
}

// labelInName is a label's name as it reads mid-sentence: lowercased,
// except in German, which capitalises nouns.
func (q quick) labelInName(key string) string {
	if q.t.Code() == "de" {
		return rules.LabelName(key)
	}

	return lower(rules.LabelName(key))
}

// lower lowercases the first letter, as a label's name reads mid-sentence.
func lower(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}

	return string(unicode.ToLower(r)) + s[n:]
}

func (q quick) source() (string, []llm.Proposal, error) {
	svc := services.From(q.ctx)
	src := map[string]any{"Source": q.story.Source}
	if !q.follows() {
		return q.t.T("agent.notFollowing", src), nil, nil
	}
	weeks, err := svc.Store.SourceWeeks(q.ctx, q.user.ID, date.Now(q.ctx).Add(-stream.SimulationWindow))
	if err != nil {
		return "", nil, err
	}
	w := weeks[q.story.SourceID]
	effect := SourceLine(q.t, q.story.Source, w)

	var out []llm.Proposal
	if w.Mode != store.ModeStrongOnly {
		out = append(out, llm.Proposal{
			Kind:        llm.KindStrongOnly,
			Title:       q.t.T("agent.proposal.strongOnly", src),
			Description: q.t.T("agent.proposal.strongOnlyText", src),
			Effect:      effect,
			SourceID:    q.story.SourceID,
		})
	}
	r, _, err := check(q.ctx, q.user, q.book, rules.Rule{
		Version: rules.Version, Name: q.t.T("agent.name.turnDownSource", map[string]any{"Source": q.sourceInName()}), Enabled: true,
		Scope: q.only(), Action: rules.Action{Type: rules.Downrank, Factor: 0.3},
	}, nil)
	if err == nil {
		out = append(out, llm.Proposal{
			Kind: llm.KindRule, Title: r.Name, Description: rules.ExplainIn(r, q.book.sources, q.t), Effect: effect, Rule: r.JSON(),
		})
	}
	out = append(out, llm.Proposal{
		Kind:        llm.KindUnsubscribe,
		Title:       q.t.T("agent.proposal.unsubscribe", src),
		Description: q.t.T("agent.proposal.unsubscribeText", src),
		Effect:      effect,
		SourceID:    q.story.SourceID,
		Confirm:     q.t.T("agent.proposal.unsubscribeConfirm", src),
	})

	return q.t.T("agent.sourceIntro", src), out, nil
}

// name is a quick answer's rule name with its threshold and the story's
// source.
func (q quick) name(id string, value int) string {
	return q.t.T("agent.name."+id, map[string]any{"Value": value, "Source": q.sourceInName()})
}

// SourceLine says what a source sent last week and how much of it the
// person read.
func SourceLine(t text.Lang, name string, w store.SourceWeek) string {
	return t.T("agent.sourceLine", map[string]any{"Source": name, "Stories": t.N("agent.stories", w.Sent, nil), "Read": w.Read})
}
