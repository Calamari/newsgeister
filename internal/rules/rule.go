package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"app/internal/text"
)

// Version is the rule format this package reads and writes.
const Version = 1

// Limits of the format, so that a rule stays cheap to evaluate for every
// candidate of a stream.
const (
	MaxDepth      = 4
	MaxConditions = 12
	MaxRules      = 50
	MaxNameLength = 80
	MaxTopic      = 60
)

// Factor bounds of downrank and boost, and of all factors of a story
// together.
const (
	MinDownrank  = 0.05
	MaxDownrank  = 0.95
	MinBoost     = 1.05
	MaxBoost     = 3
	MinTotal     = 0.05
	MaxTotal     = 3
	SignalMin    = 1
	SignalMax    = 100
	maxSourceIDs = 50
)

// Action types.
const (
	Hide       = "hide"
	Downrank   = "downrank"
	Boost      = "boost"
	AlwaysShow = "always_show"
)

// Signals a condition can compare.
const (
	Facts = "facts"
	Hype  = "hype"
	AI    = "ai"
)

// Rule is one rule of a person, as stored in rules.dsl (architecture §7.3).
type Rule struct {
	Version int       `json:"version"`
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
	When    Condition `json:"when"`
	Scope   Scope     `json:"scope"`
	Action  Action    `json:"action"`
}

// Condition is either a group (all, any, not) or exactly one test. An empty
// "all" matches every story.
type Condition struct {
	All []Condition `json:"all,omitempty"`
	Any []Condition `json:"any,omitempty"`
	Not *Condition  `json:"not,omitempty"`

	Signal string `json:"signal,omitempty"`
	Lt     *int   `json:"lt,omitempty"`
	Lte    *int   `json:"lte,omitempty"`
	Gt     *int   `json:"gt,omitempty"`
	Gte    *int   `json:"gte,omitempty"`

	Label    string `json:"label,omitempty"`
	Type     string `json:"type,omitempty"`
	Source   int64  `json:"source,omitempty"`
	Language string `json:"language,omitempty"`
	Topic    string `json:"topic,omitempty"`
}

// Scope limits a rule to some of the person's sources; nil Sources is any
// source.
type Scope struct {
	Sources []int64
}

func (s Scope) Any() bool { return s.Sources == nil }

func (s Scope) MarshalJSON() ([]byte, error) {
	if s.Sources == nil {
		return []byte(`{"sources":"any"}`), nil
	}

	return json.Marshal(struct {
		Sources []int64 `json:"sources"`
	}{s.Sources})
}

func (s *Scope) UnmarshalJSON(b []byte) error {
	var raw struct {
		Sources json.RawMessage `json:"sources"`
	}
	if err := strictDecode(b, &raw); err != nil {
		return err
	}
	if len(raw.Sources) == 0 || string(raw.Sources) == `"any"` {
		s.Sources = nil
		return nil
	}
	var ids []int64
	if err := json.Unmarshal(raw.Sources, &ids); err != nil {
		return errors.New(`scope.sources must be "any" or a list of source ids`)
	}
	if ids == nil {
		ids = []int64{}
	}
	s.Sources = ids

	return nil
}

// Action is what a matching rule does to a story.
type Action struct {
	Type   string  `json:"type"`
	Factor float64 `json:"factor,omitempty"`
}

// Parse reads a rule from JSON. Unknown fields are an error, so that a typo
// doesn't silently match everything.
func Parse(data []byte) (Rule, error) {
	var r Rule
	if err := strictDecode(data, &r); err != nil {
		return r, fmt.Errorf("the rule isn't valid JSON for the rule format: %w", err)
	}

	return r, nil
}

func strictDecode(data []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("extra data after the rule")
	}

	return nil
}

// JSON is the rule as stored.
func (r Rule) JSON() []byte {
	b, _ := json.Marshal(r)

	return b
}

// Context is what validation checks a rule against: the person's sources
// and the global labels.
type Context struct {
	// Sources are the person's subscribed sources, by id, with their names.
	Sources map[int64]string
	// Labels are the active labels, by key.
	Labels map[string]bool
	// Types are the article types a type condition may name.
	Types map[string]bool
}

// Problems are the readable reasons a rule can't be used, one per sentence.
type Problems []string

func (p Problems) Error() string { return strings.Join(p, " ") }

// Validate checks a rule against the format's limits and the person's
// sources. Labels that don't exist yet are not a problem: they are returned
// as new, for the caller to propose as new global labels.
func Validate(r Rule, ctx Context) (newLabels []string, err error) {
	var p Problems
	if r.Version != Version {
		p = append(p, fmt.Sprintf("The rule format is version %d, not %d.", Version, r.Version))
	}
	name := strings.TrimSpace(r.Name)
	switch {
	case name == "":
		p = append(p, "The rule needs a name.")
	case utf8.RuneCountInString(name) > MaxNameLength:
		p = append(p, fmt.Sprintf("The name is longer than %d characters.", MaxNameLength))
	}

	v := validator{ctx: ctx, seen: map[string]bool{}}
	v.condition(r.When, 1)
	p = append(p, v.problems...)
	if v.count > MaxConditions {
		p = append(p, fmt.Sprintf("The rule has %d conditions; at most %d fit in one rule.", v.count, MaxConditions))
	}

	if r.Scope.Sources != nil {
		if len(r.Scope.Sources) == 0 {
			p = append(p, `The scope names no source; use "any" for every source.`)
		}
		if len(r.Scope.Sources) > maxSourceIDs {
			p = append(p, fmt.Sprintf("The scope names more than %d sources.", maxSourceIDs))
		}
		for _, id := range r.Scope.Sources {
			if _, ok := ctx.Sources[id]; !ok {
				p = append(p, fmt.Sprintf("The scope names source %d, which isn't one of your sources.", id))
			}
		}
	}

	switch r.Action.Type {
	case Hide, AlwaysShow:
		if r.Action.Factor != 0 {
			p = append(p, fmt.Sprintf("%s takes no factor.", text.SentenceCase(actionWord(r.Action.Type))))
		}
	case Downrank:
		if r.Action.Factor < MinDownrank || r.Action.Factor > MaxDownrank {
			p = append(p, fmt.Sprintf("Turning down needs a factor from %.2f to %.2f, not %g.", MinDownrank, MaxDownrank, r.Action.Factor))
		}
	case Boost:
		if r.Action.Factor < MinBoost || r.Action.Factor > MaxBoost {
			p = append(p, fmt.Sprintf("Turning up needs a factor from %.2f to %g, not %g.", MinBoost, float64(MaxBoost), r.Action.Factor))
		}
	default:
		p = append(p, fmt.Sprintf("The action %q isn't one of hide, downrank, boost or always_show.", r.Action.Type))
	}

	if len(p) > 0 {
		return nil, p
	}

	return v.newLabels, nil
}

// LabelKey is the form of a label's key: lowercase words joined by "_".
var LabelKey = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

const maxLabelKey = 40

var languageCode = regexp.MustCompile(`^[a-z]{2}$`)

type validator struct {
	ctx       Context
	problems  []string
	count     int
	newLabels []string
	seen      map[string]bool
}

func (v *validator) add(format string, args ...any) {
	v.problems = append(v.problems, fmt.Sprintf(format, args...))
}

func (v *validator) condition(c Condition, depth int) {
	if depth > MaxDepth {
		v.add("The conditions are nested more than %d deep.", MaxDepth)
		return
	}

	kinds := 0
	for _, set := range []bool{c.All != nil, c.Any != nil, c.Not != nil, c.Signal != "", c.Label != "", c.Type != "",
		c.Source != 0, c.Language != "", c.Topic != ""} {
		if set {
			kinds++
		}
	}
	comparison := c.Lt != nil || c.Lte != nil || c.Gt != nil || c.Gte != nil
	if kinds == 0 && comparison {
		v.add("A comparison needs a signal: facts, hype or ai.")
		return
	}
	if kinds == 0 && depth == 1 {
		// The empty condition is an empty "all": every story.
		return
	}
	if kinds != 1 {
		v.add("Each condition must be exactly one of all, any, not, signal, label, type, source, language or topic.")
		return
	}
	if comparison && c.Signal == "" {
		v.add("Comparisons (lt, lte, gt, gte) belong to a signal condition.")
	}

	switch {
	case c.All != nil || c.Any != nil:
		group := c.All
		if c.Any != nil {
			group = c.Any
			if len(group) == 0 {
				v.add(`An "any" needs at least one condition.`)
			}
		}
		for _, child := range group {
			v.condition(child, depth+1)
		}
	case c.Not != nil:
		v.condition(*c.Not, depth+1)
	default:
		v.count++
		v.leaf(c)
	}
}

func (v *validator) leaf(c Condition) {
	switch {
	case c.Signal != "":
		if c.Signal != Facts && c.Signal != Hype && c.Signal != AI {
			v.add("The signal %q isn't facts, hype or ai.", c.Signal)
			return
		}
		if c.Lt == nil && c.Lte == nil && c.Gt == nil && c.Gte == nil {
			v.add("The %s condition needs a comparison: lt, lte, gt or gte.", signalName(c.Signal))
			return
		}
		if c.Lt != nil && c.Lte != nil || c.Gt != nil && c.Gte != nil {
			v.add("The %s condition has two upper or two lower bounds.", signalName(c.Signal))
		}
		for _, n := range []*int{c.Lt, c.Lte, c.Gt, c.Gte} {
			if n != nil && (*n < SignalMin || *n > SignalMax) {
				v.add("Signals run from %d to %d; %d is outside.", SignalMin, SignalMax, *n)
			}
		}
		if lo, hi := bounds(c); lo > hi {
			v.add("The %s condition can never match: no value is above %d and below %d at once.", signalName(c.Signal), lo-1, hi+1)
		}
	case c.Label != "":
		if !LabelKey.MatchString(c.Label) || len(c.Label) > maxLabelKey {
			v.add("The label %q must be lowercase words joined by underscores, at most %d characters.", c.Label, maxLabelKey)
			return
		}
		if !v.ctx.Labels[c.Label] && !v.seen[c.Label] {
			v.seen[c.Label] = true
			v.newLabels = append(v.newLabels, c.Label)
		}
	case c.Type != "":
		if !v.ctx.Types[c.Type] {
			v.add("The type %q isn't one of the article types.", c.Type)
		}
	case c.Source != 0:
		if _, ok := v.ctx.Sources[c.Source]; !ok {
			v.add("The condition names source %d, which isn't one of your sources.", c.Source)
		}
	case c.Language != "":
		if !languageCode.MatchString(c.Language) {
			v.add("The language %q isn't a two-letter code such as en or de.", c.Language)
		}
	case c.Topic != "":
		topic := strings.TrimSpace(c.Topic)
		if n := utf8.RuneCountInString(topic); n < 2 || n > MaxTopic {
			v.add("A topic has 2 to %d characters.", MaxTopic)
		}
	}
}

// bounds turns a signal condition into an inclusive range.
func bounds(c Condition) (lo, hi int) {
	lo, hi = SignalMin, SignalMax
	if c.Gt != nil {
		lo = *c.Gt + 1
	}
	if c.Gte != nil {
		lo = *c.Gte
	}
	if c.Lt != nil {
		hi = *c.Lt - 1
	}
	if c.Lte != nil {
		hi = *c.Lte
	}

	return lo, hi
}

// Labels returns the label keys the rule's conditions name, in order.
func (r Rule) Labels() []string {
	var keys []string
	var walk func(c Condition)
	walk = func(c Condition) {
		if c.Label != "" && !contains(keys, c.Label) {
			keys = append(keys, c.Label)
		}
		for _, child := range c.All {
			walk(child)
		}
		for _, child := range c.Any {
			walk(child)
		}
		if c.Not != nil {
			walk(*c.Not)
		}
	}
	walk(r.When)

	return keys
}

// UsesAI reports whether a condition compares the AI signal.
func (r Rule) UsesAI() bool {
	found := false
	r.When.walk(func(c Condition) {
		if c.Signal == AI {
			found = true
		}
	})

	return found
}

// NeedsContent reports whether evaluating the rule needs a story's labels,
// type, language or words, which the stream reads only when some rule or
// topic asks for them.
func (r Rule) NeedsContent() bool {
	found := false
	r.When.walk(func(c Condition) {
		if c.Label != "" || c.Type != "" || c.Language != "" || c.Topic != "" {
			found = true
		}
	})

	return found
}

// RenameLabel replaces a label key in the rule's conditions.
func (r *Rule) RenameLabel(from, to string) bool {
	changed := false
	var walk func(c *Condition)
	walk = func(c *Condition) {
		if c.Label == from {
			c.Label, changed = to, true
		}
		for i := range c.All {
			walk(&c.All[i])
		}
		for i := range c.Any {
			walk(&c.Any[i])
		}
		if c.Not != nil {
			walk(c.Not)
		}
	}
	walk(&r.When)

	return changed
}

func (c Condition) walk(fn func(Condition)) {
	fn(c)
	for _, child := range c.All {
		child.walk(fn)
	}
	for _, child := range c.Any {
		child.walk(fn)
	}
	if c.Not != nil {
		c.Not.walk(fn)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}

	return false
}

// MatchLabel finds an existing label for a key a rule names: the same key,
// or one that differs only in form (case, separators, a plural "s").
func MatchLabel(key string, existing map[string]bool) (string, bool) {
	if existing[key] {
		return key, true
	}
	want := labelStem(key)
	for k := range existing {
		if labelStem(k) == want {
			return k, true
		}
	}

	return "", false
}

func labelStem(key string) string {
	words := strings.FieldsFunc(strings.ToLower(key), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for i, w := range words {
		switch {
		case strings.HasSuffix(w, "ies") && len(w) > 4:
			words[i] = strings.TrimSuffix(w, "ies") + "y"
		case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && len(w) > 3:
			words[i] = strings.TrimSuffix(w, "s")
		}
	}

	return strings.Join(words, "_")
}

// Same reports whether two rules do the same: the same condition, scope
// and action, whatever their names and whether they are on.
func Same(a, b Rule) bool {
	key := func(r Rule) string {
		data, _ := json.Marshal(struct {
			When   Condition `json:"when"`
			Scope  Scope     `json:"scope"`
			Action Action    `json:"action"`
		}{r.When, r.Scope, r.Action})
		return string(data)
	}

	return key(a) == key(b)
}
