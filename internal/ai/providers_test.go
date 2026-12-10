package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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

	if reply.Text != `{"ok": true}` || reply.InputTokens != 12 || reply.OutputTokens != 5 {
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
	_, err := ai.NewAnthropic("k", limited.URL, nil).Send(context.Background(), ai.Message{Model: "m", Prompt: "p", MaxTokens: 10})
	var status *ai.StatusError
	if !errors.As(err, &status) || status.StatusCode != 429 || !status.Retryable() || status.RetryAfter != 20*time.Second {
		t.Errorf("err = %#v, want a retryable 429 with its Retry-After", err)
	}

	refused := answer(200, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],
		"stop_reason":"refusal","usage":{"input_tokens":3,"output_tokens":0}}`)
	defer refused.Close()
	_, err = ai.NewAnthropic("k", refused.URL, nil).Send(context.Background(), ai.Message{Model: "m", Prompt: "p", MaxTokens: 10})
	if !errors.Is(err, ai.ErrRefused) {
		t.Errorf("err = %v, want ErrRefused", err)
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
