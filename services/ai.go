package services

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"

	"app/internal/ai"
	"app/internal/ai/agent"
	"app/internal/ai/decide"
	"app/internal/ai/enrich"
	"app/internal/ingest/expand"
	"app/internal/store"
)

// AI holds the model gateway and the providers behind it (internal/ai).
type AI struct {
	Config  ai.Config
	Gateway *ai.Gateway
	// Anthropic is nil without an Anthropic key (AnthropicKey).
	Anthropic *ai.Anthropic
	Voyage    *ai.Voyage
	Laya      Laya
	// Fake swaps every provider for a fake. Only tests can turn it on.
	Fake bool
}

// Laya is where the Laya decision server listens.
type Laya struct {
	URL    string
	APIKey string
	HTTP   *http.Client
}

// Eval holds the eval set's settings.
type Eval struct {
	// DailySample is how many random items a day are offered for curation.
	DailySample int
}

func newAI(env *config.Env, appEnv config.Environment, st *store.Store) *AI {
	cfg, err := ai.LoadConfig(env.String("AI_CONFIG_FILE", ""))
	if err != nil {
		panic(fmt.Errorf("AI config: %w", err))
	}

	setScorer := func(task, variable string) {
		if name := env.String(variable, ""); name != "" {
			route := cfg.Tasks[task]
			route.Scorer = name
			cfg.Tasks[task] = route
		}
	}
	setScorer(ai.TaskSignals, "SIGNALS_SCORER")
	setScorer(ai.TaskSignalsShadow, "SIGNALS_SHADOW_SCORER")
	setScorer(ai.TaskLabels, "LABELS_SCORER")
	shadow := cfg.Tasks[ai.TaskSignalsShadow]
	shadow.Share = env.Value("SIGNALS_SHADOW_SHARE", shadow.Share, parseShare)
	cfg.Tasks[ai.TaskSignalsShadow] = shadow
	setModel := func(task, variable string) {
		route := cfg.Tasks[task]
		route.Model = env.String(variable, route.Model)
		cfg.Tasks[task] = route
	}
	setModel(ai.TaskSummary, "SUMMARY_MODEL")
	setModel(ai.TaskEmbedding, "EMBEDDING_MODEL")
	setModel(ai.TaskAgent, "AGENT_MODEL")

	a := &AI{
		Config:  cfg,
		Gateway: ai.NewGateway(cfg, st, date.Now),
		Voyage: &ai.Voyage{
			BaseURL: env.String("VOYAGE_API_BASE", ai.DefaultVoyageBase),
			APIKey:  env.String("VOYAGE_API_KEY", ""),
		},
		Laya: Laya{
			URL:    env.String("LAYA_URL", "http://127.0.0.1:8706"),
			APIKey: env.String("LAYA_API_KEY", ""),
			HTTP:   &http.Client{},
		},
		Fake: appEnv == config.Testing && env.Bool("AI_FAKE", false),
	}

	// The SDK is built from our key and ANTHROPIC_API_BASE only:
	// ANTHROPIC_BASE_URL is left to whoever set it.
	key := AnthropicKey(env)
	if key != "" {
		a.Anthropic = ai.NewAnthropic(key, env.String("ANTHROPIC_API_BASE", ai.DefaultAnthropicBase), &http.Client{})
	} else if !a.Fake {
		a.Gateway.Disabled["anthropic"] = NoAnthropicKey
	}
	// The global cap on model spend per UTC day (docs/how-to/limits.md).
	a.Gateway.DailyBudget = env.Value("AI_DAILY_BUDGET_USD", DefaultDailyBudget, parseDollars)
	a.Gateway.Spent = st.AISpentSince
	if a.Voyage.APIKey == "" && !a.Fake {
		a.Gateway.Disabled["voyage"] = "VOYAGE_API_KEY is not set"
	}
	for provider, reason := range a.Gateway.Disabled {
		slog.Warn("AI provider disabled: its tasks are skipped.", "provider", provider, "reason", reason)
	}

	a.Config.ResolveScorers(key != "")
	slog.Debug("Signals scorers.", "active", a.Config.Tasks[ai.TaskSignals].Scorer, "shadow", a.Config.Tasks[ai.TaskSignalsShadow].Scorer)

	return a
}

// DefaultDailyBudget is AI_DAILY_BUDGET_USD's default: what the model
// calls of a UTC day may cost together, in US dollars.
const DefaultDailyBudget = 25.0

func parseDollars(s string) (float64, error) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("want an amount in US dollars, 0 or more (0 turns the cap off), got %q", s)
	}

	return v, nil
}

// NoAnthropicKey is why Anthropic is disabled without a key.
const NoAnthropicKey = "neither NEWSGEISTER_ANTHROPIC_API_KEY nor ANTHROPIC_API_KEY is set"

// AnthropicKey is the Anthropic API key: NEWSGEISTER_ANTHROPIC_API_KEY,
// else ANTHROPIC_API_KEY. Some hosts (such as sandboxes that run coding
// agents) hide ANTHROPIC_API_KEY from the processes they start, so the
// app's own name comes first.
func AnthropicKey(env *config.Env) string {
	if key := env.String("NEWSGEISTER_ANTHROPIC_API_KEY", ""); key != "" {
		return key
	}

	return env.String("ANTHROPIC_API_KEY", "")
}

func parseShare(value string) (float64, error) {
	share, err := strconv.ParseFloat(value, 64)
	if err != nil || share < 0 || share > 1 {
		return 0, errors.New("isn't a share from 0 to 1")
	}

	return share, nil
}

// Decider returns the named scorer, logging its calls under task. Scorers
// come from the AI config; "laya-<engine>" also works for any Laya engine.
func (a *AI) Decider(name, task string) (decide.Decider, error) {
	route, err := a.Config.Scorer(name)
	if err != nil {
		engine, ok := strings.CutPrefix(name, "laya-")
		if !ok {
			return nil, err
		}
		route = ai.Route{Provider: "laya", Model: engine, Params: a.Config.Scorers["laya-multilingual"].Params}
	}
	if route.Provider == "anthropic" && a.Anthropic == nil {
		return nil, fmt.Errorf("scorer %s: %w (%s)", name, ai.ErrDisabled, NoAnthropicKey)
	}
	if a.Fake && task == ai.TaskLabels {
		return decide.Keywords{Scorer: name, Gateway: a.Gateway, Task: task}, nil
	}
	if a.Fake {
		return decide.Fake{Scorer: name, Gateway: a.Gateway, Task: task}, nil
	}

	switch route.Provider {
	case "laya":
		return &decide.Laya{
			Scorer:        name,
			Task:          task,
			URL:           a.Laya.URL,
			APIKey:        a.Laya.APIKey,
			Gateway:       a.Gateway,
			HTTP:          a.Laya.HTTP,
			Engine:        route.Model,
			MinConfidence: route.Float("min_confidence", 0),
			MaxChars:      route.Int("max_chars", 12000),
			MaxTokens:     route.Int("max_len", 0),
		}, nil
	case "anthropic":
		return &decide.LLM{
			Scorer:        name,
			Task:          task,
			Gateway:       a.Gateway,
			Client:        a.Anthropic,
			Model:         route.Model,
			MaxTokens:     route.Int("max_tokens", 8000),
			Effort:        route.String("effort", ""),
			MaxChars:      route.Int("max_chars", 24000),
			Fallbacks:     route.String("fallbacks", ""),
			MinConfidence: route.Float("min_confidence", 0.5),
		}, nil
	default:
		return nil, fmt.Errorf("scorer %s: unknown provider %q", name, route.Provider)
	}
}

// Labeller returns the labels task's labeller, or nil when there is none
// (no LLM key, or LABELS_SCORER=none). Only an LLM labeller's labels are
// shown and matched; another one (such as Laya, for measurements) only
// stores its answers.
func (a *AI) Labeller() decide.Decider {
	name := a.Config.Tasks[ai.TaskLabels].Scorer
	if name == "" || name == ai.NoScorer {
		return nil
	}
	labeller, err := a.Decider(name, ai.TaskLabels)
	if err != nil {
		slog.Warn("No labeller: stories get no labels that tiles show or rules match.", "labeller", name, "error", err)
		return nil
	}

	return labeller
}

// Agent returns the language model agent, or nil without an Anthropic key:
// then the Agent page offers quick answers only.
func (a *AI) Agent() *agent.Agent {
	route := a.Config.Tasks[ai.TaskAgent]
	if a.Anthropic == nil || route.Provider != "anthropic" {
		return nil
	}

	return &agent.Agent{
		Gateway:       a.Gateway,
		Client:        a.Anthropic,
		Model:         route.Model,
		MaxTokens:     route.Int("max_tokens", 4000),
		Effort:        route.String("effort", ""),
		MaxCalls:      route.Int("max_calls", 6),
		MaxTurnTokens: route.Int("max_turn_tokens", 60000),
		Fallbacks:     route.String("fallbacks", ""),
	}
}

// Embedder returns the embedding task's embedder.
func (a *AI) Embedder() ai.Embedder {
	route := a.Config.Tasks[ai.TaskEmbedding]
	if a.Fake {
		return ai.FakeEmbedder{Dimensions: route.Int("dimensions", 1024), Gateway: a.Gateway}
	}

	return &ai.VoyageEmbedder{Gateway: a.Gateway, Client: a.Voyage, Route: route}
}

// Summarizer returns the summary task's summarizer, or nil when its
// provider is disabled.
func (a *AI) Summarizer() ai.Summarizer {
	if a.Fake {
		return ai.FakeSummarizer{}
	}
	route := a.Config.Tasks[ai.TaskSummary]
	if a.Anthropic == nil || route.Provider != "anthropic" {
		return nil
	}

	return &ai.ClaudeSummarizer{Gateway: a.Gateway, Client: a.Anthropic, Route: route}
}

// ExpanderWriter returns the model that writes expander scripts, or nil
// when its provider is disabled.
func (a *AI) ExpanderWriter() expand.Writer {
	if a.Fake {
		return ai.FakeExpanderWriter{}
	}
	route := a.Config.Tasks[ai.TaskExpanderDraft]
	if a.Anthropic == nil || route.Provider != "anthropic" {
		return nil
	}

	return &ai.ClaudeExpanderWriter{Gateway: a.Gateway, Client: a.Anthropic, Route: route}
}

// LabelTranslator returns the model that translates labels, or nil when
// its provider is disabled.
func (a *AI) LabelTranslator() ai.LabelTranslator {
	if a.Fake {
		return ai.FakeLabelTranslator{}
	}
	route := a.Config.Tasks[ai.TaskLabelTranslation]
	if a.Anthropic == nil || route.Provider != "anthropic" {
		return nil
	}

	return &ai.ClaudeLabelTranslator{Gateway: a.Gateway, Client: a.Anthropic, Route: route}
}

// Pipeline builds the enrichment pipeline from the configured scorers
// (resolved from "auto" by newAI). An active scorer whose provider has no
// key stays in place, disabled, so items wait for it; a shadow or fallback
// scorer that can't run is left out.
func (a *AI) Pipeline(st *store.Store, threshold float64, window time.Duration) (*enrich.Pipeline, error) {
	signals := a.Config.Tasks[ai.TaskSignals]
	scorer, err := a.Decider(signals.Scorer, ai.TaskSignals)
	if errors.Is(err, ai.ErrDisabled) {
		slog.Warn("The signals scorer is disabled: items wait for enrichment until it can run.", "scorer", signals.Scorer, "error", err)
		scorer, err = decide.Disabled{Scorer: signals.Scorer, Reason: err.Error()}, nil
	}
	if err != nil {
		return nil, err
	}
	p := &enrich.Pipeline{
		Store:            st,
		Scorer:           scorer,
		Embedder:         a.Embedder(),
		Summarizer:       a.Summarizer(),
		Labeller:         a.Labeller(),
		ClusterThreshold: threshold,
		ClusterWindow:    window,
	}
	if signals.Fallback != "" && signals.Fallback != signals.Scorer {
		p.Fallback, _ = a.Decider(signals.Fallback, ai.TaskSignals)
	}

	shadow := a.Config.Tasks[ai.TaskSignalsShadow]
	if shadow.Scorer != "" && shadow.Scorer != ai.NoScorer && shadow.Scorer != signals.Scorer && shadow.Share > 0 {
		if p.Shadow, err = a.Decider(shadow.Scorer, ai.TaskSignalsShadow); err == nil {
			p.ShadowShare = shadow.Share
		}
	}

	return p, nil
}
