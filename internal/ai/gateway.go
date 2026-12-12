package ai

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"sync"
	"time"
)

// ErrDisabled is returned for a call to a provider that isn't configured,
// such as Anthropic without an API key.
var ErrDisabled = errors.New("provider disabled")

// ErrModelUnavailable is a provider's answer that it doesn't know the
// configured model or doesn't serve it (a typo, or a retired model). It
// won't change on a retry; callers fall back or give up, and /admin warns
// while such answers keep coming (ai_calls.error carries its text).
var ErrModelUnavailable = errors.New("the model is unavailable")

// StatusError is an HTTP error answer from a provider.
type StatusError struct {
	Provider   string
	StatusCode int
	Message    string
	// RetryAfter is the provider's Retry-After, if it sent one.
	RetryAfter time.Duration
	// ModelUnavailable: the provider doesn't know or serve the model.
	ModelUnavailable bool
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("%s: HTTP %d", e.Provider, e.StatusCode)
	if e.ModelUnavailable {
		msg += ": " + ErrModelUnavailable.Error()
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}

	return msg
}

// Unwrap makes a model the provider doesn't know ErrModelUnavailable.
func (e *StatusError) Unwrap() error {
	if e.ModelUnavailable {
		return ErrModelUnavailable
	}

	return nil
}

// Retryable reports whether trying again may help: rate limits, overload and
// server errors.
func (e *StatusError) Retryable() bool {
	return e.StatusCode == http.StatusTooManyRequests || e.StatusCode == http.StatusRequestTimeout || e.StatusCode >= 500
}

// Usage is what a call consumed. Tokens are nil when the provider didn't say.
// InputTokens are the uncached input; the prompt is InputTokens plus the
// cache reads and writes.
type Usage struct {
	InputTokens  *int
	OutputTokens *int
	// CacheReadTokens and CacheWriteTokens are prompt tokens read from and
	// written to the provider's prompt cache.
	CacheReadTokens  *int
	CacheWriteTokens *int
	// Model is the model that answered, when it isn't the one asked for (a
	// server-side refusal fallback).
	Model string
}

// Tokens builds a Usage from known token counts.
func Tokens(input, output int) Usage {
	return Usage{InputTokens: &input, OutputTokens: &output}
}

// Call is one logged attempt of a model call.
type Call struct {
	Task             string
	Provider         string
	Model            string
	InputTokens      *int
	OutputTokens     *int
	CacheReadTokens  *int
	CacheWriteTokens *int
	// Cost is in US dollars; nil when the model has no price.
	Cost    *float64
	Latency time.Duration
	ItemID  *int64
	Error   string
	At      time.Time
}

// CallLog stores calls; internal/store writes them to ai_calls.
type CallLog interface {
	LogCall(ctx context.Context, call Call) error
}

// Gateway runs every model call: it bounds concurrency per provider, times
// out and retries attempts, and logs each attempt with its cost.
type Gateway struct {
	Config Config
	Log    CallLog
	Now    func(ctx context.Context) time.Time
	// Disabled names providers that must not be called, with the reason.
	Disabled map[string]string
	// Sleep waits between retries; tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
	// DailyBudget caps what the model calls of a UTC day may cost, in US
	// dollars, across all tasks and processes (AI_DAILY_BUDGET_USD); 0
	// turns the cap off. Spent reads the day's spend from the call log.
	// Calls to models without a price (Laya, local scoring) don't count
	// and are never refused.
	DailyBudget float64
	Spent       func(ctx context.Context, since time.Time) (float64, error)

	limits map[string]chan struct{}
	budget budget
}

// NewGateway returns a gateway with a concurrency limit per configured
// provider.
func NewGateway(cfg Config, log CallLog, now func(ctx context.Context) time.Time) *Gateway {
	g := &Gateway{Config: cfg, Log: log, Now: now, Disabled: map[string]string{}, Sleep: sleep, limits: map[string]chan struct{}{}}
	for name, p := range cfg.Providers {
		g.limits[name] = make(chan struct{}, max(p.Concurrency, 1))
	}

	return g
}

// Enabled reports whether provider may be called.
func (g *Gateway) Enabled(provider string) bool {
	_, disabled := g.Disabled[provider]

	return !disabled
}

// Do runs fn as a call for task to provider's model: within the provider's
// concurrency limit, each attempt bounded by its timeout, retried after
// retryable errors with exponential backoff and jitter. Every attempt is
// logged to the call log.
func (g *Gateway) Do(ctx context.Context, task, provider, model string, fn func(ctx context.Context) (Usage, error)) error {
	if reason, disabled := g.Disabled[provider]; disabled {
		return fmt.Errorf("%s: %w (%s)", provider, ErrDisabled, reason)
	}
	if err := g.allow(ctx, provider, model); err != nil {
		return fmt.Errorf("%s: %w", provider, err)
	}
	settings := g.Config.Providers[provider]

	limit := g.limits[provider]
	if limit != nil {
		select {
		case limit <- struct{}{}:
			defer func() { <-limit }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	for attempt := 0; ; attempt++ {
		usage, err := g.attempt(ctx, task, provider, model, settings, fn)
		if err == nil || attempt >= settings.Retries || !Retryable(ctx, err) {
			return err
		}

		backoff := time.Duration(settings.Backoff)
		var status *StatusError
		isStatus := errors.As(err, &status)
		if isStatus && status.StatusCode == http.StatusTooManyRequests && status.RetryAfter == 0 && settings.RateLimitBackoff > 0 {
			backoff = time.Duration(settings.RateLimitBackoff)
		}
		wait := backoff<<attempt + rand.N(backoff/2+1)
		if isStatus && status.RetryAfter > wait {
			wait = status.RetryAfter
		}
		slog.DebugContext(ctx, "AI call failed; retrying.", "task", task, "provider", provider, "error", err, "wait", wait, "usage", usage)
		if err := g.Sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func (g *Gateway) attempt(ctx context.Context, task, provider, model string, settings ProviderSettings, fn func(ctx context.Context) (Usage, error)) (Usage, error) {
	attemptCtx := ctx
	if settings.Timeout > 0 {
		var cancel context.CancelFunc
		attemptCtx, cancel = context.WithTimeout(ctx, time.Duration(settings.Timeout))
		defer cancel()
	}

	started := time.Now()
	usage, err := fn(attemptCtx)
	call := Call{
		Task:             task,
		Provider:         provider,
		Model:            cmp.Or(usage.Model, model),
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		Latency:          time.Since(started),
		ItemID:           itemOf(ctx),
		At:               g.Now(ctx),
	}
	if usage.InputTokens != nil {
		call.Cost = g.Config.Cost(provider, call.Model, usage)
		g.spend(call.At, call.Cost)
	}
	if err != nil {
		call.Error = err.Error()
	}
	if m, ok := ctx.Value(meterKey{}).(*Meter); ok {
		m.add(call)
	}
	if g.Log != nil {
		if logErr := g.Log.LogCall(context.WithoutCancel(ctx), call); logErr != nil {
			slog.ErrorContext(ctx, "Logging an AI call failed.", "task", task, "error", logErr)
		}
	}

	return usage, err
}

// Retryable reports whether err is worth another attempt: a retryable
// status, a network error, or an attempt's own timeout (not the caller's).
func Retryable(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var status *StatusError
	if errors.As(err, &status) {
		return status.Retryable()
	}
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr)
}

func deref(n *int) int {
	if n == nil {
		return 0
	}

	return *n
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type itemKey struct{}

// WithItem marks the calls made with ctx as made for item id.
func WithItem(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, itemKey{}, id)
}

func itemOf(ctx context.Context) *int64 {
	if id, ok := ctx.Value(itemKey{}).(int64); ok {
		return &id
	}

	return nil
}

// Meter adds up the calls made with a context, such as one eval entry's.
type Meter struct {
	mu    sync.Mutex
	calls int
	cost  float64
	// unpriced counts calls whose model has no price.
	unpriced int
}

// WithMeter adds the calls made with ctx to m.
func WithMeter(ctx context.Context, m *Meter) context.Context {
	return context.WithValue(ctx, meterKey{}, m)
}

type meterKey struct{}

func (m *Meter) add(call Call) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if call.InputTokens == nil {
		return
	}
	if call.Cost == nil {
		m.unpriced++
		return
	}
	m.cost += *call.Cost
}

// Cost is the cost of the metered calls, nil if any had no price.
func (m *Meter) Cost() *float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calls == 0 || m.unpriced > 0 {
		return nil
	}
	cost := m.cost

	return &cost
}
