package rules

import (
	"slices"
	"strings"

	"app/internal/domain"
)

// Item is what a rule sees of a story. Every value it reads must be one the
// stream trusts: Labels and Type only from the language model labeller and
// scorer, and an AI value only when AIUnsure is false.
type Item struct {
	SourceID int64
	Signals  domain.Signals
	// Labelled says the trusted labeller has looked at the story, so a label
	// missing from Labels is known to be absent.
	Labelled bool
	Labels   []string
	// Unchecked are labels the labeller hasn't been asked about for this
	// story yet (new labels, until the backfill reaches it).
	Unchecked []string
	// Type is empty when no trusted scorer gave one.
	Type     string
	Language string
	// Text is the title and the "what" line, for topics; Norm is Text
	// normalized (domain.Normalize), worked out on first use when empty.
	Text string
	Norm string
}

// Set is a person's enabled rules, ready to evaluate.
type Set struct {
	rules   []compiled
	content bool
	text    bool
	always  bool
}

type compiled struct {
	rule  Rule
	scope []int64
	when  node
}

// Outcome is what a person's rules do to one story. AlwaysShow wins over
// Hide and over the Settings filters; Factor multiplies the story's weight.
type Outcome struct {
	AlwaysShow bool
	Hide       bool
	Factor     float64
	// Matched are the indexes of the rules that matched, in order.
	Matched []int
}

// Compile prepares the enabled rules among rs. Rules that fail to validate
// should not reach it; it evaluates whatever it is given.
func Compile(rs []Rule) *Set {
	set := &Set{}
	for _, r := range rs {
		if !r.Enabled {
			continue
		}
		c := compiled{rule: r, when: compile(r.When)}
		if !r.Scope.Any() {
			c.scope = slices.Clone(r.Scope.Sources)
			slices.Sort(c.scope)
		}
		set.content = set.content || r.NeedsContent()
		r.When.walk(func(c Condition) { set.text = set.text || c.Topic != "" })
		set.always = set.always || r.Action.Type == AlwaysShow
		set.rules = append(set.rules, c)
	}

	return set
}

// Len is the number of enabled rules.
func (s *Set) Len() int {
	if s == nil {
		return 0
	}

	return len(s.rules)
}

// Rule returns the enabled rule with index i.
func (s *Set) Rule(i int) Rule { return s.rules[i].rule }

// NeedsContent reports whether some rule reads labels, type, language or
// words.
func (s *Set) NeedsContent() bool { return s != nil && s.content }

// NeedsText reports whether some rule matches topics in the text.
func (s *Set) NeedsText() bool { return s != nil && s.text }

// HasAlwaysShow reports whether some rule always shows stories, which then
// must reach the ranking even when the Settings filters would drop them.
func (s *Set) HasAlwaysShow() bool { return s != nil && s.always }

// Labels are the labels the enabled rules ask about.
func (s *Set) Labels() []string {
	if s == nil {
		return nil
	}
	var labels []string
	for _, c := range s.rules {
		for _, l := range c.rule.Labels() {
			if !slices.Contains(labels, l) {
				labels = append(labels, l)
			}
		}
	}

	return labels
}

// AlwaysShowSources are the sources of the rules that always show
// stories; any is true when such a rule covers every source.
func (s *Set) AlwaysShowSources() (sources []int64, any bool) {
	if s == nil {
		return nil, false
	}
	for _, c := range s.rules {
		if c.rule.Action.Type != AlwaysShow {
			continue
		}
		if c.scope == nil {
			return nil, true
		}
		for _, id := range c.scope {
			if !slices.Contains(sources, id) {
				sources = append(sources, id)
			}
		}
	}

	return sources, false
}

// ContentSources are the sources whose stories some rule reads the content
// of; any is true when such a rule covers every source.
func (s *Set) ContentSources() (sources []int64, any bool) {
	if s == nil {
		return nil, false
	}
	for _, c := range s.rules {
		if !c.rule.NeedsContent() {
			continue
		}
		if c.scope == nil {
			return nil, true
		}
		for _, id := range c.scope {
			if !slices.Contains(sources, id) {
				sources = append(sources, id)
			}
		}
	}

	return sources, false
}

// Apply evaluates every rule on item. A rule matches only when its
// condition is certainly true: a missing or untrusted value never matches.
func (s *Set) Apply(item *Item) Outcome {
	out := Outcome{Factor: 1}
	if s == nil {
		return out
	}
	for i := range s.rules {
		c := &s.rules[i]
		if c.scope != nil {
			if _, found := slices.BinarySearch(c.scope, item.SourceID); !found {
				continue
			}
		}
		if c.when.eval(item) != yes {
			continue
		}
		out.Matched = append(out.Matched, i)
		switch c.rule.Action.Type {
		case AlwaysShow:
			out.AlwaysShow = true
		case Hide:
			out.Hide = true
		case Downrank, Boost:
			out.Factor *= c.rule.Action.Factor
		}
	}
	if out.AlwaysShow {
		out.Hide = false
	}
	out.Factor = min(MaxTotal, max(MinTotal, out.Factor))

	return out
}

// truth is three-valued: a test on a value that is missing is unknown, and
// "not unknown" stays unknown, so a missing signal never makes a rule match.
type truth int8

const (
	no truth = iota
	unknown
	yes
)

type op uint8

const (
	opAll op = iota
	opAny
	opNot
	opSignal
	opLabel
	opType
	opSource
	opLanguage
	opTopic
)

type node struct {
	op       op
	kids     []node
	signal   string
	lo, hi   int
	text     string
	key      string
	source   int64
	language string
}

func compile(c Condition) node {
	switch {
	case c.Any != nil:
		n := node{op: opAny}
		for _, child := range c.Any {
			n.kids = append(n.kids, compile(child))
		}
		return n
	case c.Not != nil:
		return node{op: opNot, kids: []node{compile(*c.Not)}}
	case c.Signal != "":
		lo, hi := bounds(c)
		return node{op: opSignal, signal: c.Signal, lo: lo, hi: hi}
	case c.Label != "":
		return node{op: opLabel, text: c.Label}
	case c.Type != "":
		return node{op: opType, text: c.Type}
	case c.Source != 0:
		return node{op: opSource, source: c.Source}
	case c.Language != "":
		return node{op: opLanguage, language: c.Language}
	case c.Topic != "":
		text := domain.Normalize(c.Topic)
		return node{op: opTopic, text: text, key: strings.ReplaceAll(strings.TrimSpace(text), " ", "_")}
	default:
		n := node{op: opAll}
		for _, child := range c.All {
			n.kids = append(n.kids, compile(child))
		}
		return n
	}
}

func (n *node) eval(item *Item) truth {
	switch n.op {
	case opAll:
		result := yes
		for i := range n.kids {
			switch n.kids[i].eval(item) {
			case no:
				return no
			case unknown:
				result = unknown
			}
		}
		return result
	case opAny:
		result := no
		for i := range n.kids {
			switch n.kids[i].eval(item) {
			case yes:
				return yes
			case unknown:
				result = unknown
			}
		}
		return result
	case opNot:
		switch n.kids[0].eval(item) {
		case yes:
			return no
		case no:
			return yes
		}
		return unknown
	case opSignal:
		v := signalValue(item, n.signal)
		if v == nil {
			return unknown
		}
		return of(*v >= n.lo && *v <= n.hi)
	case opLabel:
		if !item.Labelled || slices.Contains(item.Unchecked, n.text) {
			return unknown
		}
		return of(slices.Contains(item.Labels, n.text))
	case opType:
		if item.Type == "" {
			return unknown
		}
		return of(item.Type == n.text)
	case opSource:
		return of(item.SourceID == n.source)
	case opLanguage:
		if item.Language == "" {
			return unknown
		}
		return of(item.Language == n.language)
	case opTopic:
		return of(item.matchesTopic(n.text, n.key))
	}

	return unknown
}

func signalValue(item *Item, signal string) *int {
	switch signal {
	case Facts:
		return item.Signals.Facts
	case Hype:
		return item.Signals.Hype
	case AI:
		if item.Signals.AIUnsure {
			return nil
		}
		return item.Signals.AI
	}

	return nil
}

// matchesTopic matches a normalized topic like a subscription topic: a
// trusted label of the same words (key is the topic in a label's form), or
// the words in the title or summary.
func (item *Item) matchesTopic(topic, key string) bool {
	if topic == " " {
		return false
	}
	if slices.Contains(item.Labels, key) {
		return true
	}
	if item.Norm == "" {
		item.Norm = domain.Normalize(item.Text)
	}

	return strings.Contains(item.Norm, topic)
}

func of(b bool) truth {
	if b {
		return yes
	}

	return no
}
