package ai_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"app/internal/ai"
)

type callLog struct {
	mu    sync.Mutex
	calls []ai.Call
}

func (l *callLog) LogCall(_ context.Context, call ai.Call) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)

	return nil
}

func testGateway(t *testing.T) (*ai.Gateway, *callLog, *[]time.Duration) {
	t.Helper()
	cfg, err := ai.LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	log := &callLog{}
	g := ai.NewGateway(cfg, log, func(context.Context) time.Time { return time.Unix(0, 0) })
	var waits []time.Duration
	g.Sleep = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}

	return g, log, &waits
}

func TestTheGatewayRetriesRateLimitsAndLogsEveryAttempt(t *testing.T) {
	g, log, waits := testGateway(t)
	attempts := 0

	err := g.Do(ai.WithItem(context.Background(), 7), "summary", "anthropic", "claude-haiku-5-5", func(context.Context) (ai.Usage, error) {
		attempts++
		if attempts == 1 {
			return ai.Usage{}, &ai.StatusError{Provider: "anthropic", StatusCode: 429, RetryAfter: 30 * time.Second}
		}
		return ai.Tokens(1_000_000, 100_000), nil
	})

	if err != nil || attempts != 2 {
		t.Fatalf("Do = %v after %d attempts, want success on the second", err, attempts)
	}
	if len(*waits) != 1 || (*waits)[0] < 30*time.Second {
		t.Errorf("waits = %v, want one of at least the Retry-After", *waits)
	}
	if len(log.calls) != 2 {
		t.Fatalf("logged %d calls, want 2", len(log.calls))
	}
	failed, ok := log.calls[0], log.calls[1]
	if failed.Error == "" || failed.Cost != nil || *failed.ItemID != 7 {
		t.Errorf("failed attempt = %+v, want its error, no cost and the item", failed)
	}
	// Haiku: $0.10 per million input tokens and $0.50 per million output.
	if ok.Cost == nil || *ok.Cost < 0.149 || *ok.Cost > 0.151 || ok.Task != "summary" {
		t.Errorf("cost = %v, want 0.15 for the summary", ok.Cost)
	}
}

func TestTheGatewayDoesNotRetryAPermanentError(t *testing.T) {
	g, log, _ := testGateway(t)
	attempts := 0

	err := g.Do(context.Background(), "summary", "anthropic", "claude-haiku-5-5", func(context.Context) (ai.Usage, error) {
		attempts++
		return ai.Usage{}, &ai.StatusError{Provider: "anthropic", StatusCode: 400}
	})

	if err == nil || attempts != 1 || len(log.calls) != 1 {
		t.Errorf("Do = %v after %d attempts, %d logged; want one failed attempt", err, attempts, len(log.calls))
	}
}

func TestTheGatewayGivesUpAfterItsRetries(t *testing.T) {
	g, _, _ := testGateway(t)
	attempts := 0

	err := g.Do(context.Background(), "embedding", "voyage", "voyage-4", func(context.Context) (ai.Usage, error) {
		attempts++
		return ai.Usage{}, &ai.StatusError{Provider: "voyage", StatusCode: 503}
	})

	if want := g.Config.Providers["voyage"].Retries + 1; err == nil || attempts != want {
		t.Errorf("Do = %v after %d attempts, want an error after %d", err, attempts, want)
	}
}

func TestADisabledProviderIsNotCalled(t *testing.T) {
	g, log, _ := testGateway(t)
	g.Disabled["anthropic"] = "ANTHROPIC_API_KEY is not set"

	err := g.Do(context.Background(), "summary", "anthropic", "claude-haiku-5-5", func(context.Context) (ai.Usage, error) {
		t.Error("the call was made")
		return ai.Usage{}, nil
	})

	if !errors.Is(err, ai.ErrDisabled) || len(log.calls) != 0 {
		t.Errorf("Do = %v with %d logged calls, want ErrDisabled and none", err, len(log.calls))
	}
}

func TestTheMeterAddsUpCostsAndKnowsWhenOneIsMissing(t *testing.T) {
	g, _, _ := testGateway(t)
	call := func(ctx context.Context, provider, model string) {
		_ = g.Do(ctx, "eval_signals", provider, model, func(context.Context) (ai.Usage, error) {
			return ai.Tokens(500_000, 0), nil
		})
	}

	priced := &ai.Meter{}
	ctx := ai.WithMeter(context.Background(), priced)
	call(ctx, "voyage", "voyage-4")
	call(ctx, "voyage", "voyage-4")
	if cost := priced.Cost(); cost == nil || *cost < 0.0599 || *cost > 0.0601 {
		t.Errorf("cost = %v, want 0.06", cost)
	}

	unpriced := &ai.Meter{}
	ctx = ai.WithMeter(context.Background(), unpriced)
	call(ctx, "voyage", "voyage-4")
	call(ctx, "anthropic", "a-model-without-a-price")
	if cost := unpriced.Cost(); cost != nil {
		t.Errorf("cost = %v, want none when a model has no price", *cost)
	}
}

func TestAConfigFileOverridesTheDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ai.json")
	err := os.WriteFile(path, []byte(`{
		"tasks": {"summary": {"provider": "anthropic", "model": "claude-sonnet-5-5"}},
		"prices": {"anthropic/claude-sonnet-5-5": {"input": 3, "output": 15}}
	}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := ai.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	if got := cfg.Tasks["summary"].Model; got != "claude-sonnet-5-5" {
		t.Errorf("summary model = %q, want the override", got)
	}
	if _, ok := cfg.Tasks["embedding"]; !ok {
		t.Error("the embedding task was dropped, want the default kept")
	}
	if cost := cfg.Cost("anthropic", "claude-sonnet-5-5", ai.Tokens(1_000_000, 0)); cost == nil || *cost != 3 {
		t.Errorf("cost = %v, want the overridden price", cost)
	}
	read, write := 1_000_000, 1_000_000
	cached := ai.Usage{InputTokens: new(int), OutputTokens: new(int), CacheReadTokens: &read, CacheWriteTokens: &write}
	if cost := cfg.Cost("anthropic", "claude-sonnet-5-5", cached); cost == nil || *cost < 4.049 || *cost > 4.051 {
		t.Errorf("cost of cache reads and writes = %v, want 0.3 + 3.75 (0.1 and 1.25 times the input price)", cost)
	}
	if cost := mustDefaults(t).Cost("anthropic", "claude-sonnet-5-5", cached); cost == nil || *cost < 2.599 || *cost > 2.601 {
		t.Errorf("cost of cache reads and writes = %v, want 0.10 + 2.50 from the price table", cost)
	}
	if _, err := cfg.Scorer("no-such-scorer"); err == nil {
		t.Error("an unknown scorer has a route")
	}
}

func TestARateLimitWithoutRetryAfterWaitsLonger(t *testing.T) {
	g, log, waits := testGateway(t)
	attempts := 0

	err := g.Do(context.Background(), "embedding", "voyage", "voyage-4", func(context.Context) (ai.Usage, error) {
		attempts++
		if attempts == 1 {
			return ai.Usage{}, &ai.StatusError{Provider: "voyage", StatusCode: 429}
		}
		return ai.Tokens(10, 0), nil
	})

	if err != nil {
		t.Fatal(err)
	}
	if len(*waits) != 1 || (*waits)[0] < 20*time.Second || (*waits)[0] > 30*time.Second {
		t.Errorf("waits = %v, want 20–30 s (Voyage's rate_limit_backoff with jitter)", *waits)
	}
	if log.calls[0].InputTokens != nil || log.calls[0].Cost != nil {
		t.Errorf("failed attempt = %+v, want no tokens and no cost", log.calls[0])
	}
}

func TestAutoPicksTheLLMWithAKeyAndLayaWithout(t *testing.T) {
	cases := []struct {
		signals, shadow string
		llm             bool
		active, shadows string
	}{
		{"auto", "auto", true, "llm-sonnet", "laya-multilingual"},
		{"auto", "auto", false, "laya-multilingual", "none"},
		{"laya-multilingual", "auto", true, "laya-multilingual", "llm-sonnet"},
		{"llm-haiku", "auto", true, "llm-haiku", "laya-multilingual"},
		{"llm-sonnet", "auto", false, "llm-sonnet", "none"},
		{"auto", "none", true, "llm-sonnet", "none"},
		{"auto", "llm-sonnet", true, "llm-sonnet", "none"},
	}
	for _, c := range cases {
		cfg, err := ai.LoadConfig("")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Tasks[ai.TaskSignals] = ai.Route{Scorer: c.signals}
		cfg.Tasks[ai.TaskSignalsShadow] = ai.Route{Scorer: c.shadow}

		cfg.ResolveScorers(c.llm)

		if got := cfg.Tasks[ai.TaskSignals].Scorer; got != c.active {
			t.Errorf("%+v: active = %s", c, got)
		}
		if got := cfg.Tasks[ai.TaskSignalsShadow].Scorer; got != c.shadows {
			t.Errorf("%+v: shadow = %s", c, got)
		}
	}
}

func TestTasteNeedsAnEmbeddingModelWithNestedDimensions(t *testing.T) {
	cfg, err := ai.LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.TasteModel(); got == "" || got != cfg.Tasks[ai.TaskEmbedding].Model {
		t.Errorf("taste model = %q, want the default embedding model", got)
	}

	route := cfg.Tasks[ai.TaskEmbedding]
	route.Model = "some-other-embedding"
	cfg.Tasks[ai.TaskEmbedding] = route
	if got := cfg.TasteModel(); got != "" {
		t.Errorf("taste model = %q for a model without nested dimensions, want none", got)
	}
}

func mustDefaults(t *testing.T) ai.Config {
	t.Helper()
	cfg, err := ai.LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}

	return cfg
}
