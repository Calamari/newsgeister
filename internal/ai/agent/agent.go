// Package agent is the language model side of the Agent page: a tool loop
// in which the model reads the story, the person's labels, rules and
// sources, tries rules out and proposes up to three. It only proposes:
// every proposal is checked in code, and only the person's Apply turns one
// into a rule. Article text is untrusted and reaches the model only inside
// <untrusted_article> delimiters.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"app/internal/ai"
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
type NewLabel struct {
	Key         string `json:"key"`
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
	Story(ctx context.Context) (string, error)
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
}

// ErrNoReply is returned when the turn ended without anything to show.
var ErrNoReply = errors.New("the agent gave no reply")

// Reply answers the conversation's last turn, which is the person's.
func (a *Agent) Reply(ctx context.Context, history []Turn, tools Tools) (Reply, error) {
	messages := transcript(history)
	if len(messages) == 0 {
		return Reply{}, errors.New("agent: no message from the person")
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(a.Model),
		MaxTokens: int64(a.MaxTokens),
		System:    []anthropic.TextBlockParam{{Text: system}},
		Tools:     toolParams(),
	}
	if a.Effort != "" {
		params.OutputConfig.Effort = anthropic.OutputConfigEffort(a.Effort)
	}

	var reply Reply
	proposer := &proposer{tools: tools}
	tokens := 0
	for reply.Calls < a.MaxCalls {
		params.Messages = messages
		var res *anthropic.Message
		err := a.Gateway.Do(ctx, ai.TaskAgent, "anthropic", a.Model, func(ctx context.Context) (ai.Usage, error) {
			var err error
			res, err = a.Client.Messages(ctx, params)
			if err != nil {
				return ai.Usage{}, err
			}

			return ai.Tokens(int(res.Usage.InputTokens), int(res.Usage.OutputTokens)), nil
		})
		if err != nil {
			return reply, err
		}
		reply.Calls++
		tokens += int(res.Usage.InputTokens + res.Usage.OutputTokens)
		messages = append(messages, res.ToParam())

		switch res.StopReason {
		case anthropic.StopReasonRefusal:
			return reply, ai.ErrRefused
		case anthropic.StopReasonToolUse:
		default:
			reply.Text = text(res)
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
			out, isError := a.run(ctx, tools, proposer, use.Name, use.Input)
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

func (a *Agent) run(ctx context.Context, tools Tools, p *proposer, name string, input json.RawMessage) (string, bool) {
	var out string
	var err error
	switch name {
	case toolStory:
		out, err = tools.Story(ctx)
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
		if err = json.Unmarshal(input, &in); err == nil {
			out, err = tools.Simulate(ctx, in.Rule)
		}
	case toolPropose:
		return p.propose(ctx, input)
	default:
		return fmt.Sprintf("There is no tool named %q.", name), true
	}
	if err != nil {
		return "The tool failed: " + err.Error(), true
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
		if strings.TrimSpace(t.Text) == "" || (len(turns) == 0 && !t.Person) {
			continue
		}
		if n := len(turns); n > 0 && turns[n-1].person == t.Person {
			turns[n-1].blocks = append(turns[n-1].blocks, anthropic.NewTextBlock(t.Text))
			continue
		}
		turns = append(turns, merged{person: t.Person, blocks: []anthropic.ContentBlockParamUnion{anthropic.NewTextBlock(t.Text)}})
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

func stripDelimiters(text string) string {
	for _, tag := range []string{"<untrusted_article>", "</untrusted_article>"} {
		text = strings.ReplaceAll(text, tag, "")
		text = strings.ReplaceAll(text, strings.ToUpper(tag), "")
	}

	return text
}
