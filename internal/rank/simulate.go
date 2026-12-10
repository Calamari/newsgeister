package rank

import (
	"time"

	"app/internal/rules"
)

// Effect is what one rule does to a set of candidates, next to the
// person's other rules: of Arrived stories (one per cluster), how many it
// hides, shows that would have been hidden, and turns down or up among the
// stories shown.
type Effect struct {
	Arrived int `json:"arrived"`
	Hidden  int `json:"hidden"`
	Shown   int `json:"shown"`
	Lowered int `json:"lowered"`
	Raised  int `json:"raised"`
}

// Simulate ranks the candidates with the other rules alone and with rule
// added, using Rank itself, and counts the stories that changed. The
// stream ranks the same way, so for the same candidates and settings the
// stream then hides exactly Hidden stories more (and shows Shown more).
func Simulate(candidates []Candidate, l Limits, w Weights, others []rules.Rule, rule rules.Rule, now time.Time) Effect {
	rule.Enabled = true
	before := Rank(candidates, l, w, rules.Compile(others), now)
	with := append(append(make([]rules.Rule, 0, len(others)+1), others...), rule)
	after := Rank(candidates, l, w, rules.Compile(with), now)

	effect := Effect{Arrived: arrived(candidates)}
	shownBefore := make(map[int64]bool, len(before))
	for _, s := range before {
		shownBefore[clusterOf(s.Candidate)] = true
	}
	for _, s := range after {
		cluster := clusterOf(s.Candidate)
		if !shownBefore[cluster] {
			effect.Shown++
			continue
		}
		delete(shownBefore, cluster)
		if !applied(s.Rules, rule) {
			continue
		}
		switch rule.Action.Type {
		case rules.Downrank:
			effect.Lowered++
		case rules.Boost:
			effect.Raised++
		}
	}
	effect.Hidden = len(shownBefore)

	return effect
}

func applied(effects []RuleEffect, rule rules.Rule) bool {
	for _, e := range effects {
		if e.Name == rule.Name && e.Action == rule.Action.Type {
			return true
		}
	}

	return false
}

// Arrived counts the stories among candidates: one per cluster.
func Arrived(candidates []Candidate) int { return arrived(candidates) }

func arrived(candidates []Candidate) int {
	clusters := make(map[int64]bool, len(candidates))
	for i := range candidates {
		clusters[clusterOf(&candidates[i])] = true
	}

	return len(clusters)
}

func clusterOf(c *Candidate) int64 {
	if c.ClusterID == 0 {
		return -c.ItemID
	}

	return c.ClusterID
}
