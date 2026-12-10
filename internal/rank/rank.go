// Package rank orders a person's stream at read time (architecture §7.2):
// hard filters from their settings, a hand-tuned score over taste, topics,
// source affinity and freshness, one story per cluster, and a "Why?" line
// that names what decided the place. Friends never take part.
package rank

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"app/internal/domain"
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
	Title  string
	// Summary is the "what" line, if the item has one; topics match it too.
	Summary string
	Labels  []string
	Signals domain.Signals
	// Similarity is the cosine of the item's embedding and the person's taste
	// vector; nil without either.
	Similarity *float64
	// Affinity is the person's leaning towards the source from their votes
	// and opens, -1 to 1.
	Affinity    float64
	PublishedAt time.Time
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

// Features are a candidate's scored parts.
type Features struct {
	Taste     float64
	Topics    []string
	Affinity  float64
	Freshness float64
	HighHype  bool
}

// Story is a ranked candidate.
type Story struct {
	Candidate
	Features Features
	Score    float64
	Why      string
}

// Hidden reports whether the person's hard filters drop the candidate. A
// signal that is missing, or an AI value given with too little confidence,
// hides nothing.
func Hidden(c Candidate, l Limits) bool {
	s := c.Signals
	if s.Facts != nil && *s.Facts < l.FactsMin {
		return true
	}

	return s.AI != nil && !s.AIUnsure && *s.AI > l.AIMax
}

// Measure computes a candidate's features at now.
func Measure(c Candidate, l Limits, w Weights, now time.Time) Features {
	f := Features{
		Topics:    MatchedTopics(c),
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
// best-scored story of each cluster.
func Rank(candidates []Candidate, l Limits, w Weights, now time.Time) []Story {
	best := make(map[int64]int, len(candidates))
	stories := make([]Story, 0, len(candidates))
	for _, c := range candidates {
		if Hidden(c, l) {
			continue
		}
		f := Measure(c, l, w, now)
		if c.Mode == ModeStrongOnly && !f.Strong(w) {
			continue
		}
		story := Story{Candidate: c, Features: f, Score: f.Score(w)}
		cluster := c.ClusterID
		if cluster == 0 {
			cluster = -c.ItemID
		}
		if i, ok := best[cluster]; ok {
			if better(story, stories[i]) {
				stories[i] = story
			}

			continue
		}
		best[cluster] = len(stories)
		stories = append(stories, story)
	}

	slices.SortFunc(stories, func(a, b Story) int {
		if better(a, b) {
			return -1
		}
		if better(b, a) {
			return 1
		}

		return 0
	})
	for i := range stories {
		stories[i].Why = Why(stories[i], w)
	}

	return stories
}

func better(a, b Story) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if !a.PublishedAt.Equal(b.PublishedAt) {
		return a.PublishedAt.After(b.PublishedAt)
	}

	return a.ItemID > b.ItemID
}

// MatchedTopics are the subscription's topics found in the item's labels,
// title or summary, as whole words without regard to case.
func MatchedTopics(c Candidate) []string {
	if len(c.Topics) == 0 {
		return nil
	}
	text := " " + strings.Join(words(c.Title+" "+c.Summary), " ") + " "
	var matched []string
	for _, topic := range c.Topics {
		t := strings.Join(words(topic), " ")
		if t == "" {
			continue
		}
		if slices.ContainsFunc(c.Labels, func(label string) bool {
			return strings.Join(words(strings.ReplaceAll(label, "_", " ")), " ") == t
		}) || strings.Contains(text, " "+t+" ") {
			matched = append(matched, topic)
		}
	}

	return matched
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Blocks cuts the stories into blocks of size and orders each block by
// score, so a block's best story gets its biggest tile.
func Blocks(stories []Story, size int) [][]Story {
	var blocks [][]Story
	for block := range slices.Chunk(stories, size) {
		block = slices.Clone(block)
		slices.SortStableFunc(block, func(a, b Story) int { return cmp.Compare(b.Score, a.Score) })
		blocks = append(blocks, block)
	}

	return blocks
}
