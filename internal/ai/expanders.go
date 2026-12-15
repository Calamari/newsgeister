package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"app/internal/ingest/expand"
)

// ClaudeExpanderWriter writes and adapts expander scripts with the
// expander_draft task's model (ADR 0012). It returns text only: the script
// runs in the expand sandbox, and an admin switches it on.
type ClaudeExpanderWriter struct {
	Gateway *Gateway
	Client  *Anthropic
	Route   Route
}

const expanderSystem = `You write expander scripts for a news reader. A digest page (a newsletter issue such as TLDR) lists links to articles on other sites; the script reads the page and returns the article links to keep, each with its title, the digest's teaser and section, and the links to drop with a reason (sponsored items, ads, job posts, the newsletter's own pages, navigation, social links).

Scripts are Starlark, run with this API:

%s

A worked example, for TLDR issues:

%s

Rules:
- Rely on the page's structure (tags, classes), not on its words, except for markers such as "(Sponsor)".
- Keep every article link the digest presents as a story; drop the rest explicitly with drop() when it looks like a story (sponsors, ads), and leave out plain navigation without a drop().
- Clean titles of markers the digest adds, such as "(5 minute read)".
- Follow the admin's instruction where it changes what to keep or drop.
- When adapting a script, change only what the instruction or the feedback needs.
Answer with JSON: "script" is the whole script; "note" says in two or three sentences what it keeps and drops, in the admin's language if the instruction shows it, else English.`

var expanderSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"script": map[string]any{"type": "string"},
		"note":   map[string]any{"type": "string"},
	},
	"required":             []string{"script", "note"},
	"additionalProperties": false,
}

func (w *ClaudeExpanderWriter) Model() string { return w.Route.Model }

func (w *ClaudeExpanderWriter) Write(ctx context.Context, req expand.DraftRequest) (expand.Draft, error) {
	var draft expand.Draft
	err := w.Gateway.Do(ctx, TaskExpanderDraft, w.Route.Provider, w.Route.Model, func(ctx context.Context) (Usage, error) {
		reply, err := w.Client.Send(ctx, Message{
			Model:     w.Route.Model,
			System:    fmt.Sprintf(expanderSystem, expand.APIReference, expand.Example),
			Prompt:    ExpanderPrompt(req),
			MaxTokens: w.Route.Int("max_tokens", 8000),
			Effort:    w.Route.String("effort", ""),
			Schema:    expanderSchema,
		})
		if err != nil {
			return reply.Usage, err
		}
		if err := json.Unmarshal([]byte(reply.Text), &draft); err != nil {
			return reply.Usage, fmt.Errorf("%s answered without a script: %w", w.Route.Model, err)
		}

		return reply.Usage, nil
	})
	if err == nil && strings.TrimSpace(draft.Script) == "" {
		err = fmt.Errorf("%s returned an empty script", w.Route.Model)
	}

	return draft, err
}

// ExpanderPrompt is the user turn of an expander request.
func ExpanderPrompt(req expand.DraftRequest) string {
	var b strings.Builder
	if req.Current == "" {
		b.WriteString("Write an expander script for pages like these.\n\n")
	} else {
		b.WriteString("Adapt this expander script.\n\nThe current script:\n\n" + req.Current + "\n\n")
	}
	if strings.TrimSpace(req.Instruction) != "" {
		b.WriteString("The admin's instruction: " + strings.TrimSpace(req.Instruction) + "\n\n")
	}
	for i, page := range req.Pages {
		fmt.Fprintf(&b, "Sample page %d, %s (trimmed: scripts, styles, pictures and most attributes removed, long texts cut):\n\n%s\n\n", i+1, page.URL, page.HTML)
	}
	if req.Feedback != "" {
		b.WriteString("Your previous answer didn't work:\n\n" + req.Feedback + "\n\nFix it.")
	}

	return b.String()
}

// FakeExpanderWriter answers with a script that keeps every link in an
// <article>; tests use it.
type FakeExpanderWriter struct{}

func (FakeExpanderWriter) Model() string { return "fake" }

func (FakeExpanderWriter) Write(_ context.Context, req expand.DraftRequest) (expand.Draft, error) {
	return expand.Draft{
		Script: `def expand(page):
    return [keep(a.attr("href"), title = a.text) for a in page.select("article a[href]")]
`,
		Note: "Keeps every link in an article. " + strings.TrimSpace(req.Instruction),
	}, nil
}
