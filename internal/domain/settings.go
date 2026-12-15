package domain

// Settings are a person's stream settings, stored on users.settings. A zero
// field means the default, so settings saved before a field existed keep
// working; Resolved fills the defaults in.
type Settings struct {
	// FactsMin hides stories with facts below it; HypeMax ranks stories with
	// hype above it lower; AIMax hides stories with AI above it. 1–100.
	FactsMin int `json:"facts_min,omitzero"`
	HypeMax  int `json:"hype_max,omitzero"`
	AIMax    int `json:"ai_max,omitzero"`
	// HideWhyOnSmallTiles leaves the "Why?" line off the tiles that have no
	// room for it by default; the setting reads "Show Why? on every tile".
	HideWhyOnSmallTiles bool `json:"hide_why_on_small_tiles,omitzero"`
	// SummaryLanguage is the language of the person's emails (Settings →
	// Profile → Email language). It is named after its first use: the
	// "what" lines are now always in the article's language.
	SummaryLanguage string `json:"summary_language,omitzero"`
	// SummaryLength is SummaryWhatOnly; SummaryWhatAndWhy comes once there
	// are "why" summaries (phase 3 review, D7).
	SummaryLength string `json:"summary_length,omitzero"`
	// RecommendPrivate makes "Only these people" the default of the
	// recommend dialog on the paid plan; on the free plan recommendations
	// are always public.
	RecommendPrivate bool `json:"recommend_private,omitzero"`
	// Presentation is the stream style the person chose. It is kept when
	// their plan no longer includes it (the stream then uses Mosaic), so it
	// comes back after an upgrade.
	Presentation Presentation `json:"presentation,omitzero"`
}

const (
	SummaryWhatOnly   = "what"
	SummaryWhatAndWhy = "what_and_why"
)

// SummaryLanguages are the languages a person's emails can be in, in the
// order Settings offers them.
var SummaryLanguages = []Language{{Code: "en", Name: "English"}, {Code: "de", Name: "Deutsch"}}

// Language is a language code and its name in that language.
type Language struct {
	Code string `json:"value"`
	Name string `json:"label"`
}

// DefaultSettings are the settings of a new account.
func DefaultSettings() Settings {
	return Settings{
		FactsMin:        30,
		HypeMax:         70,
		AIMax:           85,
		SummaryLanguage: "en",
		SummaryLength:   SummaryWhatOnly,
	}
}

// Resolved returns the settings with defaults in place of zero fields.
func (s Settings) Resolved() Settings {
	d := DefaultSettings()
	if s.FactsMin == 0 {
		s.FactsMin = d.FactsMin
	}
	if s.HypeMax == 0 {
		s.HypeMax = d.HypeMax
	}
	if s.AIMax == 0 {
		s.AIMax = d.AIMax
	}
	if !IsSummaryLanguage(s.SummaryLanguage) {
		s.SummaryLanguage = d.SummaryLanguage
	}
	s.SummaryLength = SummaryWhatOnly
	s.Presentation, _ = ParsePresentation(string(s.Presentation))

	return s
}

// IsSummaryLanguage reports whether code is one of SummaryLanguages.
func IsSummaryLanguage(code string) bool {
	for _, l := range SummaryLanguages {
		if l.Code == code {
			return true
		}
	}

	return false
}
