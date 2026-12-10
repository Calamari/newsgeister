package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/internal/ai"
)

func TestTheAnthropicClientIgnoresTheHostsEnvironment(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the client used ANTHROPIC_BASE_URL")
	}))
	defer elsewhere.Close()
	t.Setenv("ANTHROPIC_BASE_URL", elsewhere.URL)

	var body map[string]any
	var key string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
			"content":[{"type":"text","text":" {\"ok\": true} "}],
			"stop_reason":"end_turn","usage":{"input_tokens":12,"output_tokens":5}}`)
	}))
	defer server.Close()

	client := ai.NewAnthropic("test-key", server.URL, nil)
	reply, err := client.Send(context.Background(), ai.Message{
		Model: "claude-haiku-5-5", System: "Be brief.", Prompt: "Hi", MaxTokens: 100, Effort: "low",
		Schema: map[string]any{"type": "object"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if reply.Text != `{"ok": true}` || *reply.Usage.InputTokens != 12 || *reply.Usage.OutputTokens != 5 {
		t.Errorf("reply = %+v", reply)
	}
	if key != "Bearer test-key" {
		t.Errorf("API key = %q", key)
	}
	output, _ := body["output_config"].(map[string]any)
	format, _ := output["format"].(map[string]any)
	if output["effort"] != "low" || format["type"] != "json_schema" {
		t.Errorf("output_config = %v, want the effort and the schema", body["output_config"])
	}
}

func TestAnthropicErrorsKeepTheirStatusAndRefusalsAreErrors(t *testing.T) {
	answer := func(status int, body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "20")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}))
	}

	limited := answer(429, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
	defer limited.Close()
	reply, err := ai.NewAnthropic("k", limited.URL, nil).Send(context.Background(), ai.Message{Model: "m", Prompt: "p", MaxTokens: 10})
	var status *ai.StatusError
	if !errors.As(err, &status) || status.StatusCode != 429 || !status.Retryable() || status.RetryAfter != 20*time.Second {
		t.Errorf("err = %#v, want a retryable 429 with its Retry-After", err)
	}
	if reply.Usage.InputTokens != nil {
		t.Errorf("usage = %+v, want none for an HTTP error", reply.Usage)
	}

	refused := answer(200, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],
		"stop_reason":"refusal","usage":{"input_tokens":3,"output_tokens":0}}`)
	defer refused.Close()
	_, err = ai.NewAnthropic("k", refused.URL, nil).Send(context.Background(), ai.Message{Model: "m", Prompt: "p", MaxTokens: 10})
	if !errors.Is(err, ai.ErrRefused) {
		t.Errorf("err = %v, want ErrRefused", err)
	}

	cut := answer(200, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"thinking","thinking":"","signature":"s"}],
		"stop_reason":"max_tokens","usage":{"input_tokens":3,"output_tokens":10}}`)
	defer cut.Close()
	_, err = ai.NewAnthropic("k", cut.URL, nil).Send(context.Background(), ai.Message{Model: "m", Prompt: "p", MaxTokens: 10})
	if !errors.Is(err, ai.ErrMaxTokens) || !strings.Contains(err.Error(), "max_tokens (10)") {
		t.Errorf("err = %v, want ErrMaxTokens naming the limit", err)
	}
}

func TestASummaryCutOffByThinkingIsAClearErrorLoggedWithItsTokens(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
			"content":[{"type":"thinking","thinking":"","signature":"s"}],
			"stop_reason":"max_tokens","usage":{"input_tokens":900,"output_tokens":1500}}`)
	}))
	defer server.Close()
	g, log, _ := testGateway(t)
	summarizer := &ai.ClaudeSummarizer{Gateway: g, Client: ai.NewAnthropic("k", server.URL, nil), Route: g.Config.Tasks[ai.TaskSummary]}

	_, err := summarizer.Summarize(context.Background(), "Title", "Text", "de")

	if !errors.Is(err, ai.ErrMaxTokens) {
		t.Fatalf("err = %v, want ErrMaxTokens", err)
	}
	if body["max_tokens"] != float64(1500) {
		t.Errorf("max_tokens = %v, want room for thinking (1500)", body["max_tokens"])
	}
	if len(log.calls) != 1 || log.calls[0].Error == "" || log.calls[0].OutputTokens == nil || *log.calls[0].OutputTokens != 1500 {
		t.Errorf("calls = %+v, want one failed call with its tokens", log.calls)
	}
}

func TestRetryAfterCanBeAnHTTPDate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", time.Now().Add(90*time.Second).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	_, err := (&ai.Voyage{BaseURL: server.URL}).Embed(context.Background(), "voyage-4", []string{"a"}, 2)

	var status *ai.StatusError
	if !errors.As(err, &status) || status.RetryAfter < 80*time.Second || status.RetryAfter > 90*time.Second {
		t.Errorf("err = %#v, want a Retry-After of about 90 s", err)
	}
}

func TestTheEmbedderSendsOnlyTheStartOfALongText(t *testing.T) {
	var body struct {
		Input []string `json:"input"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		vector, _ := json.Marshal(make([]float32, 1024))
		_, _ = io.WriteString(w, `{"data":[{"embedding":`+string(vector)+`,"index":0}],"usage":{"total_tokens":9}}`)
	}))
	defer server.Close()
	g, _, _ := testGateway(t)
	embedder := &ai.VoyageEmbedder{Gateway: g, Client: &ai.Voyage{BaseURL: server.URL}, Route: g.Config.Tasks[ai.TaskEmbedding]}

	if _, err := embedder.Embed(context.Background(), strings.Repeat("Wort ", 20000)); err != nil {
		t.Fatal(err)
	}

	if len(body.Input) != 1 || len(body.Input[0]) > 24000 || len(body.Input[0]) < 23000 {
		t.Errorf("sent %d characters, want the first ~24,000", len(body.Input[0]))
	}
}

func TestVoyageEmbedsDocumentsInTheirOrder(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer vk" {
			t.Errorf("request to %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		_, _ = io.WriteString(w, `{"data":[{"embedding":[0,1],"index":1},{"embedding":[1,0],"index":0}],"usage":{"total_tokens":9}}`)
	}))
	defer server.Close()

	v := &ai.Voyage{BaseURL: server.URL, APIKey: "vk"}
	got, err := v.Embed(context.Background(), "voyage-4", []string{"a", "b"}, 2)
	if err != nil {
		t.Fatal(err)
	}

	if got.Vectors[0][0] != 1 || got.Vectors[1][1] != 1 || got.Tokens != 9 {
		t.Errorf("embedding = %+v", got)
	}
	if body["input_type"] != "document" || body["output_dimension"] != float64(2) {
		t.Errorf("request = %v", body)
	}
}

func TestVoyageRateLimitsAreRetryable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"detail":"You have not yet added your payment method"}`)
	}))
	defer server.Close()

	_, err := (&ai.Voyage{BaseURL: server.URL}).Embed(context.Background(), "voyage-4", []string{"a"}, 2)

	var status *ai.StatusError
	if !errors.As(err, &status) || !status.Retryable() || status.Message == "" {
		t.Errorf("err = %v, want a retryable status with Voyage's reason", err)
	}
}
