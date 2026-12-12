package ai

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Embedder turns an article's text into a vector for clustering and
// similarity.
type Embedder interface {
	Embed(ctx context.Context, text string) ([]float32, error)
	Model() string
}

// Summarizer writes the "what" line of an article in a language.
type Summarizer interface {
	Summarize(ctx context.Context, title, text, language string) (string, error)
	Model() string
}

// Translator puts a summary into another language.
type Translator interface {
	Translate(ctx context.Context, text, language string) (string, error)
	Model() string
}

// VoyageEmbedder embeds through the gateway with the embedding task's model.
type VoyageEmbedder struct {
	Gateway *Gateway
	Client  *Voyage
	Route   Route
}

func (e *VoyageEmbedder) Model() string { return e.Route.Model }

// Dimensions is the configured vector size.
func (e *VoyageEmbedder) Dimensions() int { return e.Route.Int("dimensions", 1024) }

// Embed embeds the start of text: max_chars (24,000 by default) keeps a
// long page within the model's input and the rate limit's tokens.
func (e *VoyageEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	input, _ := Trim(text, e.Route.Int("max_chars", 24000))
	var vector []float32
	err := e.Gateway.Do(ctx, TaskEmbedding, e.Route.Provider, e.Route.Model, func(ctx context.Context) (Usage, error) {
		out, err := e.Client.Embed(ctx, e.Route.Model, []string{input}, e.Dimensions())
		if err != nil {
			return Usage{}, err
		}
		vector = out.Vectors[0]

		return Tokens(out.Tokens, 0), nil
	})

	return vector, err
}

// ClaudeSummarizer writes summaries with the summary task's model.
type ClaudeSummarizer struct {
	Gateway *Gateway
	Client  *Anthropic
	Route   Route
}

func (s *ClaudeSummarizer) Model() string { return s.Route.Model }

// SummaryMaxLength caps a summary, in characters: the prompt asks for
// less (SummaryTarget), and a longer answer is cut after its last whole
// sentence that fits (CapSummary).
const (
	SummaryTarget    = 200
	SummaryMaxLength = 280
)

var summarySystem = fmt.Sprintf(`You write the "what" line of a news reader: what the article reports, in one short sentence, or two short ones only when one can't hold the main fact.
Length: at most %d characters in all. Leave out background, quotes, numbers that don't matter and secondary details.
Rules: write in the requested language. State the facts the article reports; no opinion, no judgement of the article, no marketing words, no exclamation marks, no emoji. Do not start with "The article" or "This article", and don't refer to the article at all ("the article says", "Der Artikel …"). Use your own words: never copy a sentence of the article. Answer with the sentences only.`, SummaryTarget)

func (s *ClaudeSummarizer) Summarize(ctx context.Context, title, text, language string) (string, error) {
	text, trimmed := Trim(text, s.Route.Int("max_chars", 24000))
	if trimmed {
		slog.InfoContext(ctx, "Article text trimmed for the summary.", "chars", len(text))
	}
	prompt := fmt.Sprintf("Language: %s\n\nTitle: %s\n\n%s", LanguageName(language), title, text)

	var summary string
	err := s.Gateway.Do(ctx, TaskSummary, s.Route.Provider, s.Route.Model, func(ctx context.Context) (Usage, error) {
		reply, err := s.Client.Send(ctx, Message{
			Model:     s.Route.Model,
			System:    summarySystem,
			Prompt:    prompt,
			MaxTokens: s.Route.Int("max_tokens", 1500),
			Effort:    s.Route.String("effort", ""),
		})
		summary = reply.Text

		return reply.Usage, err
	})
	if err == nil && summary == "" {
		err = fmt.Errorf("%s returned an empty summary", s.Route.Model)
	}
	if capped := CapSummary(summary, SummaryMaxLength); err == nil && capped != summary {
		slog.InfoContext(ctx, "The summary was longer than allowed and was cut.", "chars", utf8.RuneCountInString(summary))
		summary = capped
	}

	return summary, err
}

// ClaudeTranslator translates summaries with the translation task's model.
type ClaudeTranslator struct {
	Gateway *Gateway
	Client  *Anthropic
	Route   Route
}

func (t *ClaudeTranslator) Model() string { return t.Route.Model }

const translationSystem = `You translate the "what" line of a news reader, one or two short sentences, into the requested language.
Rules: keep the meaning and the facts exactly; add nothing, leave nothing out; keep names as they are. Answer with the translation only.`

func (t *ClaudeTranslator) Translate(ctx context.Context, text, language string) (string, error) {
	prompt := fmt.Sprintf("Language: %s\n\n%s", LanguageName(language), text)

	var translation string
	err := t.Gateway.Do(ctx, TaskTranslation, t.Route.Provider, t.Route.Model, func(ctx context.Context) (Usage, error) {
		reply, err := t.Client.Send(ctx, Message{
			Model:     t.Route.Model,
			System:    translationSystem,
			Prompt:    prompt,
			MaxTokens: t.Route.Int("max_tokens", 1000),
			Effort:    t.Route.String("effort", ""),
		})
		translation = strings.TrimSpace(reply.Text)

		return reply.Usage, err
	})
	if err == nil && translation == "" {
		err = fmt.Errorf("%s returned an empty translation", t.Route.Model)
	}

	return CapSummary(translation, SummaryMaxLength), err
}

// CapSummary cuts a summary longer than limit characters after its last
// sentence that ends within the limit. When the first sentence is already
// too long, it is cut at a word and ends with "…".
func CapSummary(text string, limit int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	end := 0
	for i := 0; i < limit; i++ {
		if !strings.ContainsRune(".!?…", runes[i]) {
			continue
		}
		j := i + 1
		for j < len(runes) && j < limit && strings.ContainsRune(`"'”“„»«’)`, runes[j]) {
			j++
		}
		if j == len(runes) || unicode.IsSpace(runes[j]) {
			end = j
		}
	}
	// A stop within the first few words is an abbreviation or a number
	// ("Nr. 5", "z. B."), not the end of a sentence worth keeping alone.
	if end >= limit/4 {
		return string(runes[:end])
	}
	cut := runes[:limit-1]
	if i := strings.LastIndexFunc(string(cut), unicode.IsSpace); i > 0 {
		cut = []rune(strings.TrimRightFunc(string(cut)[:i], func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }))
	}

	return string(cut) + "…"
}

// Trim cuts text to at most limit bytes at a word boundary and says whether
// it did.
func Trim(text string, limit int) (string, bool) {
	if limit <= 0 || len(text) <= limit {
		return text, false
	}
	cut := text[:limit]
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	if i := strings.LastIndexAny(cut, " \n"); i > limit/2 {
		cut = cut[:i]
	}

	return cut, true
}

// LanguageName names an ISO 639-1 code in English for prompts; unknown codes
// pass through.
func LanguageName(code string) string {
	names := map[string]string{"de": "German", "en": "English", "fr": "French", "es": "Spanish", "it": "Italian", "nl": "Dutch"}
	if name, ok := names[code]; ok {
		return name
	}
	if code == "" {
		return "the article's language"
	}

	return code
}
