package decide

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"app/internal/ai"
)

// Laya asks the Laya decision server (POST /v1/systemone). Laya publishes a
// Python server and an in-process ONNX port for Go, but no HTTP client, so
// this one is our own.
type Laya struct {
	Scorer  string
	Task    string
	URL     string
	APIKey  string
	Gateway *ai.Gateway
	HTTP    *http.Client
	// Engine is the checkpoint, such as "multilingual". Laya routes requests
	// without one by language, which may load a checkpoint we didn't pull.
	Engine string
	// MinConfidence turns on Laya's abstention gate: answers below it come
	// back marked low_confidence and are routed to review.
	MinConfidence float64
	// MaxChars trims the text before sending; Laya itself rejects texts over
	// 50,000 characters and reads at most its checkpoint's token window.
	MaxChars int
	// MaxTokens caps the tokens Laya reads per question (its max_len); 0
	// keeps the checkpoint's window. Time grows with it: every question
	// reads the text again.
	MaxTokens int
}

func (l *Laya) Name() string { return l.Scorer }

type layaQuestion struct {
	Type         string          `json:"type"`
	Instructions string          `json:"instructions"`
	Criteria     json.RawMessage `json:"criteria,omitempty"`
}

type layaRequest struct {
	State         string                  `json:"state"`
	Questions     map[string]layaQuestion `json:"questions"`
	Model         string                  `json:"model,omitempty"`
	MinConfidence *float64                `json:"min_confidence,omitempty"`
	MaxLen        int                     `json:"max_len,omitempty"`
}

type layaAnswer struct {
	Type             string             `json:"type"`
	Choice           string             `json:"choice"`
	Score            *float64           `json:"score"`
	Noul             *float64           `json:"noul"`
	Probabilities    map[string]float64 `json:"probabilities"`
	Confidence       *float64           `json:"confidence"`
	AnswerConfidence *float64           `json:"answer_confidence"`
	LowConfidence    bool               `json:"low_confidence"`
	Abstention       string             `json:"abstention"`
	Route            string             `json:"route"`
	PredictionSet    []string           `json:"prediction_set"`
	Abstain          bool               `json:"abstain"`
}

type layaResponse struct {
	Model   string                `json:"model"`
	Answers map[string]layaAnswer `json:"answers"`
	Usage   struct {
		InputTokens        int  `json:"input_tokens"`
		OutputTokens       int  `json:"output_tokens"`
		StateTokensDropped int  `json:"state_tokens_dropped"`
		Truncated          bool `json:"truncated"`
	} `json:"usage"`
	Routing struct {
		Model string `json:"model"`
	} `json:"routing"`
}

func (l *Laya) Decide(ctx context.Context, state string, questions []Question) (Decision, error) {
	state, trimmed := ai.Trim(state, l.MaxChars)
	if trimmed {
		slog.InfoContext(ctx, "Article text trimmed for Laya.", "scorer", l.Scorer, "chars", len(state))
	}

	req := layaRequest{State: state, Questions: map[string]layaQuestion{}, Model: l.Engine, MaxLen: l.MaxTokens}
	if l.MinConfidence > 0 {
		req.MinConfidence = &l.MinConfidence
	}
	for _, q := range questions {
		lq, err := layaQuestionOf(q)
		if err != nil {
			return Decision{}, err
		}
		req.Questions[q.ID] = lq
	}
	body, err := json.Marshal(req)
	if err != nil {
		return Decision{}, err
	}

	var raw []byte
	var res layaResponse
	err = l.Gateway.Do(ctx, l.Task, "laya", l.Engine, func(ctx context.Context) (ai.Usage, error) {
		raw, err = l.post(ctx, body)
		if err != nil {
			return ai.Usage{}, err
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return ai.Usage{}, fmt.Errorf("laya: %w", err)
		}

		return ai.Tokens(res.Usage.InputTokens, res.Usage.OutputTokens), nil
	})
	if err != nil {
		return Decision{}, err
	}
	if res.Usage.Truncated {
		slog.InfoContext(ctx, "Laya read only part of the article.", "scorer", l.Scorer, "tokens_dropped", res.Usage.StateTokensDropped)
	}

	decision := Decision{
		Answers:   map[string]Answer{},
		Model:     res.Routing.Model,
		Raw:       raw,
		Truncated: trimmed || res.Usage.Truncated,
	}
	if decision.Model == "" {
		decision.Model = l.Engine
	}
	for _, q := range questions {
		a, ok := res.Answers[q.ID]
		if !ok {
			return Decision{}, fmt.Errorf("laya: no answer to %q", q.ID)
		}
		decision.Answers[q.ID] = a.answer(q)
	}

	return decision, nil
}

func (l *Laya) post(ctx context.Context, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(l.URL, "/")+"/v1/systemone", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if l.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+l.APIKey)
	}

	client := l.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		var problem struct {
			Detail any `json:"detail"`
		}
		_ = json.Unmarshal(data, &problem)
		return nil, &ai.StatusError{Provider: "laya", StatusCode: res.StatusCode, Message: fmt.Sprint(problem.Detail)}
	}

	return data, nil
}

func layaQuestionOf(q Question) (layaQuestion, error) {
	lq := layaQuestion{Instructions: q.Instructions}
	var err error
	switch q.Kind {
	case Score:
		lq.Type = "score"
		lq.Criteria, err = json.Marshal(q.Levels)
	case Choice:
		lq.Type = "choice"
		lq.Criteria, err = orderedObject(q.Options)
	case YesNo:
		lq.Type = "noul"
	default:
		err = fmt.Errorf("question %q has unknown kind %q", q.ID, q.Kind)
	}

	return lq, err
}

// orderedObject writes the options as a JSON object in their order; Laya
// reads a choice's criteria as an ordered map.
func orderedObject(options []Option) (json.RawMessage, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, o := range options {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(o.Key)
		value, err := json.Marshal(o.Description)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')

	return b.Bytes(), nil
}

func (a layaAnswer) answer(q Question) Answer {
	out := Answer{
		Kind:          q.Kind,
		Probabilities: a.Probabilities,
		PredictionSet: a.PredictionSet,
		Abstain:       a.Abstain || a.Abstention == "abstained",
		Route:         RouteAuto,
	}
	switch {
	case a.AnswerConfidence != nil:
		out.Confidence = *a.AnswerConfidence
	case a.Confidence != nil:
		out.Confidence = *a.Confidence
	}
	if out.Abstain || a.LowConfidence || a.Route == RouteReview {
		out.Route = RouteReview
	}

	switch q.Kind {
	case Score:
		out.Levels = len(q.Levels)
		if a.Score != nil {
			out.Level = *a.Score
		}
		out.Probabilities = levelProbabilities(a.Probabilities)
	case Choice:
		out.Choice = a.Choice
	case YesNo:
		if a.Noul != nil {
			out.Probability = *a.Noul
		}
	}

	return out
}

// levelProbabilities keeps Laya's per-level probabilities, which it keys by
// level index ("0", "1", …).
func levelProbabilities(p map[string]float64) map[string]float64 {
	out := map[string]float64{}
	for k, v := range p {
		if _, err := strconv.Atoi(k); err == nil {
			out[k] = v
		}
	}

	return out
}
