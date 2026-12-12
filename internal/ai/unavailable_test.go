package ai_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/internal/ai"
)

func TestAModelTheAPIDoesNotKnowIsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"not_found_error","message":"model: made-up-model"}}`)
	}))
	defer server.Close()
	g, log, _ := testGateway(t)
	summarizer := &ai.ClaudeSummarizer{Gateway: g, Client: ai.NewAnthropic("k", server.URL, nil), Route: g.Config.Tasks[ai.TaskSummary]}

	_, err := summarizer.Summarize(context.Background(), "Title", "Text", "en")

	var status *ai.StatusError
	if !errors.Is(err, ai.ErrModelUnavailable) || !errors.As(err, &status) || status.Retryable() {
		t.Fatalf("err = %v, want ErrModelUnavailable, not retried", err)
	}
	if len(log.calls) != 1 || !strings.Contains(log.calls[0].Error, ai.ErrModelUnavailable.Error()) || log.calls[0].Cost != nil {
		t.Errorf("calls = %+v, want one logged call that names the unavailable model, without cost", log.calls)
	}
}
