package rules

import (
	"strings"
	"unicode/utf8"

	"app/internal/domain"
	"app/internal/text"
)

// Explain is ExplainIn in English, for the agent's language model.
func Explain(r Rule, sources map[int64]string) string {
	return ExplainIn(r, Names{Sources: sources}, text.In(text.Source))
}

// Names are what a rule's ids and keys are called for the reader: Sources
// the person's sources by id, Labels the labels' titles in the reader's
// language by key. A label without a title is named after its key.
type Names struct {
	Sources map[int64]string
	Labels  map[string]string
}

// Label is the label's title, or its key as words.
func (n Names) Label(key string) string {
	if title := n.Labels[key]; title != "" {
		return title
	}

	return LabelName(key)
}

// ExplainIn says in plain words what a rule does, such as "Hide stories
// with AI above 80 and facts below 40, from any source." It is generated
// from the rule alone, never by a model, and shows on proposals, in Your
// rules and in "Why?".
func ExplainIn(r Rule, names Names, t text.Lang) string {
	e := explainer{t: t, sources: names.Sources, labels: names}
	action := e.action(r.Action)
	sentence := t.T("rule.sentence", map[string]any{
		"Action":  action,
		"Stories": e.stories(r.When),
		"Scope":   e.scope(r.Scope),
	})
	parts := []string{text.SentenceCase(sentence)}
	if signals := e.negatedSignals(r.When); len(signals) > 0 {
		parts = append(parts, t.T("rule.missingValue", map[string]any{"Signals": strings.Join(signals, t.T("rule.or", nil))}))
	}
	if r.UsesAI() {
		parts = append(parts, t.T("rule.aiNote", nil))
	}

	return strings.Join(parts, " ")
}

type explainer struct {
	t       text.Lang
	sources map[int64]string
	labels  Names
}

// negatedSignals are the signals a rule compares under "not". A missing
// value never matches, also there, which "not" alone would hide.
func (e explainer) negatedSignals(c Condition) []string {
	var names []string
	seen := map[string]bool{}
	var visit func(c Condition, negated bool)
	visit = func(c Condition, negated bool) {
		if c.Signal != "" && negated && !seen[c.Signal] {
			seen[c.Signal] = true
			names = append(names, e.signal(c.Signal))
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

// action is the action with its strength: "strongly turn down".
func (e explainer) action(a Action) string {
	id := "rule.action." + a.Type
	switch {
	case a.Type == Downrank && a.Factor <= 0.35, a.Type == Boost && a.Factor >= 2:
		id += "Strongly"
	case a.Type == Downrank && a.Factor >= 0.75, a.Type == Boost && a.Factor <= 1.3:
		id += "Slightly"
	}
	switch a.Type {
	case Hide, Downrank, Boost, AlwaysShow:
		return e.t.T(id, nil)
	}

	return a.Type
}

func (e explainer) stories(c Condition) string {
	if isEmpty(c) {
		return e.t.T("rule.everyStory", nil)
	}

	return e.t.T("rule.stories", map[string]any{"Condition": e.phrase(c)})
}

func isEmpty(c Condition) bool {
	return c.All != nil && len(c.All) == 0 || c.All == nil && c.Any == nil && c.Not == nil && c.Signal == "" &&
		c.Label == "" && c.Type == "" && c.Source == 0 && c.Language == "" && c.Topic == ""
}

// phrase describes a condition as what follows "stories": "with AI above
// 80", "labelled Funding announcement".
func (e explainer) phrase(c Condition) string {
	t := e.t
	switch {
	case c.All != nil:
		return e.join(c.All, t.T("rule.and", nil))
	case c.Any != nil:
		if len(c.Any) == 1 {
			return e.phrase(c.Any[0])
		}
		return t.T("rule.either", map[string]any{"Conditions": e.join(c.Any, t.T("rule.or", nil))})
	case c.Not != nil:
		return e.negated(*c.Not)
	case c.Signal != "":
		return t.T("rule.with", map[string]any{"Comparisons": e.comparison(c)})
	case c.Label != "":
		return t.T("rule.labelled", map[string]any{"Label": t.Quote(e.labels.Label(c.Label))})
	case c.Type != "":
		return t.T("rule.ofType", map[string]any{"Type": t.Quote(LabelName(c.Type))})
	case c.Source != 0:
		return t.T("rule.fromSource", map[string]any{"Source": e.source(c.Source)})
	case c.Language != "":
		return t.T("rule.inLanguage", map[string]any{"Language": t.LanguageName(c.Language)})
	case c.Topic != "":
		return t.T("rule.about", map[string]any{"Topic": t.Quote(strings.TrimSpace(c.Topic))})
	}

	return t.T("rule.anyKind", nil)
}

// join joins conditions, merging neighbouring signal comparisons under
// one "with": "with AI above 80 and facts below 40".
func (e explainer) join(cs []Condition, sep string) string {
	var parts, comparisons []string
	flush := func() {
		if len(comparisons) > 0 {
			parts = append(parts, e.t.T("rule.with", map[string]any{"Comparisons": strings.Join(comparisons, sep)}))
			comparisons = nil
		}
	}
	for _, c := range cs {
		if isComparison(c) {
			comparisons = append(comparisons, e.comparison(c))
			continue
		}
		flush()
		parts = append(parts, e.phrase(c))
	}
	flush()

	return strings.Join(parts, sep)
}

// isComparison reports whether c is a plain signal comparison, which
// "with" can take together with its neighbours.
func isComparison(c Condition) bool {
	return c.Signal != "" && c.All == nil && c.Any == nil && c.Not == nil
}

func (e explainer) negated(c Condition) string {
	t := e.t
	switch {
	case c.Signal != "":
		return e.complement(c)
	case c.Label != "" && c.All == nil && c.Any == nil && c.Not == nil:
		return t.T("rule.notLabelled", map[string]any{"Label": t.Quote(e.labels.Label(c.Label))})
	case c.Label != "", c.Type != "", c.Source != 0, c.Language != "", c.Topic != "":
		return t.T("rule.not", map[string]any{"Condition": e.phrase(c)})
	}

	return t.T("rule.except", map[string]any{"Condition": e.phrase(c)})
}

func (e explainer) comparison(c Condition) string {
	data := map[string]any{"Signal": e.signal(c.Signal)}
	lo, hi := bounds(c)
	id := ""
	switch {
	case lo > SignalMin && hi < SignalMax:
		id, data["Low"], data["High"] = "rule.between", lo, hi
	case c.Gt != nil:
		id, data["Value"] = "rule.above", *c.Gt
	case c.Gte != nil:
		id, data["Value"] = "rule.atLeast", *c.Gte
	case c.Lt != nil:
		id, data["Value"] = "rule.below", *c.Lt
	case c.Lte != nil:
		id, data["Value"] = "rule.atMost", *c.Lte
	default:
		return e.signal(c.Signal)
	}

	return e.t.T(id, data)
}

// complement says which values "not" a comparison leaves, with its
// preposition: "not facts of 30 or less" is "with facts above 30".
func (e explainer) complement(c Condition) string {
	t := e.t
	data := map[string]any{"Signal": e.signal(c.Signal)}
	lo, hi := bounds(c)
	switch {
	case lo <= SignalMin && hi >= SignalMax:
		return t.T("rule.noValue", data)
	case lo <= SignalMin:
		data["Value"] = hi
		return t.T("rule.with", map[string]any{"Comparisons": t.T("rule.above", data)})
	case hi >= SignalMax:
		data["Value"] = lo
		return t.T("rule.with", map[string]any{"Comparisons": t.T("rule.below", data)})
	}
	data["Low"], data["High"] = lo, hi

	return t.T("rule.with", map[string]any{"Comparisons": t.T("rule.outside", data)})
}

func (e explainer) scope(s Scope) string {
	if s.Any() {
		return e.t.T("rule.anySource", nil)
	}
	names := make([]string, len(s.Sources))
	for i, id := range s.Sources {
		names[i] = e.source(id)
	}

	return e.t.List(names)
}

func (e explainer) source(id int64) string {
	if name, ok := e.sources[id]; ok && name != "" {
		return name
	}

	return e.t.T("rule.unfollowedSource", nil)
}

func (e explainer) signal(signal string) string {
	switch signal {
	case Facts, Hype, AI:
		return e.t.T("signal."+signal, nil)
	}

	return signal
}

func signalName(signal string) string {
	return explainer{t: text.In(text.Source)}.signal(signal)
}

// LabelName shows a label or type key as words: "funding_announcement"
// is "Funding announcement".
func LabelName(key string) string {
	return text.SentenceCase(strings.ReplaceAll(key, "_", " "))
}

// MaxLabelTitle is the longest label title, in characters.
const MaxLabelTitle = 60

// LabelTitle cleans a label's title, which every reader sees: control
// characters go and spaces collapse. ok is false for an empty or long
// title, or one that looks like a link or markup.
func LabelTitle(s string) (title string, ok bool) {
	title = strings.Join(strings.Fields(domain.CleanText(s)), " ")
	lower := strings.ToLower(title)
	ok = title != "" && utf8.RuneCountInString(title) <= MaxLabelTitle &&
		!strings.Contains(lower, "://") && !strings.Contains(lower, "www.") && !strings.ContainsAny(title, "<>")

	return title, ok
}

// actionWord is an action's verb in English, for the rule checks.
func actionWord(action string) string {
	switch action {
	case Hide, Downrank, Boost, AlwaysShow:
		return text.In(text.Source).T("rule.action."+action, nil)
	}

	return action
}
