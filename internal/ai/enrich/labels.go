package enrich

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"app/internal/ai"
	"app/internal/ai/decide"
	"app/internal/ai/rubric"
)

// Labels is one labeller's answer for an item: the labels that apply among
// the ones it was asked (Checked). A labeller that gave no usable answer
// (a refusal) leaves Error set and nothing checked.
type Labels struct {
	Labeller      string
	Model         string
	Labels        []string
	Checked       []string
	Probabilities map[string]float64
	Error         string
	// Trusted is set for a language model labeller: only its labels are
	// shown on tiles and matched by rules.
	Trusted bool
}

// LabelStore is the database side of labelling.
type LabelStore interface {
	Article(ctx context.Context, id int64) (Article, error)
	// ActiveLabels are the labels in use, for every article.
	ActiveLabels(ctx context.Context) ([]rubric.Label, error)
	// CheckedLabels are the labels the labeller has answered for the item;
	// for a trusted labeller, those any trusted labeller (the scorer
	// included) has answered.
	CheckedLabels(ctx context.Context, id int64, labeller string) ([]string, error)
	// SaveLabels adds the labeller's answer to what it answered before.
	SaveLabels(ctx context.Context, id int64, labels Labels) error
}

// Trusted reports whether a labeller's labels may be shown and matched:
// only language model labellers (named llm-*) are.
func Trusted(labeller string) bool {
	return strings.HasPrefix(labeller, "llm-")
}

// LabelQuestions asks one yes/no question per label.
func LabelQuestions(labels []rubric.Label) []decide.Question {
	questions := make([]decide.Question, len(labels))
	for i, l := range labels {
		questions[i] = decide.Question{ID: "label_" + l.Key, Kind: decide.YesNo, Instructions: l.Description}
	}

	return questions
}

// Label asks the labeller, in one call, about the active labels it hasn't
// answered for the item yet. A refusal is recorded and isn't an error; a
// disabled labeller is ai.ErrDisabled.
func Label(ctx context.Context, st LabelStore, labeller decide.Decider, id int64) error {
	article, err := st.Article(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil || article.Reserved {
		return err
	}

	return label(ai.WithItem(ctx, id), st, labeller, article)
}

func label(ctx context.Context, st LabelStore, labeller decide.Decider, article Article) error {
	active, err := st.ActiveLabels(ctx)
	if err != nil {
		return err
	}
	checked, err := st.CheckedLabels(ctx, article.ID, labeller.Name())
	if err != nil {
		return err
	}
	ask := slices.DeleteFunc(active, func(l rubric.Label) bool { return slices.Contains(checked, l.Key) })
	if len(ask) == 0 {
		return nil
	}

	started := time.Now()
	decision, err := labeller.Decide(ctx, State(article.Title, article.Text), LabelQuestions(ask))
	answer := Labels{Labeller: labeller.Name(), Trusted: Trusted(labeller.Name()), Labels: []string{}, Checked: []string{}}
	if errors.Is(err, decide.ErrUnusable) {
		slog.WarnContext(ctx, "No usable labels; the item keeps the labels it has.", "item", article.ID, "labeller", labeller.Name(), "error", err)
		answer.Error = err.Error()

		return st.SaveLabels(ctx, article.ID, answer)
	}
	if err != nil {
		return fmt.Errorf("labels %s: %w", labeller.Name(), err)
	}

	answer.Model = decision.Model
	answer.Probabilities = map[string]float64{}
	for _, l := range ask {
		a, ok := decision.Answers["label_"+l.Key]
		if !ok {
			continue
		}
		answer.Checked = append(answer.Checked, l.Key)
		answer.Probabilities[l.Key] = a.Probability
		if a.Probability >= 0.5 {
			answer.Labels = append(answer.Labels, l.Key)
		}
	}
	slog.DebugContext(ctx, "Labelled.", "item", article.ID, "labeller", labeller.Name(), "asked", len(ask), "labels", answer.Labels, "took", time.Since(started))

	return st.SaveLabels(ctx, article.ID, answer)
}
