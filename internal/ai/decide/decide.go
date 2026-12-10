package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"app/internal/ai"
)

// ErrUnusable is returned when a decider answered but the answer can't be
// used: a refusal, or an answer that was cut off or malformed twice.
var ErrUnusable = errors.New("no usable answer")

var errMalformed = errors.New("malformed answer")

// Kind is the type of a question.
type Kind string

const (
	// Score asks for a level on an ordered scale.
	Score Kind = "score"
	// Choice asks for one of several options.
	Choice Kind = "choice"
	// YesNo asks for the probability of yes.
	YesNo Kind = "yes_no"
)

// Question is one thing a decider is asked about a text.
type Question struct {
	ID           string
	Kind         Kind
	Instructions string
	// Levels describe a score's scale, lowest first.
	Levels []string
	// Options are a choice's answers, in order.
	Options []Option
}

// Option is one answer of a choice.
type Option struct {
	Key         string
	Description string
}

// Route says whether an answer can be used as it is or wants a human look.
const (
	RouteAuto   = "auto"
	RouteReview = "review"
)

// Answer is a decider's answer to one question, with how sure it is.
type Answer struct {
	Kind Kind `json:"kind"`
	// Choice is the chosen option of a choice.
	Choice string `json:"choice,omitempty"`
	// Level is a score's expected level, from 0 to Levels-1.
	Level  float64 `json:"level,omitempty"`
	Levels int     `json:"levels,omitempty"`
	// Probability is the probability of yes of a yes/no question.
	Probability float64 `json:"probability,omitempty"`
	// Probabilities are per option or level, where the decider gives them.
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	// Confidence is the probability of the given answer, 0 to 1.
	Confidence float64 `json:"confidence"`
	// Route is review when the decider abstained or wasn't sure enough.
	Route string `json:"route"`
	// PredictionSet is the set of answers that contains the right one with
	// the decider's coverage, where it gives one.
	PredictionSet []string `json:"prediction_set,omitempty"`
	Abstain       bool     `json:"abstain,omitempty"`
}

// Decision is a decider's answers to a list of questions.
type Decision struct {
	Answers map[string]Answer
	// Model is the model or checkpoint that answered.
	Model string
	// Raw is the decider's whole answer as it came, for storage.
	Raw json.RawMessage
	// Truncated is set when the decider read only part of the text.
	Truncated bool
}

// Disabled stands in for a scorer whose provider isn't configured, such as
// an LLM scorer without an API key: every decision is ai.ErrDisabled, so
// items wait instead of getting made-up values.
type Disabled struct {
	Scorer string
	Reason string
}

func (d Disabled) Name() string { return d.Scorer }

func (d Disabled) Decide(context.Context, string, []Question) (Decision, error) {
	return Decision{}, fmt.Errorf("%s: %w (%s)", d.Scorer, ai.ErrDisabled, d.Reason)
}

// Decider answers questions about a text (architecture §7).
type Decider interface {
	Decide(ctx context.Context, state string, questions []Question) (Decision, error)
	// Name is the scorer name, such as "laya-multilingual".
	Name() string
}
