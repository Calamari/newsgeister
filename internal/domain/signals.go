package domain

// AIConfidenceMin is the confidence below which an AI value is shown as
// "AI ?" and doesn't hide or rank a story.
const AIConfidenceMin = 0.5

// Signals are a story's Facts, Hype and AI values, 1–100. A nil value has
// not been scored (yet); the scorer may leave out single values.
type Signals struct {
	Facts *int `json:"facts"`
	Hype  *int `json:"hype"`
	AI    *int `json:"ai"`
	// AIUnsure is set when the scorer gave an AI value with too little
	// confidence to act on.
	AIUnsure bool `json:"aiUnsure"`
}

// NewSignals builds the signals from stored values; aiConfidence is the
// scorer's confidence in the AI value, nil when it reported none.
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
