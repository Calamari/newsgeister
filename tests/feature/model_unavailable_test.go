package feature_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/internal/ai"
	"app/internal/ai/decide"
	"app/internal/domain"
	"app/jobs"
	"app/services"
	"app/tests"
)

// unknownModel stands in for the Messages API when the configured model
// doesn't exist: every call gets 404 not_found_error.
func unknownModel(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"not_found_error","message":"model: made-up-model"}}`)
	}))
	t.Cleanup(server.Close)

	return server, &calls
}

type overviewWarning struct {
	Key  string `json:"key"`
	Text string `json:"text"`
	Href string `json:"href"`
}

// modelWarnings returns the overview's warnings about unavailable models.
func modelWarnings(admin *laraveltest.Client) map[string]overviewWarning {
	found := map[string]overviewWarning{}
	for _, w := range admin.Get("/admin").AssertOK().Prop[[]overviewWarning]("warnings") {
		if strings.HasPrefix(w.Key, "model-") {
			found[w.Key] = w
		}
	}

	return found
}

func TestAnUnavailableScoringModelFallsBackToLayaAndWarns(t *testing.T) {
	server, calls := unknownModel(t)
	client := tests.New(t, laraveltest.Queue("database"),
		laraveltest.Env(map[string]string{"ANTHROPIC_API_KEY": "test-key", "ANTHROPIC_API_BASE": server.URL}))
	ctx := client.Context()
	s := services.From(ctx)
	s.Enricher.Scorer = &decide.LLM{Scorer: "llm-sonnet", Task: ai.TaskSignals, Gateway: s.AI.Gateway, Client: s.AI.Anthropic,
		Model: "made-up-model", MaxTokens: 8000}
	s.Enricher.Fallback = decide.Fake{Scorer: "laya-multilingual"}
	s.Enricher.Summarizer = &ai.ClaudeSummarizer{Gateway: s.AI.Gateway, Client: s.AI.Anthropic,
		Route: ai.Route{Provider: "anthropic", Model: "made-up-model"}}
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())
	admin := asAdmin(client)

	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()

	// Laya's values, the item to review, and why.
	client.AssertDatabaseHas("items", db.Values{"id": id, "state": "ready"})
	client.AssertDatabaseHas("item_enrichments", db.Values{"item_id": id, "scorer": "laya-multilingual"})
	client.AssertDatabaseHas("item_scores", db.Values{"item_id": id, "scorer": "llm-sonnet", "route": "review", "facts_density": nil})
	if n := count(t, ctx, "select count(*) from item_scores where item_id = $1 and error like '%the model is unavailable%'", id); n != 1 {
		t.Errorf("%d scores record the unavailable model, want 1", n)
	}
	if calls.Load() != 1 {
		t.Errorf("%d calls to the model, want one: a missing model doesn't come back on a retry", calls.Load())
	}

	// The summary job fails once, without retries and without a summary.
	client.Command("queue:work --queue=summaries --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("failed_jobs", 1)
	client.AssertDatabaseMissing("item_summaries", db.Values{"item_id": id})
	if calls.Load() != 2 {
		t.Errorf("%d calls to the model, want one for the summary", calls.Load())
	}

	warnings := modelWarnings(admin)
	if w := warnings["model-signals"]; !strings.HasPrefix(w.Text, "The configured scoring model is unavailable") ||
		!strings.Contains(w.Text, "made-up-model") || w.Href != "/admin/costs" {
		t.Errorf("scoring warning = %+v", w)
	}
	if w := warnings["model-summary"]; !strings.HasPrefix(w.Text, "The configured summary model is unavailable") {
		t.Errorf("summary warning = %+v", w)
	}

	// The warnings hold for an hour after the last such answer.
	client.Travel(61 * time.Minute)
	if warnings := modelWarnings(admin); len(warnings) != 0 {
		t.Errorf("warnings an hour later: %+v", warnings)
	}

	// Once the model is fixed, the backfill scores the item again.
	client.Command("scoring:backfill --since=7d").AssertSuccessful().AssertErrorOutputContains("Queued 1")
	s.Enricher.Scorer = decide.Fake{Scorer: "llm-sonnet"}
	client.Command("queue:work --queue=enrich --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseHas("item_enrichments", db.Values{"item_id": id, "scorer": "llm-sonnet"})
	client.AssertDatabaseHas("item_scores", db.Values{"item_id": id, "scorer": "llm-sonnet", "error": nil})
}

func TestAnUnavailableAgentModelTellsThePersonAndWarns(t *testing.T) {
	server, calls := unknownModel(t)
	client := tests.New(t, laraveltest.Env(map[string]string{"ANTHROPIC_API_KEY": "test-key", "ANTHROPIC_API_BASE": server.URL}))
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)

	reader.From("/agent").PostJSON("/agent/messages", map[string]any{"text": "Less crypto, please."}).
		AssertRedirectContains("/agent?conversation=")

	c := latestConversation(t, client, reader, user.ID)
	if c.State != "failed" || len(c.Messages) != 2 || c.Messages[1].Role != "notice" ||
		!strings.HasPrefix(c.Messages[1].Body, "The assistant is unavailable right now.") {
		t.Errorf("conversation %+v", c)
	}
	if calls.Load() != 1 {
		t.Errorf("%d calls, want one", calls.Load())
	}
	if w := modelWarnings(asAdmin(client))["model-agent"]; !strings.HasPrefix(w.Text, "The configured agent model is unavailable") {
		t.Errorf("agent warning = %+v", w)
	}
}
