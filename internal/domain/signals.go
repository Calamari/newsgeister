package domain

// AIConfidenceMin is the confidence below which an AI value is shown as
// "AI ?" and doesn't hide or rank a story. Only an LLM scorer's AI value can
// reach it; other scorers' values count as unsure.
const AIConfidenceMin = 0.5

// LabelConfidenceMin is the confidence a scorer other than an LLM needs
// for a label or type to be shown on a story (phase 3 review, D6): the
// small classifiers are often confidently wrong.
const LabelConfidenceMin = 0.8

// Signals are a story's Facts, Hype and AI values, 1–100. A nil value has
// not been scored (yet); the scorer may leave out single values.
type Signals struct {
	Facts *int `json:"facts"`
	Hype  *int `json:"hype"`
	AI    *int `json:"ai"`
	// AIUnsure is set when the AI value can't be acted on: the scorer gave
	// it with too little confidence, or isn't an LLM.
	AIUnsure bool `json:"aiUnsure"`
}

// NewSignals builds the signals from stored values; aiConfidence is how far
// the AI value may be trusted, nil when the scorer reported nothing.
func NewSignals(facts, hype, ai *int, aiConfidence *float64) Signals {
	return Signals{
		Facts:    facts,
		Hype:     hype,
		AI:       ai,
		AIUnsure: ai != nil && aiConfidence != nil && *aiConfidence < AIConfidenceMin,
	}
}

// Scored reports whether any value is known.
func (s Signals) Scored() bool {
	return s.Facts != nil || s.Hype != nil || s.AI != nil
}
