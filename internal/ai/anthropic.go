package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultAnthropicBase is used when ANTHROPIC_API_BASE is empty.
const DefaultAnthropicBase = "https://api.anthropic.com"

// Anthropic calls Claude through the official Go SDK.
type Anthropic struct {
	client anthropic.Client
}

// NewAnthropic builds a client from our own settings only. The SDK would
// otherwise also read ANTHROPIC_BASE_URL and other ANTHROPIC_* variables
// from the environment, which some hosts set for their own use. Retries are
// the gateway's, so the SDK makes one attempt.
func NewAnthropic(apiKey, baseURL string, httpClient *http.Client) *Anthropic {
	if baseURL == "" {
		baseURL = DefaultAnthropicBase
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	return &Anthropic{client: anthropic.NewClient(
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(apiKey),
		option.WithBaseURL(baseURL),
		option.WithHTTPClient(httpClient),
		option.WithMaxRetries(0),
		option.WithoutOpenTelemetry(),
	)}
}

// Message is one request: a system prompt and a user turn. With a Schema,
// the answer is JSON that follows it (structured output).
type Message struct {
	Model  string
	System string
	// Prefix is the stable start of the user turn (such as the questions
	// every article is asked); it is cached, so that only Prompt, which
	// follows it, is paid in full on the next call.
	Prefix    string
	Prompt    string
	MaxTokens int
	// Fallbacks turns on server-side refusal fallbacks: "default" lets the
	// API answer a declined request with the model it recommends.
	Fallbacks string
	// Effort is low, medium, high, xhigh or max; empty keeps the model's
	// default.
	Effort string
	Schema map[string]any
}

// Reply is the model's text answer and its token use. Usage is empty when
// no answer arrived (an HTTP error), so the call is logged without tokens.
type Reply struct {
	Text  string
	Usage Usage
}

// ErrRefused is returned when the model declined to answer.
var ErrRefused = errors.New("the model declined to answer")

// ErrMaxTokens is returned when the answer was cut off at max_tokens.
// Thinking counts against max_tokens, so a short answer needs room too.
var ErrMaxTokens = errors.New("the answer was cut off at max_tokens")

// Send makes one Messages API call.
func (a *Anthropic) Send(ctx context.Context, m Message) (Reply, error) {
	prompt := []anthropic.ContentBlockParamUnion{anthropic.NewTextBlock(m.Prompt)}
	if m.Prefix != "" {
		prefix := anthropic.TextBlockParam{Text: m.Prefix, CacheControl: anthropic.NewCacheControlEphemeralParam()}
		prompt = append([]anthropic.ContentBlockParamUnion{{OfText: &prefix}}, prompt...)
	}
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(m.Model),
		MaxTokens: int64(m.MaxTokens),
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(prompt...)},
	}
	if m.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: m.System}}
	}
	if m.Effort != "" {
		params.OutputConfig.Effort = anthropic.OutputConfigEffort(m.Effort)
	}
	if m.Schema != nil {
		params.OutputConfig.Format = anthropic.JSONOutputFormatParam{Schema: m.Schema}
	}

	res, err := a.Messages(ctx, params, m.Fallbacks)
	if err != nil {
		return Reply{}, err
	}

	reply := Reply{Usage: UsageOf(res, m.Model)}
	switch res.StopReason {
	case anthropic.StopReasonRefusal:
		return reply, ErrRefused
	case anthropic.StopReasonMaxTokens:
		return reply, fmt.Errorf("anthropic: %w (%d): raise the task's max_tokens", ErrMaxTokens, m.MaxTokens)
	}

	var text strings.Builder
	for _, block := range res.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	reply.Text = strings.TrimSpace(text.String())

	return reply, nil
}

// statusError turns the SDK's API error into a StatusError, so that the
// gateway can tell retryable answers apart.
func statusError(err error) error {
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) {
		return err
	}
	status := &StatusError{Provider: "anthropic", StatusCode: apiErr.StatusCode, Message: apiErr.Message,
		// The Messages API answers a model it doesn't know or no longer
		// serves with 404 not_found_error; nothing else in a request is
		// looked up.
		ModelUnavailable: apiErr.StatusCode == http.StatusNotFound || apiErr.Type() == anthropic.ErrorTypeNotFoundError}
	if apiErr.Response != nil {
		status.RetryAfter = retryAfter(apiErr.Response.Header.Get("Retry-After"))
	}

	return status
}

// retryAfter reads a Retry-After header: seconds or an HTTP date.
func retryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(time.Until(at), 0)
	}

	return 0
}

// FallbackBeta is the beta that turns on server-side refusal fallbacks.
const FallbackBeta = "server-side-fallback-2026-07-01"

// Messages makes one Messages API call with the request as given, for
// callers that run their own tool loop (the agent). With fallbacks set
// ("default"), a request the model declines is answered by the fallback
// model the API recommends, in the same call. Errors are mapped as for
// Send; stop reasons are the caller's to check.
func (a *Anthropic) Messages(ctx context.Context, params anthropic.MessageNewParams, fallbacks string) (*anthropic.Message, error) {
	var opts []option.RequestOption
	if fallbacks != "" {
		opts = append(opts, option.WithHeaderAdd("anthropic-beta", FallbackBeta), option.WithJSONSet("fallbacks", fallbacks))
	}
	res, err := a.client.Messages.New(ctx, params, opts...)
	if err != nil {
		return nil, statusError(err)
	}

	return res, nil
}

// UsageOf is a response's token use, with its prompt cache reads and
// writes. Model is set when another model than asked answered (a refusal
// fallback), so the call is priced as that model's.
func UsageOf(res *anthropic.Message, asked string) Usage {
	u := Tokens(int(res.Usage.InputTokens), int(res.Usage.OutputTokens))
	read, write := int(res.Usage.CacheReadInputTokens), int(res.Usage.CacheCreationInputTokens)
	u.CacheReadTokens, u.CacheWriteTokens = &read, &write
	if res.Model != "" && string(res.Model) != asked {
		u.Model = string(res.Model)
	}

	return u
}
