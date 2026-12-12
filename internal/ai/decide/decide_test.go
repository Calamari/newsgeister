package decide_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"app/internal/ai"
	"app/internal/ai/decide"
)

var questions = []decide.Question{
	{ID: "facts_density", Kind: decide.Score, Instructions: "How many facts?", Levels: []string{"none", "few", "some", "many", "dense"}},
	{ID: "type", Kind: decide.Choice, Instructions: "What type?", Options: []decide.Option{{Key: "report", Description: "A report."}, {Key: "opinion", Description: "An opinion."}, {Key: "listicle", Description: "A list."}}},
	{ID: "ai_disclosed", Kind: decide.YesNo, Instructions: "Does it say AI wrote it?"},
}

func gateway(t *testing.T) *ai.Gateway {
	t.Helper()
	cfg, err := ai.LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}

	return ai.NewGateway(cfg, nil, func(context.Context) time.Time { return time.Now() })
}

// layaAnswer is shaped like a real Laya v0.6.0 answer to these questions.
const layaAnswer = `{
  "model": "laya-rl-agent",
  "answers": {
    "facts_density": {"type": "score", "score": 1.8497, "legend": {"0": "none", "1": "few", "2": "some", "3": "many", "4": "dense"},
      "abstention": "abstained", "confidence": 0.2188, "probabilities": {"0": 0.0165, "1": 0.3896, "2": 0.3768, "3": 0.1619, "4": 0.0552},
      "low_confidence": true, "answer_confidence": 0.3896, "abstention_threshold": 0.5, "action": {"act_probability": 1.0}},
    "type": {"type": "choice", "choice": "listicle", "abstention": "passed", "confidence": 0.996,
      "probabilities": {"report": 0.0001, "opinion": 0.0008, "listicle": 0.9991}, "answer_confidence": 0.9991, "abstention_threshold": 0.5},
    "ai_disclosed": {"noul": 0.0146, "type": "noul", "abstention": "passed", "confidence": 0.9854, "answer_confidence": 0.9854, "abstention_threshold": 0.5}
  },
  "usage": {"truncated": true, "input_tokens": 1822, "state_tokens": 583, "output_tokens": 0, "state_tokens_dropped": 40},
  "routing": {"repo": "convaiinnovations/laya/multilingual", "model": "multilingual", "reason": "explicit model='multilingual'"}
}`

func TestLayaAsksTheServerAndReadsItsAnswer(t *testing.T) {
	var request map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" {
			t.Errorf("path = %s", r.URL.Path)
		}
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &request)
		_, _ = io.WriteString(w, layaAnswer)
	}))
	defer server.Close()

	laya := &decide.Laya{Scorer: "laya-multilingual", Task: "signals", URL: server.URL, Gateway: gateway(t),
		Engine: "multilingual", MinConfidence: 0.5, MaxChars: 1000, MaxTokens: 256}
	d, err := laya.Decide(context.Background(), "Title\n\nText", questions)
	if err != nil {
		t.Fatal(err)
	}

	if string(request["model"]) != `"multilingual"` || string(request["min_confidence"]) != "0.5" || string(request["max_len"]) != "256" {
		t.Errorf("request model %s, min_confidence %s, max_len %s", request["model"], request["min_confidence"], request["max_len"])
	}
	var asked map[string]struct {
		Type     string          `json:"type"`
		Criteria json.RawMessage `json:"criteria"`
	}
	_ = json.Unmarshal(request["questions"], &asked)
	if asked["ai_disclosed"].Type != "noul" || asked["facts_density"].Type != "score" ||
		string(asked["type"].Criteria) != `{"report":"A report.","opinion":"An opinion.","listicle":"A list."}` {
		t.Errorf("questions = %s", request["questions"])
	}

	facts := d.Answers["facts_density"]
	if facts.Level != 1.8497 || facts.Levels != 5 || facts.Confidence != 0.3896 || facts.Route != decide.RouteReview || !facts.Abstain {
		t.Errorf("facts_density = %+v, want the expected level routed to review", facts)
	}
	if typ := d.Answers["type"]; typ.Choice != "listicle" || typ.Route != decide.RouteAuto || typ.Confidence != 0.9991 {
		t.Errorf("type = %+v", typ)
	}
	if ai := d.Answers["ai_disclosed"]; ai.Probability != 0.0146 || ai.Confidence != 0.9854 {
		t.Errorf("ai_disclosed = %+v", ai)
	}
	if d.Model != "multilingual" || !d.Truncated || !strings.Contains(string(d.Raw), "laya-rl-agent") {
		t.Errorf("model %q, truncated %v", d.Model, d.Truncated)
	}
}

func TestLayaErrorsAreStatusErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, `{"detail": "state is too long"}`)
	}))
	defer server.Close()

	laya := &decide.Laya{URL: server.URL, Gateway: gateway(t), Engine: "multilingual"}
	_, err := laya.Decide(context.Background(), "text", questions)

	if err == nil || !strings.Contains(err.Error(), "HTTP 422: state is too long") {
		t.Errorf("err = %v", err)
	}
}

func TestAnLLMAnswerIsCheckedAndClamped(t *testing.T) {
	d, err := decide.ParseLLM([]byte(`{
		"facts_density": {"level": 7, "confidence": 0.9},
		"type": {"choice": "opinion", "confidence": 0.3},
		"ai_disclosed": {"probability": -0.2, "confidence": 1.5}
	}`), questions, 0.5)
	if err != nil {
		t.Fatal(err)
	}

	if a := d.Answers["facts_density"]; a.Level != 4 || a.Route != decide.RouteAuto {
		t.Errorf("facts_density = %+v, want level clamped to 4", a)
	}
	if a := d.Answers["type"]; a.Choice != "opinion" || a.Route != decide.RouteReview {
		t.Errorf("type = %+v, want routed to review below 0.5", a)
	}
	if a := d.Answers["ai_disclosed"]; a.Probability != 0 || a.Confidence != 1 {
		t.Errorf("ai_disclosed = %+v, want both clamped", a)
	}

	for name, raw := range map[string]string{
		"missing":       `{"facts_density": {"level": 1, "confidence": 1}, "type": {"choice": "report", "confidence": 1}}`,
		"unknown type":  `{"facts_density": {"level": 1, "confidence": 1}, "type": {"choice": "poem", "confidence": 1}, "ai_disclosed": {"probability": 0, "confidence": 1}}`,
		"not json":      `I'd rate this article as follows`,
		"without level": `{"facts_density": {"confidence": 1}, "type": {"choice": "report", "confidence": 1}, "ai_disclosed": {"probability": 0, "confidence": 1}}`,
	} {
		if _, err := decide.ParseLLM([]byte(raw), questions, 0.5); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestTheLLMDeciderSendsTheSchemaAndReadsTheAnswer(t *testing.T) {
	var body struct {
		Model     string `json:"model"`
		Fallbacks string `json:"fallbacks"`
		Messages  []struct {
			Content []struct {
				Text         string `json:"text"`
				CacheControl *struct {
					Type string `json:"type"`
				} `json:"cache_control"`
			} `json:"content"`
		} `json:"messages"`
		OutputConfig struct {
			Format struct {
				Schema struct {
					Required []string `json:"required"`
				} `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		answer, _ := json.Marshal(`{"facts_density": {"level": 3, "confidence": 0.8}, "type": {"choice": "report", "confidence": 0.9}, "ai_disclosed": {"probability": 0.05, "confidence": 0.95}}`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5",
			"content":[{"type":"text","text":`+string(answer)+`}],"stop_reason":"end_turn","usage":{"input_tokens":900,"output_tokens":80}}`)
	}))
	defer server.Close()

	llm := &decide.LLM{Scorer: "llm-sonnet", Task: "signals", Gateway: gateway(t), Client: ai.NewAnthropic("k", server.URL, nil),
		Model: "claude-sonnet-5-5", MaxTokens: 1000, MinConfidence: 0.5, Fallbacks: "default"}
	d, err := llm.Decide(context.Background(), "Title\n\nText", questions)
	if err != nil {
		t.Fatal(err)
	}

	if body.Model != "claude-sonnet-5-5" || len(body.OutputConfig.Format.Schema.Required) != len(questions) || body.Fallbacks != "default" {
		t.Errorf("request = %+v", body)
	}
	// The questions, the same for every article, are cached; the article
	// follows the cache breakpoint.
	if c := body.Messages[0].Content; len(c) != 2 || c[0].CacheControl == nil || !strings.HasPrefix(c[0].Text, "Questions:") ||
		c[1].CacheControl != nil || !strings.Contains(c[1].Text, "<article>\nTitle") {
		t.Errorf("prompt = %+v", c)
	}
	if d.Answers["facts_density"].Level != 3 || d.Answers["type"].Choice != "report" || d.Model != "claude-sonnet-5-5" {
		t.Errorf("decision = %+v", d)
	}
}

// The schema is sent with every article and is part of the cached prompt, so
// it must come out byte for byte the same each time.
func TestTheSchemaIsTheSameForEveryArticle(t *testing.T) {
	first, err := json.Marshal(decide.Schema(questions))
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		again, _ := json.Marshal(decide.Schema(questions))
		if string(again) != string(first) {
			t.Fatalf("schema changed between calls:\n%s\n%s", first, again)
		}
	}
}

func TestAnLLMRefusalOrRepeatedMalformedAnswerIsUnusable(t *testing.T) {
	var calls atomic.Int32
	answer := func(stop, text string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			content, _ := json.Marshal(text)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5",
				"content":[{"type":"text","text":`+string(content)+`}],"stop_reason":"`+stop+`","usage":{"input_tokens":900,"output_tokens":80}}`)
		}))
	}
	llm := func(url string) *decide.LLM {
		return &decide.LLM{Scorer: "llm-sonnet", Task: "signals", Gateway: gateway(t), Client: ai.NewAnthropic("k", url, nil),
			Model: "claude-sonnet-5-5", MaxTokens: 1000}
	}

	refused := answer("refusal", "")
	defer refused.Close()
	_, err := llm(refused.URL).Decide(context.Background(), "text", questions)
	if !errors.Is(err, decide.ErrUnusable) || !errors.Is(err, ai.ErrRefused) || calls.Load() != 1 {
		t.Errorf("refusal: err = %v after %d calls, want ErrUnusable after one", err, calls.Load())
	}

	calls.Store(0)
	malformed := answer("end_turn", "I'd rate it a 3.")
	defer malformed.Close()
	_, err = llm(malformed.URL).Decide(context.Background(), "text", questions)
	if !errors.Is(err, decide.ErrUnusable) || calls.Load() != 2 {
		t.Errorf("malformed: err = %v after %d calls, want ErrUnusable after a second try", err, calls.Load())
	}
}

func TestTheFakeDeciderIsDeterministic(t *testing.T) {
	a, _ := decide.Fake{}.Decide(context.Background(), "same text", questions)
	b, _ := decide.Fake{}.Decide(context.Background(), "same text", questions)

	if a.Answers["type"].Choice != b.Answers["type"].Choice || a.Answers["facts_density"].Level != b.Answers["facts_density"].Level {
		t.Error("the same text got different answers")
	}
}
