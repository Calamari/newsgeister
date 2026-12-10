package decide

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"strings"

	"app/internal/ai"
)

// Fake answers from a hash of the text, so the same text always gets the
// same answers. For tests only.
type Fake struct {
	Scorer string
	// Confidence is the confidence of every answer (default 0.9).
	Confidence float64
	// Err, when set, is returned instead of answers.
	Err     error
	Gateway *ai.Gateway
	Task    string
}

func (f Fake) Name() string {
	if f.Scorer == "" {
		return "fake"
	}

	return f.Scorer
}

func (f Fake) Decide(ctx context.Context, state string, questions []Question) (Decision, error) {
	if f.Gateway != nil {
		err := f.Gateway.Do(ctx, f.Task, "fake", "fake", func(context.Context) (ai.Usage, error) {
			return ai.Tokens(len(strings.Fields(state)), 0), f.Err
		})
		if err != nil {
			return Decision{}, err
		}
	} else if f.Err != nil {
		return Decision{}, f.Err
	}

	confidence := f.Confidence
	if confidence == 0 {
		confidence = 0.9
	}
	route := RouteAuto
	if confidence < 0.5 {
		route = RouteReview
	}

	decision := Decision{Answers: map[string]Answer{}, Model: "fake"}
	for _, q := range questions {
		h := fnv.New32a()
		h.Write([]byte(q.ID + "\x00" + state))
		n := h.Sum32()
		a := Answer{Kind: q.Kind, Confidence: confidence, Route: route}
		switch q.Kind {
		case Score:
			a.Levels = len(q.Levels)
			a.Level = float64(n % uint32(len(q.Levels)))
		case Choice:
			a.Choice = q.Options[n%uint32(len(q.Options))].Key
		case YesNo:
			a.Probability = float64(n%101) / 100
		}
		decision.Answers[q.ID] = a
	}
	decision.Raw, _ = json.Marshal(decision.Answers)

	return decision, nil
}
