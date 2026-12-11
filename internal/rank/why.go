package rank

import (
	"fmt"
	"strings"

	"app/internal/rules"
)

// whyTexts are Why's sentences in one language.
type whyTexts struct {
	Taste, Often, Always, Raised, New, From, Lowered, Hype, Unlike, Disliked string
	Topic, Topics                                                            string
	Open, Close                                                              string
}

// whyLanguages are the languages Why speaks: the stream's English, and the
// summary languages for the morning digest.
var whyLanguages = map[string]whyTexts{
	"en": {
		Taste: "Close to stories you liked.", Often: "You often read %s.",
		Always: "Your rule %s always shows these.", Raised: "Your rule %s ranked this higher.",
		New: "New from %s.", From: "From your source %s.",
		Lowered: "Your rule %s ranked this lower.", Hype: "High hype, so ranked low.",
		Unlike:   "Unlike stories you liked, so ranked low.",
		Disliked: "You disliked stories from this source, so ranked low.",
		Topic:    "Your topic %s.", Topics: "Your topics %s and %s.",
		Open: "“", Close: "”",
	},
	"de": {
		Taste: "Ähnlich wie Artikel, die dir gefallen haben.", Often: "Du liest oft %s.",
		Always: "Deine Regel %s zeigt diese immer.", Raised: "Deine Regel %s hat das höher eingestuft.",
		New: "Neu von %s.", From: "Von deiner Quelle %s.",
		Lowered: "Deine Regel %s hat das niedriger eingestuft.", Hype: "Viel Hype, daher weiter unten.",
		Unlike:   "Anders als Artikel, die dir gefallen haben, daher weiter unten.",
		Disliked: "Dir haben Artikel dieser Quelle nicht gefallen, daher weiter unten.",
		Topic:    "Dein Thema %s.", Topics: "Deine Themen %s und %s.",
		Open: "„", Close: "“",
	},
}

// Why says in one or two sentences what decided a story's place: its
// strongest positive feature, then what pulled it down. The person's rules
// come first on either side. It never guesses: a story with nothing to show
// for it says it is simply from the source.
func Why(s Story, w Weights) string {
	return WhyIn(s, w, "en")
}

// WhyIn is Why in the language lang (a summary language), English for any
// other.
func WhyIn(s Story, w Weights, lang string) string {
	t, ok := whyLanguages[lang]
	if !ok {
		t = whyLanguages["en"]
	}
	ruleName := func(name string) string { return t.Open + name + t.Close }
	f := s.Features
	var parts []string
	var always, raised, lowered string
	for _, e := range s.Rules {
		switch e.Action {
		case rules.AlwaysShow:
			always = e.Name
		case rules.Boost:
			raised = e.Name
		case rules.Downrank:
			lowered = e.Name
		}
	}

	type reason struct {
		weight float64
		text   string
	}
	reasons := []reason{}
	if len(f.Topics) > 0 {
		reasons = append(reasons, reason{w.Topic, topicText(t, f.Topics)})
	}
	if f.Taste >= w.StrongSimilarity {
		reasons = append(reasons, reason{w.Taste * f.Taste, t.Taste})
	}
	// "Often" needs real reading, not one like that lifted the affinity.
	if f.Affinity >= 0.3 && s.Opens >= OftenRead {
		reasons = append(reasons, reason{w.Affinity * f.Affinity, fmt.Sprintf(t.Often, s.Source)})
	}
	switch {
	case always != "":
		parts = append(parts, fmt.Sprintf(t.Always, ruleName(always)))
	case raised != "":
		parts = append(parts, fmt.Sprintf(t.Raised, ruleName(raised)))
	case len(reasons) > 0:
		top := reasons[0]
		for _, r := range reasons[1:] {
			if r.weight > top.weight {
				top = r
			}
		}
		parts = append(parts, top.text)
	case f.Freshness >= 0.5:
		parts = append(parts, fmt.Sprintf(t.New, s.Source))
	default:
		parts = append(parts, fmt.Sprintf(t.From, s.Source))
	}

	switch {
	case lowered != "":
		parts = append(parts, fmt.Sprintf(t.Lowered, ruleName(lowered)))
	case f.HypeLowered:
		parts = append(parts, t.Hype)
	case f.Taste <= -0.3:
		parts = append(parts, t.Unlike)
	case f.Affinity <= -0.3:
		parts = append(parts, t.Disliked)
	}

	return strings.Join(parts, " ")
}

// OftenRead is how many of a source's stories someone must have opened to
// read it "often".
const OftenRead = 3

func topicText(t whyTexts, topics []string) string {
	quoted := make([]string, len(topics))
	for i, topic := range topics {
		quoted[i] = fmt.Sprintf("%q", topic)
	}
	if len(quoted) == 1 {
		return fmt.Sprintf(t.Topic, quoted[0])
	}

	return fmt.Sprintf(t.Topics, strings.Join(quoted[:len(quoted)-1], ", "), quoted[len(quoted)-1])
}
