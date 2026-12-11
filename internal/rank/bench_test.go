package rank_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"app/internal/domain"
	"app/internal/rank"
)

// BenchmarkRank scores 50,000 candidates of 30 sources, a third of them with
// topics, as the stream benchmark's data.
func BenchmarkRank(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 2))
	topics := []string{"transit", "housing"}
	candidates := make([]rank.Candidate, 50_000)
	for i := range candidates {
		source := int64(i % 30)
		c := rank.Candidate{
			ItemID: int64(i + 1), SourceID: source, ClusterID: int64(i + 1 - i%10/9), Source: fmt.Sprintf("Bench %d", source),
			Mode:        rank.ModeFilter,
			Signals:     signals(20+r.IntN(75), r.IntN(100), r.IntN(100)),
			Similarity:  ptr(r.Float64() - 0.5),
			Affinity:    r.Float64() - 0.5,
			PublishedAt: now.Add(-time.Duration(r.IntN(72*60)) * time.Minute),
		}
		if source%3 == 0 {
			c.Topics = topics
			c.Words = domain.MatchWords(fmt.Sprintf("Story %d about something", i), fmt.Sprintf("What story %d reports, in one sentence.", i))
			c.Labels = []string{"housing", "local"}
		}
		candidates[i] = c
	}
	b.ResetTimer()
	for b.Loop() {
		rank.Rank(candidates, limits, rank.DefaultWeights, nil, now)
	}
}
