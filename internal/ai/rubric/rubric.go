// Package rubric holds the signal questions every article is asked (ADR 0004)
// and maps a decider's answers to the stored 1–100 values.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package rubric

import (
	"math"
	"slices"

	"app/internal/ai/decide"
)

// Version names this rubric. Scores, eval entries and runs carry it; a
// change to the questions, levels or mapping needs a new version.
const Version = "v1"

// Label is a yes/no topic or kind every article is asked about.
type Label struct {
	Key         string
	Description string
}

// Types are the article types, in the order they are offered.
var Types = []decide.Option{
	{Key: "report", Description: "A news report: it tells what happened, in a neutral voice."},
	{Key: "opinion", Description: "An opinion piece, comment, column or essay that argues a view."},
	{Key: "announcement", Description: "An organisation announces its own news: a product, a result, a hire, an event."},
	{Key: "press_release", Description: "A press release, or a text that reproduces one."},
	{Key: "listicle", Description: "A list article (\"10 things …\")."},
	{Key: "sponsored", Description: "Advertising or sponsored content."},
	{Key: "review", Description: "A review or test of a product, book, film, place or service."},
	{Key: "interview", Description: "An interview: questions and answers."},
	{Key: "other", Description: "Something else: a guide, a recipe, a newsletter, a live blog."},
}

// The questions' IDs.
const (
	FactsDensity  = "facts_density"
	FactsSourcing = "facts_sourcing"
	Hype          = "hype"
	AILikelihood  = "ai_likelihood"
	AIDisclosed   = "ai_disclosed"
	Type          = "type"
	labelPrefix   = "label_"
)

// ScoreFields are the 1–100 scores, in display order.
var ScoreFields = []string{FactsDensity, FactsSourcing, Hype, AILikelihood}

// Questions returns the rubric's questions with one yes/no question per
// label.
func Questions(labels []Label) []decide.Question {
	questions := []decide.Question{
		{
			ID:           FactsDensity,
			Kind:         decide.Score,
			Instructions: "How many concrete, checkable facts does the article give: numbers, dates, names of people and organisations, places, direct quotes?",
			Levels: []string{
				"almost no concrete facts",
				"a few concrete facts",
				"a moderate number of concrete facts",
				"many concrete facts",
				"dense with numbers, dates, names, places and quotes",
			},
		},
		{
			ID:           FactsSourcing,
			Kind:         decide.Score,
			Instructions: "How well does the article say where its claims come from: links, named sources, attributions, primary documents or data?",
			Levels: []string{
				"no sources or attributions",
				"only vague attributions (\"experts say\")",
				"some claims attributed to named sources",
				"most claims attributed to named sources",
				"claims backed by primary sources, documents, data or links",
			},
		},
		{
			ID:           Hype,
			Kind:         decide.Score,
			Instructions: "How much marketing hype does the article use in its own voice: superlatives, sales language, calls to action, only upsides? An article that reports critically about hype, or quotes it, is not hype.",
			Levels: []string{
				"sober, neutral voice",
				"slightly promotional",
				"noticeably promotional",
				"strongly promotional",
				"a sales pitch",
			},
		},
		{
			ID:           AILikelihood,
			Kind:         decide.YesNo,
			Instructions: "Was this text written by an AI language model rather than a person?",
		},
		{
			ID:           AIDisclosed,
			Kind:         decide.YesNo,
			Instructions: "Does the article itself say that AI was used to write or produce it?",
		},
		{
			ID:           Type,
			Kind:         decide.Choice,
			Instructions: "What type of article is this?",
			Options:      Types,
		},
	}
	for _, label := range labels {
		questions = append(questions, decide.Question{
			ID:           labelPrefix + label.Key,
			Kind:         decide.YesNo,
			Instructions: label.Description,
		})
	}

	return questions
}

// Signals are an article's rubric values: scores and probabilities on the
// 1–100 scale, the type, and the labels that apply. Eval entries store the
// expected Signals, eval results the predicted ones.
type Signals struct {
	FactsDensity  *int     `json:"facts_density"`
	FactsSourcing *int     `json:"facts_sourcing"`
	Hype          *int     `json:"hype"`
	AILikelihood  *int     `json:"ai_likelihood"`
	AIDisclosed   *bool    `json:"ai_disclosed"`
	Type          string   `json:"type"`
	Labels        []string `json:"labels"`
}

// Score returns the named 1–100 score.
func (s Signals) Score(field string) *int {
	switch field {
	case FactsDensity:
		return s.FactsDensity
	case FactsSourcing:
		return s.FactsSourcing
	case Hype:
		return s.Hype
	case AILikelihood:
		return s.AILikelihood
	}

	return nil
}

// Scored is the Signals of one decision with how sure the decider was.
type Scored struct {
	Signals
	// Confidences are per question ID, 0 to 1.
	Confidences map[string]float64
	// MinConfidence is the lowest confidence among the non-label questions.
	MinConfidence float64
	// Route is review when the decider routed any non-label answer there.
	Route string
}

// Map turns a decision on Questions(labels) into Signals. It is the one
// place where answers become 1–100 values.
func Map(d decide.Decision, labels []Label) Scored {
	out := Scored{Confidences: map[string]float64{}, MinConfidence: 1, Route: decide.RouteAuto}
	for id, a := range d.Answers {
		out.Confidences[id] = a.Confidence
		if !isLabel(id) {
			out.MinConfidence = math.Min(out.MinConfidence, a.Confidence)
			if a.Route == decide.RouteReview {
				out.Route = decide.RouteReview
			}
		}
	}

	score := func(id string) *int {
		a, ok := d.Answers[id]
		if !ok {
			return nil
		}
		v := LevelToScale(a.Level, a.Levels)
		return &v
	}
	probability := func(id string) *int {
		a, ok := d.Answers[id]
		if !ok {
			return nil
		}
		v := ProbabilityToScale(a.Probability)
		return &v
	}

	out.FactsDensity = score(FactsDensity)
	out.FactsSourcing = score(FactsSourcing)
	out.Hype = score(Hype)
	out.AILikelihood = probability(AILikelihood)
	if a, ok := d.Answers[AIDisclosed]; ok {
		disclosed := a.Probability >= 0.5
		out.AIDisclosed = &disclosed
	}
	out.Type = d.Answers[Type].Choice
	out.Labels = []string{}
	for _, label := range labels {
		if a, ok := d.Answers[labelPrefix+label.Key]; ok && a.Probability >= 0.5 {
			out.Labels = append(out.Labels, label.Key)
		}
	}
	slices.Sort(out.Labels)

	return out
}

// LevelToScale maps a level from 0 to levels-1 (an expected level may lie
// between two) linearly onto 1–100.
func LevelToScale(level float64, levels int) int {
	if levels < 2 {
		return 1
	}
	share := math.Max(0, math.Min(1, level/float64(levels-1)))

	return 1 + int(math.Round(99*share))
}

// ProbabilityToScale maps a probability onto 1–100.
func ProbabilityToScale(p float64) int {
	return 1 + int(math.Round(99*math.Max(0, math.Min(1, p))))
}

// ScaleToLevel is the nearest level of a 1–100 value, for the edit form.
func ScaleToLevel(value, levels int) int {
	if levels < 2 {
		return 0
	}

	return int(math.Round(float64(value-1) / 99 * float64(levels-1)))
}

func isLabel(id string) bool {
	return len(id) > len(labelPrefix) && id[:len(labelPrefix)] == labelPrefix
}
