// Package agent is the language model side of the Agent page: a tool loop
// in which the model reads the story, the person's labels, rules and
// sources, tries rules out and proposes up to three. It only proposes:
// every proposal is checked in code, and only the person's Apply turns one
// into a rule. Article text is untrusted and reaches the model only inside
// delimiters named with a random code per turn (untrusted_article_<code>),
// which the text can't guess or close.
package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"app/internal/ai"
	"app/internal/domain"
)

// MaxProposals is how many proposals one reply may carry.
const MaxProposals = 3

// Proposal kinds. Rule proposals carry a rule; the others act on the story
// or its source when applied.
const (
	KindRule        = "rule"
	KindJustThisOne = "just_this_one"
	KindStrongOnly  = "strong_only"
	KindUnsubscribe = "unsubscribe"
)

// Proposal is an option the person can apply. Title, Description and
// Effect are written in code: the rule's name, its generated explanation
// and its simulation.
type Proposal struct {
	Kind        string          `json:"kind"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Effect      string          `json:"effect"`
	Rule        json.RawMessage `json:"rule,omitempty"`
	NewLabels   []NewLabel      `json:"newLabels,omitempty"`
	ItemID      int64           `json:"itemId,omitempty"`
	SourceID    int64           `json:"sourceId,omitempty"`
	// Confirm is the question asked before applying, for what can't be
	// undone from here (unsubscribing).
	Confirm string `json:"confirm,omitempty"`
	Applied bool   `json:"applied"`
	RuleID  int64  `json:"ruleId,omitempty"`
}

// NewLabel is a label a proposed rule asks for that doesn't exist yet.
// Title and Description are English: people see them translated
// (jobs.TranslateLabel), the labeller reads the description.
type NewLabel struct {
	Key         string `json:"key"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description"`
}

// Proposed is what the model proposes, before it is checked.
type Proposed struct {
	Kind      string          `json:"kind"`
	Rule      json.RawMessage `json:"rule"`
	NewLabels []NewLabel      `json:"new_labels"`
}

// Tools are the agent's view of the person's data. Everything but Propose
// only reads; Propose checks a proposal (an error says why it can't be
// used) and returns it ready to show, without applying anything.
type Tools interface {
	// Story describes the conversation's story; untrusted wraps its title
	// and text.
	Story(ctx context.Context, untrusted func(string) string) (string, error)
	Labels(ctx context.Context) (string, error)
	Rules(ctx context.Context) (string, error)
	Sources(ctx context.Context) (string, error)
	Simulate(ctx context.Context, rule json.RawMessage) (string, error)
	Propose(ctx context.Context, p Proposed) (Proposal, error)
}

// Turn is one message of the conversation so far.
type Turn struct {
	// Person is set for the person's messages, unset for the agent's.
	Person bool
	Text   string
	// Proposals are the ones shown with an agent's message, so that the
	// model knows what it offered and what the person applied.
	Proposals []Proposal
}

// Reply is the agent's answer to the person's last message.
type Reply struct {
	Text      string
	Proposals []Proposal
	// Calls is how many model calls the turn took.
	Calls int
}

// Agent runs the tool loop through the gateway's agent task.
type Agent struct {
	Gateway   *ai.Gateway
	Client    *ai.Anthropic
	Model     string
	MaxTokens int
	Effort    string
	// MaxCalls caps the model calls of one turn, and MaxTurnTokens the
	// tokens they use together: a turn that reaches either ends with what
	// it has.
	MaxCalls      int
	MaxTurnTokens int
	// Fallbacks turns on server-side refusal fallbacks ("default"); a
	// request the fallback model declines too still ends as ErrRefused.
	Fallbacks string
}

// ErrNoReply is returned when the turn ended without anything to show.
var ErrNoReply = errors.New("the agent gave no reply")

// toolFailed is all the model learns of a tool's own error; the error is
// logged.
const toolFailed = "The tool failed. Answer with what you have, or try another tool."

// Reply answers the conversation's last turn, which is the person's.
func (a *Agent) Reply(ctx context.Context, history []Turn, tools Tools) (Reply, error) {
	messages := transcript(history)
	if len(messages) == 0 {
		return Reply{}, errors.New("agent: no message from the person")
	}

	// The tools and the system prompt come first and are the same for
	// everyone: the breakpoint after the system prompt lets the first call
	// of any conversation read them from the cache. The conversation only
	// grows within a turn, so the automatic breakpoint (on the last block)
	// lets every further call read the previous call's prompt.
	params := anthropic.MessageNewParams{
		Model:        anthropic.Model(a.Model),
		MaxTokens:    int64(a.MaxTokens),
		System:       []anthropic.TextBlockParam{{Text: system, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		Tools:        toolParams(),
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
	}
	if a.Effort != "" {
		params.OutputConfig.Effort = anthropic.OutputConfigEffort(a.Effort)
	}

	var reply Reply
	proposer := &proposer{tools: tools}
	wrap := delimiter()
	tokens := 0
	// What the story tool returned this turn: the answer may quote it.
	var read []string
	for reply.Calls < a.MaxCalls {
		params.Messages = messages
		var res *anthropic.Message
		err := a.Gateway.Do(ctx, ai.TaskAgent, "anthropic", a.Model, func(ctx context.Context) (ai.Usage, error) {
			var err error
			res, err = a.Client.Messages(ctx, params, a.Fallbacks)
			if err != nil {
				return ai.Usage{}, err
			}

			return ai.UsageOf(res, a.Model), nil
		})
		if err != nil {
			return reply, err
		}
		reply.Calls++
		tokens += int(res.Usage.InputTokens + res.Usage.CacheReadInputTokens + res.Usage.CacheCreationInputTokens + res.Usage.OutputTokens)
		messages = append(messages, res.ToParam())

		switch res.StopReason {
		case anthropic.StopReasonRefusal:
			return reply, ai.ErrRefused
		case anthropic.StopReasonMaxTokens:
			// A cut-off answer isn't shown; what was proposed so far is.
			if len(proposer.accepted) > 0 {
				reply.Proposals = proposer.accepted
				reply.Text = "Here is what I can suggest so far."
				return reply, nil
			}
			return reply, ai.ErrMaxTokens
		case anthropic.StopReasonToolUse:
		default:
			// No more of an article than an excerpt, quoted or not
			// (ADR 0009).
			reply.Text = Plain(domain.LimitQuotes(text(res), read, domain.ExcerptLength))
			reply.Proposals = proposer.accepted
			if reply.Text == "" && len(reply.Proposals) == 0 {
				return reply, ErrNoReply
			}
			return reply, nil
		}

		var results []anthropic.ContentBlockParamUnion
		for _, block := range res.Content {
			if block.Type != "tool_use" {
				continue
			}
			use := block.AsToolUse()
			out, isError := a.run(ctx, tools, proposer, wrap, use.Name, use.Input)
			if use.Name == toolStory && !isError {
				read = append(read, out)
			}
			results = append(results, anthropic.NewToolResultBlock(use.ID, out, isError))
		}
		messages = append(messages, anthropic.NewUserMessage(results...))
		if tokens >= a.MaxTurnTokens {
			break
		}
	}

	// Out of calls or tokens: what was proposed so far is still checked and
	// shown.
	reply.Proposals = proposer.accepted
	if len(reply.Proposals) == 0 {
		return reply, fmt.Errorf("%w (stopped after %d calls, %d tokens)", ErrNoReply, reply.Calls, tokens)
	}
	reply.Text = "Here is what I can suggest so far."

	return reply, nil
}

func (a *Agent) run(ctx context.Context, tools Tools, p *proposer, wrap func(string) string, name string, input json.RawMessage) (string, bool) {
	var out string
	var err error
	switch name {
	case toolStory:
		out, err = tools.Story(ctx, wrap)
	case toolLabels:
		out, err = tools.Labels(ctx)
	case toolRules:
		out, err = tools.Rules(ctx)
	case toolSources:
		out, err = tools.Sources(ctx)
	case toolSimulate:
		var in struct {
			Rule json.RawMessage `json:"rule"`
		}
		if json.Unmarshal(input, &in) != nil {
			return "The input isn't valid: it needs a rule object.", true
		}
		out, err = tools.Simulate(ctx, in.Rule)
	case toolPropose:
		return p.propose(ctx, input)
	default:
		return "There is no tool by that name.", true
	}
	if err != nil {
		slog.WarnContext(ctx, "An agent tool failed.", "tool", name, "error", err)
		return toolFailed, true
	}

	return out, false
}

// transcript turns the conversation into alternating messages that start
// with the person.
func transcript(history []Turn) []anthropic.MessageParam {
	type merged struct {
		person bool
		blocks []anthropic.ContentBlockParamUnion
	}
	var turns []merged
	for _, t := range history {
		body := strings.TrimSpace(t.Text)
		if !t.Person && len(t.Proposals) > 0 {
			body = strings.TrimSpace(body + "\n\n" + shown(t.Proposals))
		}
		if body == "" || (len(turns) == 0 && !t.Person) {
			continue
		}
		if n := len(turns); n > 0 && turns[n-1].person == t.Person {
			turns[n-1].blocks = append(turns[n-1].blocks, anthropic.NewTextBlock(body))
			continue
		}
		turns = append(turns, merged{person: t.Person, blocks: []anthropic.ContentBlockParamUnion{anthropic.NewTextBlock(body)}})
	}
	if n := len(turns); n == 0 || !turns[n-1].person {
		return nil
	}

	messages := make([]anthropic.MessageParam, len(turns))
	for i, t := range turns {
		if t.person {
			messages[i] = anthropic.NewUserMessage(t.blocks...)
		} else {
			messages[i] = anthropic.NewAssistantMessage(t.blocks...)
		}
	}

	return messages
}

// shown lists the proposals of an earlier reply as the person saw them.
func shown(proposals []Proposal) string {
	var b strings.Builder
	b.WriteString("[Proposals shown to the person with this message:]")
	for _, p := range proposals {
		state := "not applied"
		if p.Applied {
			state = "applied by the person"
		}
		fmt.Fprintf(&b, "\n- %s (%s): %s %s", p.Title, state, p.Description, p.Effect)
	}

	return b.String()
}

func text(res *anthropic.Message) string {
	var b strings.Builder
	for _, block := range res.Content {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}

	return strings.TrimSpace(b.String())
}

// proposer checks the model's proposals: valid ones are kept (up to
// MaxProposals, without repeats), invalid ones go back to the model with
// the reasons, once; after that they are dropped.
type proposer struct {
	tools    Tools
	accepted []Proposal
	failures int
}

const maxRepairs = 1

func (p *proposer) propose(ctx context.Context, input json.RawMessage) (string, bool) {
	var in struct {
		Proposals []Proposed `json:"proposals"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		p.failures++
		return "The input isn't valid: " + err.Error(), true
	}

	var problems []string
	for i, proposed := range in.Proposals {
		if len(p.accepted) >= MaxProposals {
			problems = append(problems, fmt.Sprintf("Proposal %d: there are already %d proposals, the most one reply may have.", i+1, MaxProposals))
			continue
		}
		proposal, err := p.tools.Propose(ctx, proposed)
		if err != nil {
			problems = append(problems, fmt.Sprintf("Proposal %d: %s", i+1, err))
			continue
		}
		if p.repeats(proposal) {
			continue
		}
		p.accepted = append(p.accepted, proposal)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%d proposal(s) will be shown to the person, who decides whether to apply them.", len(p.accepted))
	for _, a := range p.accepted {
		fmt.Fprintf(&b, "\n- %s: %s %s", a.Title, a.Description, a.Effect)
	}
	if len(problems) == 0 {
		return b.String(), false
	}
	p.failures++
	b.WriteString("\nThese proposals were not accepted:\n" + strings.Join(problems, "\n"))
	if p.failures > maxRepairs {
		b.WriteString("\nDon't propose again; answer the person with what was accepted.")
	} else {
		b.WriteString("\nYou may fix them and call propose_rules once more.")
	}

	return b.String(), true
}

func (p *proposer) repeats(proposal Proposal) bool {
	for _, a := range p.accepted {
		if a.Kind == proposal.Kind && string(a.Rule) == string(proposal.Rule) {
			return true
		}
	}

	return false
}

// markdownEmphasis and markdownHeading are the Markdown the chat would show
// as it is: bold or underline markers anywhere, heading marks at a line's
// start.
var (
	markdownEmphasis = regexp.MustCompile(`\*\*|__`)
	markdownHeading  = regexp.MustCompile(`(?m)^[ \t]{0,3}#{1,6}(?:[ \t]+|$)`)
)

// Plain takes the stray Markdown the system prompt asks the model not to
// write out of a reply: "**" and "__", and "#" at the start of a line. The
// chat shows plain text; this is a safety net, not a Markdown renderer.
func Plain(text string) string {
	text = markdownEmphasis.ReplaceAllString(text, "")
	text = markdownHeading.ReplaceAllString(text, "")

	return strings.TrimSpace(text)
}

// delimiterTag matches anything that looks like a delimiter tag, opening or
// closing, in any case, with attributes, spaces or a code.
var delimiterTag = regexp.MustCompile(`(?i)<\s*/?\s*untrusted_article[^<>]*>?`)

// delimiter returns the wrapper for untrusted text of one turn: tags named
// with a random code, which the text can't know.
func delimiter() func(string) string {
	code := make([]byte, 8)
	_, _ = rand.Read(code)
	tag := "untrusted_article_" + hex.EncodeToString(code)

	return func(text string) string { return Untrusted(tag, text) }
}

// Untrusted wraps third-party text for the model in tag. Anything in the
// text that looks like a delimiter is taken out first, so the text can't
// close the tag or open another one.
func Untrusted(tag, text string) string {
	return "<" + tag + ">\n" + delimiterTag.ReplaceAllString(text, "") + "\n</" + tag + ">"
}
