package rank

import (
	"strings"

	"app/internal/rules"
	"app/internal/text"
)

// Why says in one or two sentences what decided a story's place: its
// strongest positive feature, then what pulled it down. The person's rules
// come first on either side. It never guesses: a story with nothing to show
// for it says it is simply from the source.
func Why(s Story, w Weights) string {
	return WhyIn(s, w, "en")
}

// WhyIn is Why in the language lang, the source language for one without
// a message file.
func WhyIn(s Story, w Weights, lang string) string {
	t := text.In(lang)
	rule := func(id, name string) string { return t.T(id, map[string]any{"Rule": t.Quote(name)}) }
	source := func(id string) string { return t.T(id, map[string]any{"Source": s.Source}) }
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
		reasons = append(reasons, reason{w.Taste * f.Taste, t.T("why.taste", nil)})
	}
	// "Often" needs real reading, not one like that lifted the affinity.
	if f.Affinity >= 0.3 && s.Opens >= OftenRead {
		reasons = append(reasons, reason{w.Affinity * f.Affinity, source("why.often")})
	}
	switch {
	case always != "":
		parts = append(parts, rule("why.always", always))
	case raised != "":
		parts = append(parts, rule("why.raised", raised))
	case len(reasons) > 0:
		top := reasons[0]
		for _, r := range reasons[1:] {
			if r.weight > top.weight {
				top = r
			}
		}
		parts = append(parts, top.text)
	case f.Freshness >= 0.5:
		parts = append(parts, source("why.new"))
	default:
		parts = append(parts, source("why.from"))
	}

	switch {
	case lowered != "":
		parts = append(parts, rule("why.lowered", lowered))
	case f.HypeLowered:
		parts = append(parts, t.T("why.hype", nil))
	case f.Taste <= -0.3:
		parts = append(parts, t.T("why.unlike", nil))
	case f.Affinity <= -0.3:
		parts = append(parts, t.T("why.disliked", nil))
	}

	return strings.Join(parts, " ")
}

// OftenRead is how many of a source's stories someone must have opened to
// read it "often".
const OftenRead = 3

func topicText(t text.Lang, topics []string) string {
	quoted := make([]string, len(topics))
	for i, topic := range topics {
		quoted[i] = t.Quote(topic)
	}

	return t.N("why.topics", len(topics), map[string]any{"Topics": t.List(quoted)})
}
