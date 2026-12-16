package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// LabelText is a label's title and description in one language.
type LabelText struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// LabelTranslator writes a label's English title and description in other
// languages, for the people reading them; the labeller keeps reading the
// English description.
type LabelTranslator interface {
	TranslateLabel(ctx context.Context, source LabelText, languages []string) (map[string]LabelText, error)
	Model() string
}

// ClaudeLabelTranslator translates labels with the label_translation
// task's model.
type ClaudeLabelTranslator struct {
	Gateway *Gateway
	Client  *Anthropic
	Route   Route
}

const labelTranslationSystem = `You translate the labels of a news reader. A label is a category of articles, such as "Funding announcement", with a one-sentence definition. People see the title in lists and rule explanations ("Turn down stories labelled …") and the definition as its explanation.
Rules: translate into each requested language. The title stays short (one to three words), a noun phrase in sentence case, as people of that language would name the category. The definition keeps the meaning exactly and starts the way the English one does ("The article …" becomes "Der Artikel …" in German). Use plain, everyday words; in German, "Artikel" for article and "KI" for AI.
Answer with JSON: "translations" has one entry per requested language, with its ISO 639-1 code as "language".`

var labelTranslationSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"translations": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"language":    map[string]any{"type": "string"},
					"title":       map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
				},
				"required":             []string{"language", "title", "description"},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"translations"},
	"additionalProperties": false,
}

func (t *ClaudeLabelTranslator) Model() string { return t.Route.Model }

func (t *ClaudeLabelTranslator) TranslateLabel(ctx context.Context, source LabelText, languages []string) (map[string]LabelText, error) {
	names := make([]string, len(languages))
	for i, code := range languages {
		names[i] = fmt.Sprintf("%s (%s)", code, LanguageName(code))
	}
	prompt := fmt.Sprintf("Languages: %s\n\nTitle: %s\nDefinition: %s", strings.Join(names, ", "), source.Title, source.Description)

	var answer struct {
		Translations []struct {
			Language string `json:"language"`
			LabelText
		} `json:"translations"`
	}
	err := t.Gateway.Do(ctx, TaskLabelTranslation, t.Route.Provider, t.Route.Model, func(ctx context.Context) (Usage, error) {
		reply, err := t.Client.Send(ctx, Message{
			Model:     t.Route.Model,
			System:    labelTranslationSystem,
			Prompt:    prompt,
			MaxTokens: t.Route.Int("max_tokens", 2000),
			Effort:    t.Route.String("effort", ""),
			Schema:    labelTranslationSchema,
		})
		if err != nil {
			return reply.Usage, err
		}
		if err := json.Unmarshal([]byte(reply.Text), &answer); err != nil {
			return reply.Usage, fmt.Errorf("%s answered without translations: %w", t.Route.Model, err)
		}

		return reply.Usage, nil
	})
	if err != nil {
		return nil, err
	}
	out := map[string]LabelText{}
	for _, a := range answer.Translations {
		if text, ok := cleanLabelText(a.LabelText); ok {
			out[strings.ToLower(strings.TrimSpace(a.Language))] = text
		}
	}

	return keepLanguages(out, languages), nil
}

// The longest title and description a translation may have; a model that
// writes more has misunderstood the task.
const (
	maxLabelTitle       = 60
	maxLabelDescription = 400
)

func cleanLabelText(t LabelText) (LabelText, bool) {
	t.Title, t.Description = strings.TrimSpace(t.Title), strings.TrimSpace(t.Description)
	ok := t.Title != "" && t.Description != "" &&
		utf8.RuneCountInString(t.Title) <= maxLabelTitle && utf8.RuneCountInString(t.Description) <= maxLabelDescription

	return t, ok
}

// keepLanguages drops the answers for languages nobody asked for.
func keepLanguages(texts map[string]LabelText, languages []string) map[string]LabelText {
	out := map[string]LabelText{}
	for _, code := range languages {
		if t, ok := texts[code]; ok {
			out[code] = t
		}
	}

	return out
}

// FakeLabelTranslator marks the English texts with the language. For
// tests only.
type FakeLabelTranslator struct{}

func (FakeLabelTranslator) Model() string { return "fake" }

func (FakeLabelTranslator) TranslateLabel(_ context.Context, source LabelText, languages []string) (map[string]LabelText, error) {
	out := map[string]LabelText{}
	for _, code := range languages {
		out[code] = LabelText{Title: "[" + code + "] " + source.Title, Description: "[" + code + "] " + source.Description}
	}

	return out, nil
}
