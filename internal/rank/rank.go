// Package rank orders a person's stream at read time (architecture §7.2):
// hard filters from their settings, a hand-tuned score over taste, topics,
// source affinity and freshness, one story per cluster, and a "Why?" line
// that names what decided the place. Friends never take part.
package rank

import (
	"cmp"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"app/internal/domain"
	"app/internal/rules"
)

// Subscription modes, as stored on subscriptions.mode.
const (
	ModeFilter     = "filter"
	ModeStrongOnly = "strong_only"
)

// Candidate is a ready item of one of the person's active subscriptions.
type Candidate struct {
	ItemID    int64
	SourceID  int64
	ClusterID int64
	Source    string
	// Mode and Topics are the person's subscription to the item's source.
	Mode   string
	Topics []string
	// Words are the words of the title and the summaries, normalized
	// (domain.MatchWords), which topics are matched against along with the
	// labels; empty when no topic or rule reads them.
	Words string
	// Labels are the labels of the language model labeller, which topics
	// match too. Rule has what only rules read, when they do.
	Labels  []string
	Rule    *RuleContent
	Signals domain.Signals
	// Similarity is the cosine of the item's embedding and the person's taste
	// vector; nil without either.
	Similarity *float64
	// Affinity is the person's leaning towards the source from their votes
	// and opens, -1 to 1; Opens counts the stories of the source they
	// opened.
	Affinity    float64
	Opens       int
	PublishedAt time.Time
}

// RuleContent is what rules read of a candidate beyond its signals and
// labels: Labelled says the labeller has looked at it, Unchecked are the
// rules' labels it hasn't been asked yet, Type is the type when a language
// model scored the story.
type RuleContent struct {
	Labelled  bool
	Unchecked []string
	Type      string
	Language  string
}

// Weights are the hand-tuned weights of ranking v0.
type Weights struct {
	Taste     float64
	Topic     float64
	Affinity  float64
	Freshness float64
	// HalfLife is the age at which freshness counts half.
	HalfLife time.Duration
	// Hype is subtracted from stories with hype above the person's limit.
	Hype float64
	// StrongSimilarity is the taste similarity from which a story counts as
	// a strong match for an "only strong matches" subscription.
	StrongSimilarity float64
}

// DefaultWeights favour taste and freshness about equally, so a new account
// without votes gets the newest stories of its sources first.
var DefaultWeights = Weights{
	Taste:            1.0,
	Topic:            0.6,
	Affinity:         0.4,
	Freshness:        1.0,
	HalfLife:         18 * time.Hour,
	Hype:             0.8,
	StrongSimilarity: 0.5,
}

// Limits are the person's thresholds from Settings, 1–100.
type Limits struct {
	FactsMin int
	HypeMax  int
	AIMax    int
}

// LimitsOf takes the thresholds from a person's settings.
func LimitsOf(s domain.Settings) Limits {
	s = s.Resolved()

	return Limits{FactsMin: s.FactsMin, HypeMax: s.HypeMax, AIMax: s.AIMax}
}

// Features are a candidate's scored parts. HypeLowered is set when the
// hype penalty cost the story at least one place.
type Features struct {
	Taste       float64
	Topics      []string
	Affinity    float64
	Freshness   float64
	HighHype    bool
	HypeLowered bool
}

// Story is a ranked candidate. Rules are the person's rules that changed
// its place.
type Story struct {
	*Candidate
	Features Features
	Score    float64
	Rules    []RuleEffect
}

// RuleEffect is one of the person's rules acting on a story; Index is the
// rule's place among the enabled rules ranked with.
type RuleEffect struct {
	Index  int
	Name   string
	Action string
}

// Hidden reports whether the person's hard filters drop the candidate. A
// signal that is missing, or an AI value given with too little confidence,
// hides nothing.
func Hidden(c *Candidate, l Limits) bool {
	s := c.Signals
	if s.Facts != nil && *s.Facts < l.FactsMin {
		return true
	}

	return s.AI != nil && !s.AIUnsure && *s.AI > l.AIMax
}

// Measure computes a candidate's features at now.
func Measure(c *Candidate, l Limits, w Weights, now time.Time) Features {
	return measure(c, l, w, now, words{})
}

// measure computes the features.
func measure(c *Candidate, l Limits, w Weights, now time.Time, norm words) Features {
	f := Features{
		Topics:    matchedTopics(c, norm),
		Affinity:  max(-1, min(1, c.Affinity)),
		Freshness: Freshness(c.PublishedAt, now, w.HalfLife),
		HighHype:  c.Signals.Hype != nil && *c.Signals.Hype > l.HypeMax,
	}
	if c.Similarity != nil {
		f.Taste = *c.Similarity
	}

	return f
}

// Strong reports whether a story is a strong match: one of the
// subscription's topics, or close to the person's taste.
func (f Features) Strong(w Weights) bool {
	return len(f.Topics) > 0 || f.Taste >= w.StrongSimilarity
}

// Score is the weighted sum of the features minus the penalties.
func (f Features) Score(w Weights) float64 {
	score := w.Taste*f.Taste + w.Affinity*f.Affinity + w.Freshness*f.Freshness
	if len(f.Topics) > 0 {
		score += w.Topic * (1 + 0.25*float64(min(len(f.Topics), 3)-1))
	}
	if f.HighHype {
		score -= w.Hype
	}

	return score
}

// Freshness halves every halfLife from 1 for a story published now. A date
// in the future counts as now.
func Freshness(published, now time.Time, halfLife time.Duration) float64 {
	age := max(0, now.Sub(published))

	return math.Exp2(-age.Hours() / halfLife.Hours())
}

// Rank filters, scores and orders the candidates, best first, keeping the
// best-scored story of each cluster. The person's rules come first: a rule
// that always shows a story beats the Settings filters and hiding rules, a
// hiding rule drops the story, and the factors of the others multiply its
// weight (e^score). Why explains a story's place; it is left to the caller,
// who shows only the first few hundred.
func Rank(candidates []Candidate, l Limits, w Weights, set *rules.Set, now time.Time) []Story {
	// Rules and features of each candidate depend on it alone, so large
	// streams work them out in parallel; one story per cluster is then
	// picked in order.
	scored := make([]Story, len(candidates))
	keep := make([]bool, len(candidates))
	inParallel(len(candidates), func(start, end int) {
		norm := words{}
		for i := start; i < end; i++ {
			scored[i], keep[i] = score(&candidates[i], l, w, set, now, norm)
		}
	})

	stories := sorted(bestOfClusters(scored, keep))
	for i := range stories {
		s := &stories[i]
		s.Features.HypeLowered = s.Features.HighHype && i > 0 && s.Score+w.Hype > stories[i-1].Score
	}

	return stories
}

// parallelFrom is the number of candidates from which Rank scores them in
// parallel.
const parallelFrom = 4096

// inParallel calls work on chunks of the indexes 0 to n, in parallel from
// parallelFrom on.
func inParallel(n int, work func(start, end int)) {
	chunks := 1
	if n >= parallelFrom {
		chunks = runtime.GOMAXPROCS(0)
	}
	size := (n + chunks - 1) / max(chunks, 1)
	var wg sync.WaitGroup
	for start := 0; start < n; start += size {
		wg.Go(func() { work(start, min(start+size, n)) })
	}
	wg.Wait()
}

// bestOfClusters keeps the best-scored kept story of each cluster, in the
// order the clusters first come.
func bestOfClusters(scored []Story, keep []bool) []Story {
	best := make(map[int64]int, len(scored))
	stories := make([]Story, 0, len(scored))
	for i := range scored {
		if !keep[i] {
			continue
		}
		story := scored[i]
		cluster := clusterOf(story.Candidate)
		if i, ok := best[cluster]; ok {
			if order(&story, &stories[i]) < 0 {
				stories[i] = story
			}

			continue
		}
		best[cluster] = len(stories)
		stories = append(stories, story)
	}

	return stories
}

// score applies the rules and the filters to a candidate and scores it;
// keep is false when it is left out.
func score(c *Candidate, l Limits, w Weights, set *rules.Set, now time.Time, norm words) (Story, bool) {
	out := rules.Outcome{Factor: 1}
	if set.Len() > 0 {
		item := ruleItem(c)
		out = set.Apply(&item)
	}
	if !out.AlwaysShow && (out.Hide || Hidden(c, l)) {
		return Story{}, false
	}
	f := measure(c, l, w, now, norm)
	if !out.AlwaysShow && c.Mode == ModeStrongOnly && !f.Strong(w) {
		return Story{}, false
	}
	story := Story{Candidate: c, Features: f, Score: f.Score(w)}
	if out.Factor != 1 {
		story.Score += math.Log(out.Factor)
	}
	if len(out.Matched) > 0 {
		story.Rules = effects(set, out.Matched)
	}

	return story, true
}

// RuleItem is what rules see of a candidate.
func RuleItem(c *Candidate) *rules.Item {
	item := ruleItem(c)

	return &item
}

func ruleItem(c *Candidate) rules.Item {
	item := rules.Item{SourceID: c.SourceID, Signals: c.Signals, Labels: c.Labels, Words: c.Words}
	if r := c.Rule; r != nil {
		item.Labelled, item.Unchecked, item.Type, item.Language = r.Labelled, r.Unchecked, r.Type, r.Language
	}

	return item
}

func effects(set *rules.Set, matched []int) []RuleEffect {
	out := make([]RuleEffect, len(matched))
	for i, m := range matched {
		r := set.Rule(m)
		out[i] = RuleEffect{Index: m, Name: r.Name, Action: r.Action.Type}
	}

	return out
}

// Mix orders the stories of each part, in turn, into blocks of size that
// hold at most perSource stories of one source: when a source has its share
// of a block, the next best story of another source takes the place. Only
// when nothing else is left in the part do more stories of a full source
// follow, in order. It stops after limit stories.
func Mix(parts [][]Story, size, perSource, limit int) []Story {
	mixed := make([]Story, 0, limit)
	inBlock := map[int64]int{}
	for _, part := range parts {
		next := 0
		waiting := map[int64][]int{} // per source, indexes of stories passed over, in order
		for len(mixed) < limit {
			if len(mixed)%size == 0 {
				clear(inBlock)
			}
			// The next story of a source with room, from the part or from
			// those passed over before.
			for next < len(part) && inBlock[part[next].SourceID] >= perSource {
				waiting[part[next].SourceID] = append(waiting[part[next].SourceID], next)
				next++
			}
			pick, from := -1, int64(0)
			if next < len(part) {
				pick = next
			}
			for source, queue := range waiting {
				if len(queue) > 0 && inBlock[source] < perSource && (pick < 0 || queue[0] < pick) {
					pick, from = queue[0], source
				}
			}
			if pick < 0 {
				// Only full sources are left: the earliest story passed over.
				for source, queue := range waiting {
					if len(queue) > 0 && (pick < 0 || queue[0] < pick) {
						pick, from = queue[0], source
					}
				}
			}
			if pick < 0 {
				break
			}
			if pick == next && from == 0 {
				next++
			} else {
				waiting[from] = waiting[from][1:]
			}
			mixed = append(mixed, part[pick])
			inBlock[part[pick].SourceID]++
		}
	}

	return mixed
}

// order puts the higher score first, then the newer story, then the higher
// id, so that the order is always the same.
// sorted returns the stories in order. It sorts small keys and moves each
// story once: sorting the stories themselves moved them around a lot.
func sorted(stories []Story) []Story {
	type key struct {
		score     float64
		published int64
		id        int64
		at        int
	}
	keys := make([]key, len(stories))
	for i, s := range stories {
		keys[i] = key{s.Score, s.PublishedAt.UnixNano(), s.ItemID, i}
	}
	slices.SortFunc(keys, func(a, b key) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		if c := cmp.Compare(b.published, a.published); c != 0 {
			return c
		}

		return cmp.Compare(b.id, a.id)
	})
	out := make([]Story, len(stories))
	for i, k := range keys {
		out[i] = stories[k.at]
	}

	return out
}

func order(a, b *Story) int {
	if c := cmp.Compare(b.Score, a.Score); c != 0 {
		return c
	}
	if c := b.PublishedAt.Compare(a.PublishedAt); c != 0 {
		return c
	}

	return cmp.Compare(b.ItemID, a.ItemID)
}

// MatchedTopics are the subscription's topics found in the item's labels or
// text, as whole words without regard to case.
func MatchedTopics(c *Candidate) []string {
	return matchedTopics(c, words{})
}

func matchedTopics(c *Candidate, norm words) []string {
	if len(c.Topics) == 0 {
		return nil
	}
	var matched []string
	for _, topic := range c.Topics {
		t := norm.of(topic)
		if t == " " {
			continue
		}
		if slices.ContainsFunc(c.Labels, func(label string) bool { return norm.of(label) == t }) || strings.Contains(c.Words, t) {
			matched = append(matched, topic)
		}
	}

	return matched
}

// words keeps the normalized forms of topics and labels, which repeat
// across candidates.
type words map[string]string

func (w words) of(s string) string {
	n, ok := w[s]
	if !ok {
		n = domain.Normalize(s)
		w[s] = n
	}

	return n
}

// Affinity is a person's leaning towards a source from the sum of their
// votes on its stories and the number of its stories they opened (weighted:
// an open from a digest's link counts half): a few likes or many opens
// approach 1, dislikes -1.
func Affinity(votes int, opens float64) float64 {
	return math.Tanh(0.4*float64(votes) + 0.1*opens)
}
