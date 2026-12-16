package ai

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// The task names: what a model call is for. ai_calls groups costs by them.
const (
	TaskSignals       = "signals"
	TaskSignalsShadow = "signals_shadow"
	TaskSummary       = "summary"
	TaskEmbedding     = "embedding"
	TaskLabels        = "labels"
	TaskAgent         = "agent"
	// TaskExpanderDraft writes and adapts expander scripts (ADR 0012).
	TaskExpanderDraft = "expander_draft"
	// TaskLabelTranslation writes labels' titles and descriptions in the
	// app's other languages.
	TaskLabelTranslation = "label_translation"
)

//go:embed defaults.json
var defaultsJSON []byte

// Config is the model registry: which provider and model serve each task,
// the scorers (deciders) that can answer the rubric, provider limits and the
// price table. Defaults come from defaults.json; a file named by
// AI_CONFIG_FILE and environment variables override them (services.New).
type Config struct {
	Tasks     map[string]Route            `json:"tasks"`
	Scorers   map[string]Route            `json:"scorers"`
	Providers map[string]ProviderSettings `json:"providers"`
	// Prices are in US dollars per million tokens, keyed "provider/model".
	Prices map[string]Price `json:"prices"`
}

// Route says who serves a task or scorer. A signals task names a scorer
// instead of a provider and model; Share is the share of items a shadow
// scorer sees.
type Route struct {
	Scorer string `json:"scorer,omitempty"`
	// Fallback is the scorer asked when Scorer gives no usable answer.
	Fallback string         `json:"fallback,omitempty"`
	Share    float64        `json:"share,omitempty"`
	Provider string         `json:"provider,omitempty"`
	Model    string         `json:"model,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
}

// Float returns a numeric parameter, or fallback.
func (r Route) Float(name string, fallback float64) float64 {
	if v, ok := r.Params[name].(float64); ok {
		return v
	}

	return fallback
}

// Int returns a whole-number parameter, or fallback.
func (r Route) Int(name string, fallback int) int {
	if v, ok := r.Params[name].(float64); ok {
		return int(v)
	}

	return fallback
}

// String returns a text parameter, or fallback.
func (r Route) String(name, fallback string) string {
	if v, ok := r.Params[name].(string); ok && v != "" {
		return v
	}

	return fallback
}

// ProviderSettings limit the calls to one provider.
type ProviderSettings struct {
	// Timeout bounds one attempt.
	Timeout Duration `json:"timeout"`
	// Concurrency is how many calls to the provider run at once per process.
	Concurrency int `json:"concurrency"`
	// Retries is how many times a call is repeated after a 429, a 5xx or a
	// network error.
	Retries int `json:"retries"`
	// Backoff is the wait before the first retry; it doubles after each.
	Backoff Duration `json:"backoff"`
	// RateLimitBackoff, when set, replaces Backoff after a 429 without a
	// Retry-After: a per-minute limit isn't over in a few seconds.
	RateLimitBackoff Duration `json:"rate_limit_backoff,omitempty"`
}

// Price is US dollars per million input and output tokens. Prompt cache
// reads and writes have their own prices; without them they cost 0.1 and
// 1.25 times the input price (Anthropic's usual factors, 5-minute cache).
type Price struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
}

// Duration reads "90s" style durations from JSON.
type Duration time.Duration

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	*d = Duration(parsed)

	return err
}

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

// LoadConfig reads the defaults and, if path isn't empty, merges the file at
// path over them: its tasks, scorers, providers and prices replace the
// default entries of the same name.
func LoadConfig(path string) (Config, error) {
	var cfg Config
	if err := json.Unmarshal(defaultsJSON, &cfg); err != nil {
		return cfg, fmt.Errorf("ai defaults: %w", err)
	}
	if path == "" {
		return cfg, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	var override Config
	if err := json.Unmarshal(data, &override); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	merge(cfg.Tasks, override.Tasks)
	merge(cfg.Scorers, override.Scorers)
	merge(cfg.Providers, override.Providers)
	merge(cfg.Prices, override.Prices)

	return cfg, nil
}

func merge[V any](into, from map[string]V) {
	for k, v := range from {
		into[k] = v
	}
}

// Scorer choices that aren't scorer names.
const (
	// AutoScorer picks by the providers that have keys.
	AutoScorer = "auto"
	// NoScorer turns the shadow scorer off.
	NoScorer = "none"
)

// The scorers "auto" chooses between.
const (
	LLMScorer  = "llm-sonnet"
	LayaScorer = "laya-multilingual"
	// LLMLabeller labels articles: a yes/no question per label is an easier
	// task than the rubric, and every article gets one call.
	LLMLabeller = "llm-haiku"
)

// ResolveScorers replaces "auto": with an Anthropic key the LLM scorer is
// active and Laya its shadow, without one Laya is active and no shadow
// runs. An auto shadow is the other of the two, next to an explicit active
// scorer, and only when the LLM can run.
func (c *Config) ResolveScorers(llm bool) {
	signals, shadow := c.Tasks[TaskSignals], c.Tasks[TaskSignalsShadow]
	if signals.Scorer == AutoScorer || signals.Scorer == "" {
		signals.Scorer = LayaScorer
		if llm {
			signals.Scorer = LLMScorer
		}
	}
	if shadow.Scorer == AutoScorer || shadow.Scorer == "" {
		shadow.Scorer = NoScorer
		if llm {
			shadow.Scorer = LLMScorer
			if c.Scorers[signals.Scorer].Provider == "anthropic" {
				shadow.Scorer = LayaScorer
			}
		}
	}
	if shadow.Scorer == signals.Scorer {
		shadow.Scorer = NoScorer
	}
	c.Tasks[TaskSignals], c.Tasks[TaskSignalsShadow] = signals, shadow

	// Labels only an LLM may give are worth asking for, so without a key
	// there is no labeller.
	labels := c.Tasks[TaskLabels]
	if labels.Scorer == AutoScorer || labels.Scorer == "" {
		labels.Scorer = NoScorer
		if llm {
			labels.Scorer = LLMLabeller
		}
	}
	c.Tasks[TaskLabels] = labels
}

// TasteModel is the embedding model when its first 256 dimensions, on their
// own, are an embedding too (trained so, "Matryoshka"), as the stream's
// taste similarity needs (the generated column taste_embedding). The
// embedding task's nested_256_models parameter lists those models. For any
// other model it is empty, and the stream ranks without taste.
func (c Config) TasteModel() string {
	route := c.Tasks[TaskEmbedding]
	models, _ := route.Params["nested_256_models"].([]any)
	for _, m := range models {
		if m == route.Model {
			return route.Model
		}
	}

	return ""
}

// Scorer returns the route of the named scorer.
func (c Config) Scorer(name string) (Route, error) {
	route, ok := c.Scorers[name]
	if !ok {
		return route, fmt.Errorf("no scorer named %q in the AI config", name)
	}

	return route, nil
}

// Paid reports whether calls to provider's model cost money: the model has
// a price above zero in the table, or, not in the table, the provider has
// one (an Anthropic model added without a price is still paid for). Laya,
// the fake provider and anything local have no price and are never paid.
func (c Config) Paid(provider, model string) bool {
	if price, ok := c.Prices[provider+"/"+model]; ok {
		return price.paid()
	}
	prefix := provider + "/"
	for key, price := range c.Prices {
		if strings.HasPrefix(key, prefix) && price.paid() {
			return true
		}
	}

	return false
}

func (p Price) paid() bool { return p.Input > 0 || p.Output > 0 || p.CacheRead > 0 || p.CacheWrite > 0 }

// Cost prices a call's usage; it is nil when the model has no price in the
// table.
func (c Config) Cost(provider, model string, u Usage) *float64 {
	price, ok := c.Prices[provider+"/"+model]
	if !ok {
		return nil
	}
	read := cmp.Or(price.CacheRead, price.Input*0.1)
	write := cmp.Or(price.CacheWrite, price.Input*1.25)
	cost := (float64(deref(u.InputTokens))*price.Input +
		float64(deref(u.OutputTokens))*price.Output +
		float64(deref(u.CacheReadTokens))*read +
		float64(deref(u.CacheWriteTokens))*write) / 1e6

	return &cost
}
