package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"

	"app/internal/ai"
)

// LLM answers the questions with one Claude call whose answer follows a JSON
// schema built from them (structured output).
type LLM struct {
	Scorer  string
	Task    string
	Gateway *ai.Gateway
	Client  *ai.Anthropic
	Model   string
	// MaxTokens bounds the answer, Effort sets the model's effort level.
	MaxTokens int
	Effort    string
	MaxChars  int
	// Fallbacks turns on server-side refusal fallbacks ("default").
	Fallbacks string
	// MinConfidence routes answers the model is less sure of to review.
	MinConfidence float64
}

func (l *LLM) Name() string { return l.Scorer }

const llmSystem = `You rate news articles for a news reader. You get an article and a list of questions about it. Answer every question about the article as published, judging only its text.
- A score question has numbered levels; answer with the level number that fits best.
- A choice question has options; answer with the key of the one that fits best.
- A yes/no question: answer with the probability, from 0 to 1, that the answer is yes.
- For each answer give your confidence, from 0 to 1, that it is right.
Calibrate: use middle values when the text doesn't let you tell.`

func (l *LLM) Decide(ctx context.Context, state string, questions []Question) (Decision, error) {
	state, trimmed := ai.Trim(state, l.MaxChars)
	if trimmed {
		slog.InfoContext(ctx, "Article text trimmed for the LLM decider.", "scorer", l.Scorer, "chars", len(state))
	}

	// A refusal won't change on a second try; a cut-off or malformed answer
	// might. ErrUnusable lets the pipeline turn to another decider.
	var err error
	for try := 0; try < 2; try++ {
		var decision Decision
		decision, err = l.ask(ctx, state, questions)
		if err == nil {
			decision.Truncated = trimmed
			return decision, nil
		}
		if !errors.Is(err, ai.ErrMaxTokens) && !errors.Is(err, errMalformed) {
			break
		}
	}
	if errors.Is(err, ai.ErrRefused) || errors.Is(err, ai.ErrMaxTokens) || errors.Is(err, errMalformed) {
		return Decision{}, fmt.Errorf("%w: %w", ErrUnusable, err)
	}

	return Decision{}, err
}

// ask makes one call. The answer is parsed inside the gateway call, so a
// malformed answer is logged as that call's error.
func (l *LLM) ask(ctx context.Context, state string, questions []Question) (Decision, error) {
	var decision Decision
	err := l.Gateway.Do(ctx, l.Task, "anthropic", l.Model, func(ctx context.Context) (ai.Usage, error) {
		reply, err := l.Client.Send(ctx, ai.Message{
			Model:     l.Model,
			System:    llmSystem,
			Prefix:    llmQuestions(questions),
			Prompt:    llmArticle(state),
			Fallbacks: l.Fallbacks,
			MaxTokens: l.MaxTokens,
			Effort:    l.Effort,
			Schema:    Schema(questions),
		})
		if err != nil {
			return reply.Usage, err
		}
		decision, err = ParseLLM([]byte(reply.Text), questions, l.MinConfidence)
		if err != nil {
			err = fmt.Errorf("%w: %w", errMalformed, err)
		}

		return reply.Usage, err
	})
	decision.Model = l.Model

	return decision, err
}

// llmQuestions is the start of the prompt, the same for every article and
// so cached; the article follows it (llmArticle).
func llmQuestions(questions []Question) string {
	var b strings.Builder
	b.WriteString("Questions:\n")
	for _, q := range questions {
		fmt.Fprintf(&b, "\n%s (%s): %s\n", q.ID, q.Kind, q.Instructions)
		for i, level := range q.Levels {
			fmt.Fprintf(&b, "  %d = %s\n", i, level)
		}
		for _, o := range q.Options {
			fmt.Fprintf(&b, "  %s = %s\n", o.Key, o.Description)
		}
	}

	return b.String()
}

func llmArticle(state string) string {
	return "<article>\n" + state + "\n</article>"
}

// Schema is the JSON schema of an answer to questions: one object per
// question.
func Schema(questions []Question) map[string]any {
	properties := map[string]any{}
	required := []string{}
	for _, q := range questions {
		answer := map[string]any{}
		switch q.Kind {
		case Score:
			answer["level"] = map[string]any{"type": "integer", "description": fmt.Sprintf("0 to %d", len(q.Levels)-1)}
		case Choice:
			keys := make([]string, len(q.Options))
			for i, o := range q.Options {
				keys[i] = o.Key
			}
			answer["choice"] = map[string]any{"type": "string", "enum": keys}
		case YesNo:
			answer["probability"] = map[string]any{"type": "number", "description": "0 to 1"}
		}
		answer["confidence"] = map[string]any{"type": "number", "description": "0 to 1"}

		names := make([]string, 0, len(answer))
		for name := range answer {
			names = append(names, name)
		}
		// The schema is part of the cached prompt; the map's random order
		// would make every call miss the cache.
		slices.Sort(names)
		properties[q.ID] = map[string]any{
			"type":                 "object",
			"properties":           answer,
			"required":             names,
			"additionalProperties": false,
		}
		required = append(required, q.ID)
	}

	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

type llmAnswer struct {
	Level       *float64 `json:"level"`
	Choice      string   `json:"choice"`
	Probability *float64 `json:"probability"`
	Confidence  float64  `json:"confidence"`
}

// ParseLLM reads a structured-output answer to questions. Values out of
// range are clamped; a missing answer is an error.
func ParseLLM(raw []byte, questions []Question, minConfidence float64) (Decision, error) {
	var answers map[string]llmAnswer
	if err := json.Unmarshal(raw, &answers); err != nil {
		return Decision{}, fmt.Errorf("LLM answer isn't the expected JSON: %w", err)
	}

	decision := Decision{Answers: map[string]Answer{}, Raw: raw}
	for _, q := range questions {
		a, ok := answers[q.ID]
		if !ok {
			return Decision{}, fmt.Errorf("LLM answer has no %q", q.ID)
		}
		out := Answer{Kind: q.Kind, Confidence: clamp(a.Confidence, 0, 1), Route: RouteAuto}
		switch q.Kind {
		case Score:
			if a.Level == nil {
				return Decision{}, fmt.Errorf("LLM answer to %q has no level", q.ID)
			}
			out.Levels = len(q.Levels)
			out.Level = clamp(math.Round(*a.Level), 0, float64(len(q.Levels)-1))
		case Choice:
			if !hasOption(q, a.Choice) {
				return Decision{}, fmt.Errorf("LLM answer to %q is %q, not an option", q.ID, a.Choice)
			}
			out.Choice = a.Choice
		case YesNo:
			if a.Probability == nil {
				return Decision{}, fmt.Errorf("LLM answer to %q has no probability", q.ID)
			}
			out.Probability = clamp(*a.Probability, 0, 1)
		}
		if out.Confidence < minConfidence {
			out.Route = RouteReview
		}
		decision.Answers[q.ID] = out
	}

	return decision, nil
}

func hasOption(q Question, key string) bool {
	for _, o := range q.Options {
		if o.Key == key {
			return true
		}
	}

	return false
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}
