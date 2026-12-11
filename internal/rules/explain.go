package rules

import (
	"fmt"
	"strings"
)

// AINote follows the explanation of every rule that compares the AI
// signal: such a rule only acts on values the hard filter trusts too.
const AINote = "AI counts only where a language model gave it with enough confidence."

// Explain says in plain words what a rule does, such as "Hide stories with
// AI above 80 and facts below 40, from any source." It is generated from the
// rule alone, never by a model, and shows on proposals, in Your rules and
// in "Why?". sources names the person's sources by id.
func Explain(r Rule, sources map[int64]string) string {
	var b strings.Builder
	b.WriteString(sentenceCase(factorWord(r.Action) + actionWord(r.Action.Type)))
	b.WriteString(" ")
	b.WriteString(storiesPhrase(r.When, sources))
	b.WriteString(", from ")
	b.WriteString(scopePhrase(r.Scope, sources))
	b.WriteString(".")
	if signals := negatedSignals(r.When); len(signals) > 0 {
		fmt.Fprintf(&b, " Stories without a %s value don't match.", strings.Join(signals, " or "))
	}
	if r.UsesAI() {
		b.WriteString(" ")
		b.WriteString(AINote)
	}

	return b.String()
}

// negatedSignals are the signals a rule compares under "not". A missing
// value never matches, also there, which "not" alone would hide.
func negatedSignals(c Condition) []string {
	var names []string
	seen := map[string]bool{}
	var visit func(c Condition, negated bool)
	visit = func(c Condition, negated bool) {
		if c.Signal != "" && negated && !seen[c.Signal] {
			seen[c.Signal] = true
			names = append(names, signalName(c.Signal))
		}
		for _, k := range c.All {
			visit(k, negated)
		}
		for _, k := range c.Any {
			visit(k, negated)
		}
		if c.Not != nil {
			visit(*c.Not, !negated)
		}
	}
	visit(c, false)

	return names
}

func actionWord(action string) string {
	switch action {
	case Hide:
		return "hide"
	case Downrank:
		return "turn down"
	case Boost:
		return "turn up"
	case AlwaysShow:
		return "always show"
	}

	return action
}

func factorWord(a Action) string {
	switch {
	case a.Type == Downrank && a.Factor <= 0.35, a.Type == Boost && a.Factor >= 2:
		return "strongly "
	case a.Type == Downrank && a.Factor >= 0.75, a.Type == Boost && a.Factor <= 1.3:
		return "slightly "
	}

	return ""
}

func storiesPhrase(c Condition, sources map[int64]string) string {
	if isEmpty(c) {
		return "every story"
	}

	return "stories " + phrase(c, sources)
}

func isEmpty(c Condition) bool {
	return c.All != nil && len(c.All) == 0 || c.All == nil && c.Any == nil && c.Not == nil && c.Signal == "" &&
		c.Label == "" && c.Type == "" && c.Source == 0 && c.Language == "" && c.Topic == ""
}

// phrase describes a condition as what follows "stories": "with AI above
// 80", "labelled Funding announcement".
func phrase(c Condition, sources map[int64]string) string {
	switch {
	case c.All != nil:
		return joinPhrases(c.All, " and ", sources)
	case c.Any != nil:
		if len(c.Any) == 1 {
			return phrase(c.Any[0], sources)
		}
		return "either " + joinPhrases(c.Any, " or ", sources)
	case c.Not != nil:
		return negated(*c.Not, sources)
	case c.Signal != "":
		return "with " + comparison(c)
	case c.Label != "":
		return "labelled " + quoted(LabelName(c.Label))
	case c.Type != "":
		return "of the type " + quoted(LabelName(c.Type))
	case c.Source != 0:
		return "from " + sourceName(c.Source, sources)
	case c.Language != "":
		return "in " + languageName(c.Language)
	case c.Topic != "":
		return "about " + quoted(strings.TrimSpace(c.Topic))
	}

	return "of any kind"
}

// joinPhrases joins conditions, merging neighbouring signal comparisons
// under one "with": "with AI above 80 and facts below 40".
func joinPhrases(cs []Condition, sep string, sources map[int64]string) string {
	parts := make([]string, 0, len(cs))
	for i, c := range cs {
		p := phrase(c, sources)
		if c.Signal != "" && i > 0 && cs[i-1].Signal != "" {
			p = strings.TrimPrefix(p, "with ")
		}
		parts = append(parts, p)
	}

	return strings.Join(parts, sep)
}

func negated(c Condition, sources map[int64]string) string {
	switch {
	case c.Signal != "":
		return "with " + complement(c)
	case c.Label != "", c.Type != "", c.Source != 0, c.Language != "", c.Topic != "":
		return "not " + phrase(c, sources)
	}

	return "except those " + phrase(c, sources)
}

func comparison(c Condition) string {
	name := signalName(c.Signal)
	lo, hi := bounds(c)
	switch {
	case lo > SignalMin && hi < SignalMax:
		return fmt.Sprintf("%s from %d to %d", name, lo, hi)
	case c.Gt != nil:
		return fmt.Sprintf("%s above %d", name, *c.Gt)
	case c.Gte != nil:
		return fmt.Sprintf("%s of %d or more", name, *c.Gte)
	case c.Lt != nil:
		return fmt.Sprintf("%s below %d", name, *c.Lt)
	case c.Lte != nil:
		return fmt.Sprintf("%s of %d or less", name, *c.Lte)
	}

	return name
}

// complement says which values "not" a comparison leaves: "not facts of
// 30 or less" is "facts above 30".
func complement(c Condition) string {
	name := signalName(c.Signal)
	lo, hi := bounds(c)
	switch {
	case lo <= SignalMin && hi >= SignalMax:
		return "no " + name + " value"
	case lo <= SignalMin:
		return fmt.Sprintf("%s above %d", name, hi)
	case hi >= SignalMax:
		return fmt.Sprintf("%s below %d", name, lo)
	}

	return fmt.Sprintf("%s below %d or above %d", name, lo, hi)
}

func scopePhrase(s Scope, sources map[int64]string) string {
	if s.Any() {
		return "any source"
	}
	names := make([]string, len(s.Sources))
	for i, id := range s.Sources {
		names[i] = sourceName(id, sources)
	}
	if len(names) == 1 {
		return names[0]
	}

	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func sourceName(id int64, sources map[int64]string) string {
	if name, ok := sources[id]; ok && name != "" {
		return name
	}

	return "a source you no longer follow"
}

func signalName(signal string) string {
	switch signal {
	case Facts:
		return "facts"
	case Hype:
		return "hype"
	case AI:
		return "AI"
	}

	return signal
}

// LabelName shows a label or type key as words: "funding_announcement"
// is "Funding announcement".
func LabelName(key string) string {
	return sentenceCase(strings.ReplaceAll(key, "_", " "))
}

func quoted(s string) string {
	return "“" + s + "”"
}

var languages = map[string]string{
	"de": "German", "en": "English", "fr": "French", "es": "Spanish", "it": "Italian", "nl": "Dutch",
	"pt": "Portuguese", "pl": "Polish", "sv": "Swedish", "da": "Danish", "fi": "Finnish", "no": "Norwegian",
	"cs": "Czech", "hu": "Hungarian", "ro": "Romanian", "el": "Greek",
}

func languageName(code string) string {
	if name, ok := languages[code]; ok {
		return name
	}

	return code
}

func sentenceCase(s string) string {
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}
