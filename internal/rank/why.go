package rank

import (
	"fmt"
	"strings"

	"app/internal/rules"
)

// Why says in one or two sentences what decided a story's place: its
// strongest positive feature, then what pulled it down. The person's rules
// come first on either side. It never guesses: a story with nothing to show
// for it says it is simply from the source.
func Why(s Story, w Weights) string {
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
		reasons = append(reasons, reason{w.Topic, topicText(f.Topics)})
	}
	if f.Taste >= w.StrongSimilarity {
		reasons = append(reasons, reason{w.Taste * f.Taste, "Close to stories you liked."})
	}
	// "Often" needs real reading, not one like that lifted the affinity.
	if f.Affinity >= 0.3 && s.Opens >= OftenRead {
		reasons = append(reasons, reason{w.Affinity * f.Affinity, fmt.Sprintf("You often read %s.", s.Source)})
	}
	switch {
	case always != "":
		parts = append(parts, fmt.Sprintf("Your rule %s always shows these.", ruleName(always)))
	case raised != "":
		parts = append(parts, fmt.Sprintf("Your rule %s ranked this higher.", ruleName(raised)))
	case len(reasons) > 0:
		top := reasons[0]
		for _, r := range reasons[1:] {
			if r.weight > top.weight {
				top = r
			}
		}
		parts = append(parts, top.text)
	case f.Freshness >= 0.5:
		parts = append(parts, fmt.Sprintf("New from %s.", s.Source))
	default:
		parts = append(parts, fmt.Sprintf("From your source %s.", s.Source))
	}

	switch {
	case lowered != "":
		parts = append(parts, fmt.Sprintf("Your rule %s ranked this lower.", ruleName(lowered)))
	case f.HypeLowered:
		parts = append(parts, "High hype, so ranked low.")
	case f.Taste <= -0.3:
		parts = append(parts, "Unlike stories you liked, so ranked low.")
	case f.Affinity <= -0.3:
		parts = append(parts, "You disliked stories from this source, so ranked low.")
	}

	return strings.Join(parts, " ")
}

// OftenRead is how many of a source's stories someone must have opened to
// read it "often".
const OftenRead = 3

func ruleName(name string) string {
	return "“" + name + "”"
}

func topicText(topics []string) string {
	quoted := make([]string, len(topics))
	for i, t := range topics {
		quoted[i] = fmt.Sprintf("%q", t)
	}
	if len(quoted) == 1 {
		return fmt.Sprintf("Your topic %s.", quoted[0])
	}

	return fmt.Sprintf("Your topics %s and %s.", strings.Join(quoted[:len(quoted)-1], ", "), quoted[len(quoted)-1])
}
