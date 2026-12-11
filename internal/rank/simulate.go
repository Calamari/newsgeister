package rank

import (
	"maps"
	"sync"
	"time"

	"app/internal/rules"
)

// Effect is what one rule does to a set of candidates, next to the
// person's other rules: of the Ranked stories (one per cluster) the stream
// shows without it, how many it hides and turns down or up, and how many
// it shows that would have been hidden.
type Effect struct {
	Ranked  int `json:"ranked"`
	Hidden  int `json:"hidden"`
	Shown   int `json:"shown"`
	Lowered int `json:"lowered"`
	Raised  int `json:"raised"`
}

// Simulate ranks the candidates with the other rules alone and with rule
// added, as Rank does, and counts the stories that changed (see Base).
func Simulate(candidates []Candidate, l Limits, w Weights, others []rules.Rule, rule rules.Rule, now time.Time) Effect {
	return NewBase(candidates, l, w, others, now).Simulate(rule)
}

// Base is the ranking of candidates with the person's other rules, which
// simulations of more rules start from: each candidate is scored once
// with the other rules, and again for a simulated rule only where that
// rule matches it, since elsewhere adding the rule changes nothing; and
// only the clusters of those candidates are ranked again. The stream
// ranks the same way, so for the same candidates and settings the stream
// then hides exactly Hidden stories more (and shows Shown more).
type Base struct {
	candidates []Candidate
	l          Limits
	w          Weights
	others     []rules.Rule
	now        time.Time
	scored     []Story
	keep       []bool
	// shown are the clusters the ranking shows; members the candidates
	// of each cluster with more than one.
	shown   map[int64]bool
	members map[int64][]int32
}

// NewBase scores the candidates with the other rules.
func NewBase(candidates []Candidate, l Limits, w Weights, others []rules.Rule, now time.Time) *Base {
	b := &Base{candidates: candidates, l: l, w: w, others: others, now: now,
		scored: make([]Story, len(candidates)), keep: make([]bool, len(candidates))}
	set := rules.Compile(others)
	inParallel(len(candidates), func(start, end int) {
		norm := words{}
		for i := start; i < end; i++ {
			b.scored[i], b.keep[i] = score(&candidates[i], l, w, set, now, norm)
		}
	})
	shown := bestOfClusters(b.scored, b.keep)
	b.shown = make(map[int64]bool, len(shown))
	for _, s := range shown {
		b.shown[clusterOf(s.Candidate)] = true
	}
	first := make(map[int64]int32, len(candidates))
	b.members = map[int64][]int32{}
	for i := range candidates {
		cluster := clusterOf(&candidates[i])
		if j, ok := first[cluster]; !ok {
			first[cluster] = int32(i)
		} else if b.members[cluster] == nil {
			b.members[cluster] = []int32{j, int32(i)}
		} else {
			b.members[cluster] = append(b.members[cluster], int32(i))
		}
	}

	return b
}

// Simulate counts what adding rule to the other rules changes.
func (b *Base) Simulate(rule rules.Rule) Effect {
	rule.Enabled = true
	with := rules.Compile(append(append(make([]rules.Rule, 0, len(b.others)+1), b.others...), rule))
	added := with.Len() - 1
	alone := rules.Compile([]rules.Rule{rule})

	// The candidates the rule matches are scored again with it, in
	// parallel; each part keeps its own.
	type rescored struct {
		index int32
		story Story
		keep  bool
	}
	var mu sync.Mutex
	changed := map[int32]rescored{}
	inParallel(len(b.candidates), func(start, end int) {
		norm := words{}
		var mine []rescored
		for i := start; i < end; i++ {
			c := &b.candidates[i]
			item := ruleItem(c)
			if out := alone.Apply(&item); len(out.Matched) > 0 {
				story, keep := score(c, b.l, b.w, with, b.now, norm)
				mine = append(mine, rescored{int32(i), story, keep})
			}
		}
		mu.Lock()
		for _, r := range mine {
			changed[r.index] = r
		}
		mu.Unlock()
	})

	// Only the clusters of those candidates can rank differently.
	effect := Effect{Ranked: len(b.shown)}
	done := map[int64]bool{}
	for index := range changed {
		cluster := clusterOf(&b.candidates[index])
		if done[cluster] {
			continue
		}
		done[cluster] = true
		members := b.members[cluster]
		if members == nil {
			members = []int32{index}
		}
		var best *Story
		for _, i := range members {
			story, keep := b.scored[i], b.keep[i]
			if r, ok := changed[i]; ok {
				story, keep = r.story, r.keep
			}
			if keep && (best == nil || order(&story, best) < 0) {
				best = &story
			}
		}
		was := b.shown[cluster]
		switch {
		case best != nil && !was:
			effect.Shown++
		case best == nil && was:
			effect.Hidden++
		case best != nil && applied(best.Rules, added):
			switch rule.Action.Type {
			case rules.Downrank:
				effect.Lowered++
			case rules.Boost:
				effect.Raised++
			}
		}
	}

	return effect
}

// applied reports whether the rule at index acted on the story.
func applied(effects []RuleEffect, index int) bool {
	for _, e := range effects {
		if e.Index == index {
			return true
		}
	}

	return false
}

// RuleReach is what one rule would do on its own, next to the Settings
// filters but none of the person's other rules, to the stories published
// since Since: Hide (would hide), Shown (would show although the Settings
// hide them), Lowered and Raised (would turn down or up) count stories, one
// per cluster.
type RuleReach struct {
	Since                          time.Time
	Hidden, Shown, Lowered, Raised int
}

// Reach works out, in one pass over the candidates, what each rule would
// do on its own to the stories published since its since (sinces[i] for
// rs[i]): the candidates are ranked once without rules, and each rule is
// tested on the stories that ranking shows (hide, turn down, turn up) or
// drops (always show). Overlapping rules each count the stories they
// match, so two hiding rules can both count the same story.
func Reach(candidates []Candidate, l Limits, w Weights, rs []rules.Rule, sinces []time.Time, now time.Time) []RuleReach {
	reach := make([]RuleReach, len(rs))
	sets := make([]*rules.Set, len(rs))
	for i, r := range rs {
		r.Enabled = true
		sets[i] = rules.Compile([]rules.Rule{r})
		reach[i].Since = sinces[i]
	}
	scored := make([]Story, len(candidates))
	keep := make([]bool, len(candidates))
	inParallel(len(candidates), func(start, end int) {
		norm := words{}
		for i := start; i < end; i++ {
			scored[i], keep[i] = score(&candidates[i], l, w, nil, now, norm)
		}
	})
	// Each shown story is tested against the hiding and reweighting rules,
	// each story the ranking drops against the rules that always show; in
	// parallel, with counts and clusters per chunk.
	shown := bestOfClusters(scored, keep)
	shownClusters := make(map[int64]bool, len(shown))
	best := make(map[*Candidate]bool, len(shown))
	for _, s := range shown {
		shownClusters[clusterOf(s.Candidate)] = true
		best[s.Candidate] = true
	}
	type part struct {
		counts []RuleReach
		always []map[int64]bool
	}
	var mu sync.Mutex
	var parts []part
	inParallel(len(candidates), func(start, end int) {
		p := part{counts: make([]RuleReach, len(rs)), always: make([]map[int64]bool, len(rs))}
		for k := start; k < end; k++ {
			c := &candidates[k]
			cluster := clusterOf(c)
			isBest := best[c]
			if !isBest && shownClusters[cluster] {
				continue
			}
			item := ruleItem(c)
			for i, r := range rs {
				if c.PublishedAt.Before(sinces[i]) || (r.Action.Type == rules.AlwaysShow) == isBest {
					continue
				}
				if len(sets[i].Apply(&item).Matched) == 0 {
					continue
				}
				switch r.Action.Type {
				case rules.AlwaysShow:
					if p.always[i] == nil {
						p.always[i] = map[int64]bool{}
					}
					p.always[i][cluster] = true
				case rules.Hide:
					p.counts[i].Hidden++
				case rules.Downrank:
					p.counts[i].Lowered++
				case rules.Boost:
					p.counts[i].Raised++
				}
			}
		}
		mu.Lock()
		parts = append(parts, p)
		mu.Unlock()
	})
	for i := range rs {
		clusters := map[int64]bool{}
		for _, p := range parts {
			reach[i].Hidden += p.counts[i].Hidden
			reach[i].Lowered += p.counts[i].Lowered
			reach[i].Raised += p.counts[i].Raised
			maps.Copy(clusters, p.always[i])
		}
		reach[i].Shown = len(clusters)
	}

	return reach
}

func clusterOf(c *Candidate) int64 {
	if c.ClusterID == 0 {
		return -c.ItemID
	}

	return c.ClusterID
}
