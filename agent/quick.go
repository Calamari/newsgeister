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

// The quick answers about a story.
var QuickAnswers = []QuickAnswer{
	{Key: "hype", Label: "Too much hype"},
	{Key: "machine", Label: "Looks machine-written"},
	{Key: "topic", Label: "Not my topic"},
	{Key: "score", Label: "The score seems wrong"},
	{Key: "source", Label: "Bad source"},
}

// QuickAnswerLabel is the label of a quick answer, "" for an unknown key.
func QuickAnswerLabel(key string) string {
	for _, q := range QuickAnswers {
		if q.Key == key {
			return q.Label
		}
	}

	return ""
}

// FlagThanks answers "The score seems wrong"; the person's next message in
// the conversation becomes the flag's note.
const FlagThanks = "Thanks. The story goes to the score review, where an admin looks at its scores again. If you like, write what seems wrong and send it: it goes along with the flag."

// Quick works out the quick answer with key for the story: a short message
// and proposals, each with its simulation.
func Quick(ctx context.Context, user *models.User, story Story, key string) (string, []llm.Proposal, error) {
	b, err := load(ctx, user)
	if err != nil {
		return "", nil, err
	}
	q := quick{ctx: ctx, user: user, story: story, book: b, sim: &simulator{}}
	switch key {
	case "hype":
		return q.hype()
	case "machine":
		return q.machine()
	case "topic":
		return q.topic()
	case "score":
		_, err := services.From(ctx).Store.CreateEvalFlag(ctx, user.ID, story.ID, "")
		return FlagThanks, nil, err
	case "source":
		return q.source()
	}

	return "", nil, fmt.Errorf("no quick answer %q", key)
}

type quick struct {
	ctx   context.Context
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

	return append(out, JustThisOne(q.story)), nil
}

// JustThisOne dislikes the story, without a rule.
func JustThisOne(story Story) llm.Proposal {
	return llm.Proposal{
		Kind:        llm.KindJustThisOne,
		Title:       "Just this one",
		Description: "Dislike this story, without a rule. Your likes and dislikes teach the stream what you like.",
		Effect:      "Changes no rule.",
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
		return "This story has no hype value yet, so a hype rule can't catch it. You can dislike it instead.", p, err
	}
	t := near(*h)
	var rs []rules.Rule
	if q.follows() {
		rs = append(rs, signalRule(fmt.Sprintf("Hide hype above %d from %s", t, q.sourceInName()), rules.Hype, t, q.only(), rules.Action{Type: rules.Hide}))
	}
	rs = append(rs, signalRule(fmt.Sprintf("Turn down hype above %d", t), rules.Hype, t, rules.Scope{}, rules.Action{Type: rules.Downrank, Factor: 0.5}))
	p, err := q.proposals(rs...)

	return fmt.Sprintf("This story has hype %d. These rules would catch it and stories like it.", *h), p, err
}

func (q quick) machine() (string, []llm.Proposal, error) {
	a := q.story.Signals.AI
	trusted := a != nil && !q.story.Signals.AIUnsure
	t := 70
	if trusted && *a > 1 {
		t = max(min(near(*a), 70), minAIThreshold)
	}
	rs := []rules.Rule{signalRule(fmt.Sprintf("Hide AI above %d", t), rules.AI, t, rules.Scope{}, rules.Action{Type: rules.Hide})}
	if q.follows() {
		rs = append(rs, signalRule(fmt.Sprintf("Turn down AI above %d from %s", t, q.sourceInName()), rules.AI, t, q.only(), rules.Action{Type: rules.Downrank, Factor: 0.5}))
	}
	p, err := q.proposals(rs...)
	if !trusted {
		return "No language model has rated how likely this story was machine-written with enough confidence, so an AI rule won't catch it yet. " + rules.AINote, p, err
	}

	if *a <= t {
		return fmt.Sprintf("A language model rated this story's AI likelihood %d, which is low: these rules catch stories above %d, so not this one. %s", *a, t, rules.AINote), p, err
	}

	return fmt.Sprintf("A language model rated this story's AI likelihood %d. %s", *a, rules.AINote), p, err
}

func (q quick) topic() (string, []llm.Proposal, error) {
	var rs []rules.Rule
	for _, l := range q.story.Labels {
		if len(rs) == 2 {
			break
		}
		rs = append(rs, rules.Rule{
			Version: rules.Version, Name: "Turn down " + lower(rules.LabelName(l)), Enabled: true,
			When: rules.Condition{Label: l}, Action: rules.Action{Type: rules.Downrank, Factor: 0.3},
		})
	}
	p, err := q.proposals(rs...)
	if len(rs) == 0 {
		return "This story has no labels from the language model labeller, so its topic can't be named in a rule. You can dislike it instead.", p, err
	}

	return "These rules turn down stories on this story's topics, from any source.", p, err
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
	if !q.follows() {
		return fmt.Sprintf("You don't follow %s, so there is nothing to change about it.", q.story.Source), nil, nil
	}
	weeks, err := svc.Store.SourceWeeks(q.ctx, q.user.ID, date.Now(q.ctx).Add(-stream.SimulationWindow))
	if err != nil {
		return "", nil, err
	}
	w := weeks[q.story.SourceID]
	effect := SourceLine(q.story.Source, w)

	var out []llm.Proposal
	if w.Mode != store.ModeStrongOnly {
		out = append(out, llm.Proposal{
			Kind:        llm.KindStrongOnly,
			Title:       "Only strong matches from " + q.story.Source,
			Description: fmt.Sprintf("Show only the stories from %s that are close to what you like.", q.story.Source),
			Effect:      effect,
			SourceID:    q.story.SourceID,
		})
	}
	r, _, err := check(q.ctx, q.user, q.book, rules.Rule{
		Version: rules.Version, Name: "Turn down " + q.sourceInName(), Enabled: true,
		Scope: q.only(), Action: rules.Action{Type: rules.Downrank, Factor: 0.3},
	}, nil)
	if err == nil {
		out = append(out, llm.Proposal{
			Kind: llm.KindRule, Title: r.Name, Description: rules.Explain(r, q.book.sources), Effect: effect, Rule: r.JSON(),
		})
	}
	out = append(out, llm.Proposal{
		Kind:        llm.KindUnsubscribe,
		Title:       "Unsubscribe from " + q.story.Source,
		Description: fmt.Sprintf("Remove %s from your sources. You can subscribe again on the Sources page.", q.story.Source),
		Effect:      effect,
		SourceID:    q.story.SourceID,
		Confirm:     fmt.Sprintf("Unsubscribe from %s?", q.story.Source),
	})

	return "Here is what you can do about " + q.story.Source + ".", out, nil
}

// SourceLine says what a source sent last week and how much of it the
// person read.
func SourceLine(name string, w store.SourceWeek) string {
	return fmt.Sprintf("%s sent %s last week. You read %d.", name, plural(w.Sent, "story", "stories"), w.Read)
}
